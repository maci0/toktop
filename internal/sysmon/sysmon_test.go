package sysmon

import (
	"bytes"
	"errors"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

const meminfoFixture = `MemTotal:       32872572 kB
MemFree:         4123001 kB
MemAvailable:   18345216 kB
Buffers:         1204992 kB
Cached:          8213455 kB
SwapTotal:       8388604 kB
SwapFree:        6291456 kB
HugePages_Total:       0
`

func TestParseMeminfo(t *testing.T) {
	var s core.SysSample
	ParseMeminfo([]byte(meminfoFixture), &s)

	if want := uint64(32872572) << 10; s.MemTotal != want {
		t.Errorf("MemTotal = %d, want %d", s.MemTotal, want)
	}
	wantUsed := (uint64(32872572) - 18345216) << 10
	if s.MemUsed != wantUsed {
		t.Errorf("MemUsed = %d, want %d", s.MemUsed, wantUsed)
	}
	if s.SwapTotal != uint64(8388604)<<10 {
		t.Errorf("SwapTotal = %d", s.SwapTotal)
	}
	if want := (uint64(8388604) - 6291456) << 10; s.SwapUsed != want {
		t.Errorf("SwapUsed = %d, want %d", s.SwapUsed, want)
	}
}

func TestParseMeminfoGarbage(t *testing.T) {
	var s core.SysSample
	ParseMeminfo([]byte("nonsense\n:\nMemTotal: abc kB\n"), &s)
	if s.MemTotal != 0 || s.MemUsed != 0 {
		t.Fatalf("garbage parsed as data: %+v", s)
	}
}

// Some ballooning/virtualized kernels report MemAvailable above MemTotal;
// the ssh vitals path can feed such text in from any remote. The used count
// must saturate at zero instead of wrapping to ~2^64 bytes.
func TestParseMeminfoAvailableExceedsTotal(t *testing.T) {
	var s core.SysSample
	ParseMeminfo([]byte("MemTotal:       1000000 kB\nMemAvailable:   1200000 kB\nSwapTotal:       500000 kB\nSwapFree:        600000 kB\n"), &s)
	if s.MemUsed != 0 {
		t.Errorf("MemUsed = %d, want 0 (no wrap)", s.MemUsed)
	}
	if s.SwapUsed != 0 {
		t.Errorf("SwapUsed = %d, want 0 (no wrap)", s.SwapUsed)
	}
}

// A KiB count at or past 2^54 would shift into a wrong small byte count;
// the ssh vitals path feeds parser text from another host, so it must
// saturate instead.
func TestParseMeminfoHugeValuesSaturate(t *testing.T) {
	var s core.SysSample
	ParseMeminfo([]byte("MemTotal: 18446744073709551615 kB\nMemAvailable: 1 kB\nSwapTotal: 20000000000000000 kB\nSwapFree: 0 kB\n"), &s)
	if want := ^uint64(0); s.MemTotal != want {
		t.Errorf("MemTotal = %d, want saturated max", s.MemTotal)
	}
	if s.MemUsed == 0 {
		t.Error("MemUsed saturated away with MemTotal")
	}
	if want := ^uint64(0); s.SwapTotal != want {
		t.Errorf("SwapTotal = %d, want saturated max", s.SwapTotal)
	}
}

func TestParseLoadavg(t *testing.T) {
	l1, l5, l15 := ParseLoadavg("4.98 2.71 1.03 3/5123 4242")
	if l1 != 4.98 || l5 != 2.71 || l15 != 1.03 {
		t.Errorf("got %.2f %.2f %.2f", l1, l5, l15)
	}
	if a, b, c := ParseLoadavg(""); a != 0 || b != 0 || c != 0 {
		t.Error("empty loadavg must zero")
	}
}

func TestParseLoadavgRejectsNonFinite(t *testing.T) {
	if a, b, c := ParseLoadavg("+Inf 0.5 nan"); a != 0 || b != 0.5 || c != 0 {
		t.Errorf("non-finite loadavg = %v %v %v", a, b, c)
	}
	if a, b, c := ParseLoadavg("-1 2.0 Infinity"); a != 0 || b != 2.0 || c != 0 {
		t.Errorf("negative/Inf loadavg = %v %v %v", a, b, c)
	}
	// A finite but absurd field must not reach fmtDec as a 300-digit
	// load: SatLoad bounds it the way SatPower bounds watts.
	// 100_000 is core's SatLoad ceiling (its unexported maxSaneLoad).
	if a, _, _ := ParseLoadavg("1e300 0 0"); a != 100_000 {
		t.Errorf("absurd loadavg = %v, want clamped to %v", a, 100_000)
	}
}

func TestDurationFromClock(t *testing.T) {
	if got := durationFromClock(2, 500_000_000); got != 2*time.Second+500*time.Millisecond {
		t.Errorf("2.5s = %v", got)
	}
	if durationFromClock(-1, 0) != 0 || durationFromClock(0, 0) != 0 || durationFromClock(0, -1) != 0 {
		t.Error("non-positive clock readings must be zero")
	}
	const maxSec = int64(math.MaxInt64 / int64(time.Second))
	if got := durationFromClock(maxSec, 0); got != time.Duration(math.MaxInt64) {
		t.Errorf("huge clock = %v, want saturation", got)
	}
	if got := durationFromClock(maxSec-1, 2_000_000_000); got != time.Duration(math.MaxInt64) {
		t.Errorf("overflow clock = %v, want saturation", got)
	}
}

func TestParseUptimeSecs(t *testing.T) {
	if got := ParseUptimeSecs("183729.42"); got != time.Duration(183729.42*float64(time.Second)) {
		t.Errorf("uptime = %v", got)
	}
	if ParseUptimeSecs("nan") != 0 || ParseUptimeSecs("+Inf") != 0 || ParseUptimeSecs("-1") != 0 {
		t.Error("non-finite or negative uptime must be zero")
	}
	// 1e12 seconds is ~31700 years: the float*ns product overflows
	// time.Duration. Saturate rather than convert out of range.
	if got := ParseUptimeSecs("1000000000000"); got != time.Duration(math.MaxInt64) {
		t.Errorf("huge uptime = %v, want saturation", got)
	}
}

func TestSplitSizeTokenSaturates(t *testing.T) {
	if got := splitSizeToken("512.00M"); got != 512<<20 {
		t.Errorf("512M = %d", got)
	}
	if got := splitSizeToken("2G"); got != 2<<30 {
		t.Errorf("2G = %d", got)
	}
	if splitSizeToken("infG") != 0 || splitSizeToken("nanM") != 0 {
		t.Error("non-finite size tokens must be zero")
	}
	if got := splitSizeToken("1e300G"); got != math.MaxUint64 {
		t.Errorf("1e300G = %d, want saturation", got)
	}
}

func TestParseSwapUsage(t *testing.T) {
	total, used := parseSwapUsage("total = 2048.00M used = 512.00M free = 1536.00M")
	if total != 2048<<20 || used != 512<<20 {
		t.Errorf("swap = %d/%d", used, total)
	}
}

// Sample on the host running the test. A CI runner has no accelerator, so
// the driver-copy loop below has nothing to walk there; the two checks that
// hold on every host are that the map is initialized (a nil map writes into
// silently and the panel then shows no driver at all) and that every device
// names the vendor its driver is keyed by.
func TestSample(t *testing.T) {
	s := Sample()
	if s.Drivers == nil {
		t.Fatal("Sample() must initialize Drivers map")
	}
	for _, g := range s.GPUs {
		if g.Vendor == "" {
			t.Errorf("device %q reports no vendor; its driver cannot be keyed", g.Name)
			continue
		}
		if g.Driver != "" && s.Drivers[g.Vendor] == "" {
			t.Errorf("Driver for vendor %q not copied to Drivers map", g.Vendor)
		}
	}
}

func TestSatAdd4NeverWraps(t *testing.T) {
	const big = ^uint64(0) / 2
	tests := []struct {
		name       string
		a, b, c, d uint64
		want       uint64
	}{
		{"ordinary", 1, 2, 3, 4, 10},
		{"carries but fits", 1 << 62, 1 << 62, 1 << 62, 0, 3 << 62},
		{"wraps to small", math.MaxUint64, 1, 0, 0, math.MaxUint64},
		{"two wraps", math.MaxUint64, 2, 0, 0, math.MaxUint64},
		{"all four large", big, big, big, big, math.MaxUint64},
	}
	for _, tc := range tests {
		got := satAdd4(tc.a, tc.b, tc.c, tc.d)
		if got != tc.want {
			t.Errorf("%s: satAdd4 = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestPagesToBytesSaturates(t *testing.T) {
	// The byte conversion saturates: the remote vitals path feeds this
	// parser text from another host, so a KiB count that would wrap the
	// multiply must read as MaxUint64, not as a small byte count.
	s := &core.SysSample{}
	ParseMeminfo([]byte("MemTotal: 18446744073709551615 kB\nMemAvailable: 0 kB\n"), s)
	if s.MemTotal != math.MaxUint64 || s.MemUsed != math.MaxUint64 {
		t.Errorf("oversized meminfo = total %d used %d, want both saturated", s.MemTotal, s.MemUsed)
	}
}

// The unit is one rune, not one byte. A token ending in a multi-byte rune
// used to be cut at len-1, handing ParseFloat a half-rune, and a token
// ending in an invalid byte could parse a prefix and read a size.
func TestSplitSizeTokenIsRuneSafe(t *testing.T) {
	if got := splitSizeToken("512.00K"); got != 512<<10 {
		t.Errorf("512.00K = %d, want %d", got, 512<<10)
	}
	if got := splitSizeToken("1.5\u00a0G"); got != 0 {
		t.Errorf("no-break space unit = %d, want 0", got)
	}
	if got := splitSizeToken("512.00\xff"); got != 0 {
		t.Errorf("invalid unit byte = %d, want 0", got)
	}
	if got := splitSizeToken("G"); got != 0 {
		t.Errorf("bare unit = %d, want 0", got)
	}
}

// The clock seam the platform caches age against. It has to take an override
// and put the wall clock back, because a nil that left the previous override
// installed would carry a test's frozen instant into every later sample in
// the process.
func TestSetNowOverridesAndNilRestores(t *testing.T) {
	t.Cleanup(func() { SetNow(nil) })

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	SetNow(func() time.Time { return base })
	if got := instant(); !got.Equal(base) {
		t.Fatalf("instant() = %v, want the injected %v", got, base)
	}

	SetNow(nil)
	got := instant()
	if got.Before(base) {
		t.Fatalf("instant() = %v after SetNow(nil), want the wall clock at or after %v", got, base)
	}
}

// A required host-vitals source that cannot be read is not a fact about the
// host: the strip then shows zero memory, no load and no uptime, which is what
// an idle machine shows. Every platform latches that outage through these two
// calls, so the contract is pinned here rather than in one platform's file:
// repeated failures write one line however often Sample runs, and a recovery
// is announced once.
func TestSourceOutageIsAuditedOnceAndRecoveryOnce(t *testing.T) {
	var lines bytes.Buffer
	lg := slog.New(slog.NewTextHandler(&lines, &slog.HandlerOptions{Level: slog.LevelDebug}))
	auditLog.Set(func() *slog.Logger { return lg })
	defer func() { auditLog.Set(nil) }()

	source := "test.source/" + t.Name()
	sourceRuns.Delete(source)
	t.Cleanup(func() { sourceRuns.Delete(source) })
	// A source that was never failing stays silent, or every platform's first
	// successful sample would write a line.
	noteSourceOK(source)
	if lines.Len() != 0 {
		t.Fatalf("a source with no recorded outage wrote a line:\n%s", lines.String())
	}

	for range 3 {
		noteSourceFailure(source, errors.New("no such source"))
	}
	if n := strings.Count(lines.String(), "host vitals source unreadable"); n != 1 {
		t.Fatalf("audited %d outage lines for three failing reads, want 1:\n%s", n, lines.String())
	}
	if !strings.Contains(lines.String(), source) {
		t.Fatalf("the outage line does not name the source:\n%s", lines.String())
	}

	lines.Reset()
	noteSourceOK(source)
	noteSourceOK(source)
	if n := strings.Count(lines.String(), "host vitals source readable again"); n != 1 {
		t.Fatalf("audited %d recovery lines, want 1:\n%s", n, lines.String())
	}
	lines.Reset()
	noteSourceFailure(source, errors.New("no such source"))
	if n := strings.Count(lines.String(), "host vitals source unreadable"); n != 1 {
		t.Fatalf("a failure after a recovery audited %d lines, want 1:\n%s", n, lines.String())
	}
}
