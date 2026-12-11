package collector

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/procs"
	"github.com/maci0/toktop/internal/provider"
	"golang.org/x/text/unicode/norm"
)

// Rates and the history they are drawn from: the per-endpoint counter
// baselines, the smoothing applied to every derived tok/s, and the fixed
// rings the charts plot. The port helpers at the end answer which engine a
// listening process belongs to, which every provider's frame needs.

const emaAlpha = 0.35

type prevSample struct {
	at       time.Time
	outTotal float64
	inTotal  float64
	outEMA   float64
	inEMA    float64
}

// rates derives smoothed tok/s deltas since the previous sample.
func (c *Collector) rates(key string, m *provider.Metrics, now time.Time) (outPS, inPS float64) {
	pv, had := c.prev[key]
	if !had {
		// The baseline is seeded so the next scrape's delta starts here,
		// but a direct gauge does not need history: report it now instead
		// of blanking a live engine for one interval.
		if m.HasDirectOutPS {
			outPS = rateOrZero(m.DirectOutPS)
		}
		c.prev[key] = prevSample{at: now, outTotal: m.OutTotal, inTotal: m.InTotal, outEMA: outPS}
		return outPS, 0
	}
	dt := now.Sub(pv.at).Seconds()
	if dt < 0 {
		// The wall clock moved backwards (NTP correction, a resume from
		// sleep). Elapsed time over this interval is negative, so no rate is
		// defined, and holding the prior one would report it unchanged for as
		// long as the step lasts. Report no throughput for the interval the
		// step made and re-seed the baseline here: kept at the older sample,
		// every later sample lands before it too, so the endpoint reads zero
		// until the clock walks back past the step (minutes, on a real
		// correction). The prior rate rides along so the re-seed restarts the
		// interval, not the smoothing.
		c.prev[key] = prevSample{
			at: now, outTotal: m.OutTotal, inTotal: m.InTotal,
			outEMA: pv.outEMA, inEMA: pv.inEMA,
		}
		return 0, 0
	}
	if dt == 0 {
		// Zero elapsed time cannot yield a rate: 0/0 is NaN and n/0 is
		// +Inf, and either would poison this EMA and every later sample
		// derived from it. Hold the prior rate; keep the older baseline so
		// the next real interval accounts for these tokens too.
		return pv.outEMA, pv.inEMA
	}
	rawOut := rateOrZero((m.OutTotal - pv.outTotal) / dt) // clamp on counter reset
	rawIn := rateOrZero((m.InTotal - pv.inTotal) / dt)
	if m.HasDirectOutPS { // trust the engine's own tok/s gauge when present
		rawOut = rateOrZero(m.DirectOutPS)
	}
	outPS = ema(pv.outEMA, rawOut)
	inPS = ema(pv.inEMA, rawIn)
	c.prev[key] = prevSample{
		at: now, outTotal: m.OutTotal, inTotal: m.InTotal,
		outEMA: outPS, inEMA: inPS,
	}
	return outPS, inPS
}

func ema(prev, raw float64) float64 { return prev*(1-emaAlpha) + raw*emaAlpha }

// rateOrZero is one interval's throughput, with the counter-reset floor and
// the non-finite filter on it. max alone covers neither: max(NaN, 0) is NaN
// and max(+Inf, 0) is +Inf in Go, so a non-finite value would pass the clamp
// and then poison the EMA, every sample derived from it after, and the JSON
// report, which cannot encode either. Both reach here from the same wire the
// finite check in the metrics parser guards, so a NaN or an overflowed rate is
// a corrupt reading rather than a missing one, and reading it as no throughput
// is the honest answer: the same rule the zero-elapsed branch above applies.
//
// A finite quotient can still be absurd: a gauge jumping to 1e290 between
// scrapes a nanosecond apart derives 1e299 tok/s, which no engine produced.
// The direct gauge this function also passes through already saturates at
// core.MaxSaneTokPS in classify; the derived delta/interval quotient did
// not, so one such interval poisoned the EMA, the history rings and the
// JSON report verbatim. Saturate at the same ceiling.
func rateOrZero(v float64) float64 {
	return core.SatTokPS(v)
}

// timedRing is a value history carrying the wall-clock time of every sample,
// so charts can place each point on an absolute time axis.
//
// The backing buffer is allocated once at HistoryLen and reused head-first:
// after warm-up push never allocates or copies, where sliding a slice
// (vals = vals[1:]) would realloc on every push for the life of the ring.
// Times ride in a parallel ring with the same head, so a sample and its
// instant are always overwritten together.
type timedRing struct {
	buf  []float64   // fixed capacity HistoryLen, samples in insertion order
	ts   []time.Time // the instant each buf entry was pushed
	head int         // 0 until the ring wraps, then the index of the oldest sample
}

func (r *timedRing) push(v float64, now time.Time) {
	if r.buf == nil { // one reservation for the ring's whole life
		r.buf = make([]float64, 0, core.HistoryLen)
		r.ts = make([]time.Time, 0, core.HistoryLen)
	}
	// A second execution at the same instant (a driver firing a tick twice,
	// a warm pass landing on a tick) replaces the sample for that instant
	// instead of appending a second point: rates already holds its EMA on a
	// zero-length interval, so the ring must not count the repeat either.
	// The newest entry is the last slot while filling, and the slot before
	// head once wrapped.
	if n := len(r.buf); n > 0 {
		last := n - 1
		if n == core.HistoryLen {
			last = r.head - 1
			if last < 0 {
				last = n - 1
			}
		}
		if r.ts[last].Equal(now) {
			r.buf[last] = v
			return
		}
	}
	if len(r.buf) < core.HistoryLen { // filling: keep appending in order
		r.buf = append(r.buf, v)
		r.ts = append(r.ts, now)
		return
	}
	// head is always in [0, HistoryLen) here: filling leaves it at 0,
	// and each overwrite below wraps it after incrementing.
	r.buf[r.head] = v // overwrite the oldest sample
	r.ts[r.head] = now
	r.head++
	if r.head == core.HistoryLen {
		r.head = 0
	}
}

// copy returns the samples in insertion order (oldest first), detached from
// the ring so snapshots stay stable across later pushes.
func (r *timedRing) copy() []float64 {
	if len(r.buf) == 0 {
		return nil
	}
	out := make([]float64, len(r.buf))
	n := copy(out, r.buf[r.head:])
	copy(out[n:], r.buf[:r.head])
	return out
}

// times returns each sample's instant, oldest first, paired with copy.
func (r *timedRing) times() []time.Time {
	if len(r.ts) == 0 {
		return nil
	}
	out := make([]time.Time, len(r.ts))
	n := copy(out, r.ts[r.head:])
	copy(out[n:], r.ts[:r.head])
	return out
}

func ringFor(m map[string]*timedRing, key string) *timedRing {
	r, ok := m[key]
	if !ok {
		r = &timedRing{}
		m[key] = r
	}
	return r
}

// procsByPort indexes engine processes by their effective listen port;
// on a collision the first sample wins.
func procsByPort(infos []procs.Info) map[int]procs.Info {
	byPort := make(map[int]procs.Info, len(infos))
	for _, p := range infos {
		if port := p.ListenPort(); port > 0 {
			if _, dup := byPort[port]; !dup {
				byPort[port] = p
			}
		}
	}
	return byPort
}

// httpPort extracts the TCP port from a backend URL. Non-http(s) addresses
// (tests use fake://, and a blank Addr is not a listener) must not fall
// through to port 80: that would attach GPUStack-on-80 process stats to
// an unrelated provider.
func httpPort(u *url.URL) int {
	if u.Scheme != "http" && u.Scheme != "https" {
		return 0
	}
	if _, port, err := net.SplitHostPort(u.Host); err == nil {
		if p, err := strconv.Atoi(port); err == nil && p >= 1 && p <= 65535 {
			return p
		}
		return 0
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

// loopbackPort answers both halves of the engine-block process lookup from
// one parse. Every provider's frame asks for both, so each engine would
// otherwise pay two parses per frame to decide whether a listening port
// belongs to it.
func loopbackPort(addr string) (port int, loopback bool) {
	u, err := url.Parse(addr)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return 0, false
	}
	host := u.Hostname()
	// FoldASCII over NFC, the way every other host comparison in the tree
	// folds one (endpoints.localHost, ingest.loopbackHostGuard): "localhost"
	// is an ASCII literal, and EqualFold also folds U+017F (long s) onto "s",
	// so "localhoſt" would pass as loopback and take a remote engine's process
	// stats. The NFC composition keeps a decomposed spelling from splitting.
	// The trailing dot and the .localhost suffix are the same rulings
	// endpoints.localHost makes: a name under the reserved suffix resolves
	// to loopback, so the same engine spelled either way attributes alike.
	name := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(host, ".")))
	return httpPort(u), name == "localhost" || strings.HasSuffix(name, ".localhost") || net.ParseIP(host).IsLoopback()
}
