//go:build linux

package gpu

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// init wires the amdgpu sysfs walker as the platform extra. amdgpu exposes
// VRAM accounting, busy percentage and hwmon temperatures with no tooling,
// which covers AMD GPUs when rocm-smi is absent (common on desktops).
func init() {
	platformExtras = func(context.Context) []core.GPUDevice { return scanAmdSysfs(defaultDrmRoot) }
}

// defaultDrmRoot is the real sysfs mount. scanAmdSysfs walks it through the
// card cache; any other root (a test's fixture) is walked directly.
const defaultDrmRoot = "/sys/class/drm"

// amdCard is one amdgpu-bound card and the board name its sysfs reports.
// The name is fixed hardware identity, so it is discovered and cached with
// the card list rather than re-read per poll.
type amdCard struct {
	dir  string
	name string
}

// amdCards caches which /sys/class/drm cards are amdgpu-bound, and each one's
// board name. The set of cards a host has and the name of a card it has
// change only when a GPU is added, while the poll runs every interval:
// without this, a machine with no AMD GPU (every NVIDIA or Intel one, where
// rocm-smi is absent and this path is the fallback) globs /sys/class/drm and
// stats each card for an answer that is permanently empty, and a machine
// with one re-opens that card's product_name and re-sanitizes a constant
// string every second. A cached empty list is retried on the same spacing a
// missing vendor CLI is, so a GPU added mid-session is still found.
var amdCards struct {
	sync.Mutex
	cards []amdCard
	at    time.Time
}

// amdCardDirs is the cached half of the discovery. The walk itself runs with
// amdCards released, the same shape the sibling caches use: it globs and then
// opens a file per card, and Sample is reached from more than one goroutine, so
// holding the lock across it would make one walk's sysfs reads every other
// sampler's wait. A concurrent miss re-walks rather than waits; the slice is
// published whole and never mutated after, so a reader that took it under the
// lock holds the same cards forever.
func amdCardDirs() []amdCard {
	amdCards.Lock()
	cards, at := amdCards.cards, amdCards.at
	amdCards.Unlock()
	// A future stamp floors to zero age; see lookup in run.go.
	if now := instant(); !at.After(now) && core.Age(now, at) < toolRetry {
		return cards
	}
	cards = findAmdCards(defaultDrmRoot)
	amdCards.Lock()
	amdCards.cards, amdCards.at = cards, instant()
	amdCards.Unlock()
	return cards
}

// findAmdCards is the discovery half of the sysfs walk: the cards under
// drmRoot that carry amdgpu's VRAM accounting, each with the board name its
// product_name file holds.
func findAmdCards(drmRoot string) []amdCard {
	cards, err := filepath.Glob(filepath.Join(drmRoot, "card[0-9]*"))
	if err != nil {
		return nil
	}
	out := make([]amdCard, 0, len(cards))
	for _, card := range cards {
		// card[0-9]* also matches connector entries such as
		// card2-DP-1, whose device link resolves to the same card and
		// carries the same mem_info files. Only an exact cardN
		// basename is a card; an alias would report that GPU twice.
		if _, ok := amdCardIndex(filepath.Base(card)); !ok {
			continue
		}
		dev := filepath.Join(card, "device")
		if _, err := os.Stat(filepath.Join(dev, "mem_info_vram_used")); err != nil {
			continue // not an amdgpu-bound card
		}
		c := amdCard{dir: card}
		if b, err := os.ReadFile(filepath.Join(dev, "product_name")); err == nil {
			// The board name is firmware text: a name written in another
			// encoding reaches ModelName as bytes, whose ill-formed
			// sequences it drops silently, so a Latin-1 name read as
			// "caf" with no mark of the loss. Converting at this
			// boundary the way sysmon.kernelText and the remote vitals
			// reader do marks each unreadable byte U+FFFD, which
			// ModelName then keeps whole.
			c.name = core.ModelName(strings.ToValidUTF8(string(b), "\uFFFD"))
		}
		out = append(out, c)
	}
	return out
}

// amdCardIndex reads the N of an exact "cardN" basename. Connector
// aliases (card2-DP-1) and any other card-prefixed name refuse, so no
// caller defaults a non-card to index 0 beside a real card0.
func amdCardIndex(base string) (int, bool) {
	rest, ok := strings.CutPrefix(base, "card")
	if !ok || rest == "" {
		return 0, false
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return 0, false
	}
	return n, true
}

func scanAmdSysfs(drmRoot string) []core.GPUDevice {
	if drmRoot == defaultDrmRoot {
		return readAmdCards(amdCardDirs())
	}
	return readAmdCards(findAmdCards(drmRoot))
}

func readAmdCards(cards []amdCard) []core.GPUDevice {
	buf := make([]byte, sysfsValueCap)
	var devs []core.GPUDevice
	for _, card := range cards {
		dev := filepath.Join(card.dir, "device")
		d := core.GPUDevice{Vendor: core.VendorAMD, Name: card.name}
		// findAmdCards admits only exact cardN basenames, so the index
		// always parses here; a failed parse leaves 0 rather than
		// inventing one from a suffix Atoi cannot read.
		d.Index, _ = amdCardIndex(filepath.Base(card.dir))
		if u, err := readU64Buf(buf, dev, "mem_info_vram_used"); err == nil {
			d.MemUsed = u
		}
		if t, err := readU64Buf(buf, dev, "mem_info_vram_total"); err == nil {
			d.MemTotal = t
		}
		if b, err := readSysfsBuf(buf, filepath.Join(dev, "gpu_busy_percent")); err == nil {
			d.UtilPct = core.SatPct(flexF(string(b)))
		}
		scanAmdHwmon(buf, filepath.Join(dev, "hwmon"), &d)
		devs = append(devs, d)
	}
	return devs
}

// scanAmdHwmon lifts temperature and power readings out of the card's hwmon
// dir.
func scanAmdHwmon(buf []byte, hwmonDir string, d *core.GPUDevice) {
	matches, _ := filepath.Glob(filepath.Join(hwmonDir, "hwmon*"))
	for _, h := range matches {
		if v, ok := readIBuf(buf, h, "temp1_input"); ok && v > 0 && d.MilliC == 0 {
			d.MilliC = v
		}
		if b, err := readSysfsBuf(buf, filepath.Join(h, "power1_average")); err == nil {
			if uw := flexF(string(b)); uw > 0 {
				d.PowerW = core.SatPower(uw / 1e6) // microwatts -> watts
			}
		}
	}
}

// sysfsValueCap bounds one numeric sysfs value read. The files this
// walker reads (VRAM counters, busy percent, millidegrees, microwatts)
// hold a decimal number and a newline; a value past the cap is refused
// rather than truncated, the same rule the sysmon sensor sweep applies
// to its 64-byte buffer.
const sysfsValueCap = 64

// readSysfsBuf reads path into buf and returns the filled prefix without
// a copy or a fresh allocation per file (os.ReadFile allocated a
// file-sized slice per value on every poll). One buffer is reused for
// the whole card sweep in readAmdCards, so the returned slice is only
// valid until the next read. A file longer than the buffer is an error:
// parsing a truncated prefix would report its first digits as the value.
func readSysfsBuf(buf []byte, path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	n := 0
	for n < len(buf) {
		m, rerr := f.Read(buf[n:])
		n += m
		if rerr != nil {
			if rerr == io.EOF {
				return buf[:n], nil
			}
			return nil, rerr
		}
		if m == 0 {
			return buf[:n], nil
		}
	}
	var extra [1]byte
	m, rerr := f.Read(extra[:])
	if m > 0 {
		return nil, io.ErrUnexpectedEOF
	}
	if rerr != nil && rerr != io.EOF {
		return nil, rerr
	}
	return buf[:n], nil
}

func readIBuf(buf []byte, dir, name string) (int, bool) {
	b, err := readSysfsBuf(buf, filepath.Join(dir, name))
	if err != nil {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, false
	}
	return core.SatMilliC(v)
}

func readU64Buf(buf []byte, dir, name string) (uint64, error) {
	b, err := readSysfsBuf(buf, filepath.Join(dir, name))
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
}
