package ui

// Throughput and probe charts: series extraction, cadence and block
// compression for the braille panel View draws.

import (
	"math"
	"math/bits"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

func (m Model) renderCharts() string {
	w := m.w - 4 // panel borders + padding
	cad := m.chartCadence()
	outH, _, _ := m.sectionHeights()
	agg, inVals, grid := m.rateSeriesPair(w, cad)
	out := panel(
		m.throughputTitle(w, seriesPeak(agg)),
		brailleChart(agg, w, outH, chartStyle{Heat: heatColor, Grid: grid}),
		w, outH,
	)
	// The prompt plot reads the same timescale mode and the same boundaries as
	// the decode plot above it: they are two halves of one time axis, stacked,
	// with no labels on either. Left on the uniform cadence, pressing t made the
	// pair disagree about how much wall clock a column spans, and a reader
	// comparing the two traces had no way to tell the mode had split them.
	in := panel(
		// Same text alternative as THROUGHPUT: the prompt plot is one braille
		// row, so the current rate in the title is the only number on the frame
		// and the peak is what says how high the window got.
		promptTitle(w, seriesPeak(inVals), m.aggIn()),
		brailleChart(inVals, w, 1,
			chartStyle{Heat: func(float64) lipgloss.Color { return cCyan }, Grid: grid}),
		w, 1,
	)
	return out + "\n" + in
}

// chartCompressedDefault is on: recent seconds stay detailed while older
// history compresses leftward, btop-zoom style. 't' toggles it.
const chartCompressedDefault = true

// compressBlock is how many columns share the same timespan before it
// doubles moving left.
const compressBlock = 12

// rateSeries produces one direction's throughput series plus, when wantBounds
// is set, the grid boundaries for the active timescale mode. Both charts of a
// stacked pair read it, so the two plots can never be on different timescales.
func (m Model) rateSeries(w int, cadence time.Duration, out, wantBounds bool) ([]float64, map[int]bool) {
	if !m.chartCompressed {
		return aggHist(m.snap, out, w, cadence), nil
	}
	tv := timedSeries(m.snap, out, cadence)
	return compressSeriesOpts(tv, newestOf(tv), w, compressBlock, wantBounds)
}

// rateSeriesPair builds both directions of the stacked pair in one pass: the
// out and in timed samples share bucket boundaries, engine indices and the
// agent grid, so building each separately walked the whole retained history
// twice and allocated the compressed tables twice per frame.
func (m Model) rateSeriesPair(w int, cadence time.Duration) (outVals, inVals []float64, grid map[int]bool) {
	if !m.chartCompressed {
		o, i := aggHistBoth(m.snap, w, cadence)
		return o, i, nil
	}
	// One feed scan serves both directions: agentHistEnd does not depend
	// on direction, and each timedSeriesPairEnd call would otherwise walk
	// the retained feed (512 events) to re-derive it. The shared axis is
	// the newest instant either direction carries, read off the builds:
	// the out build's end already includes the feed, and the in build's
	// can only be newer through its own engine stamps.
	aend := agentHistEnd(m.snap.Agents)
	outTV, end := timedSeriesPairEnd(m.snap, true, cadence, aend, true)
	inTV, inEnd := timedSeriesPairEnd(m.snap, false, cadence, aend, true)
	if inEnd.After(end) {
		end = inEnd
	}
	if len(outTV) == 0 || w <= 0 || end.IsZero() {
		return nil, nil, nil
	}
	cum, total, bounds := compressCum(w, compressBlock, true)
	nEngines := 0
	for _, tv := range [2][]timedVal{outTV, inTV} {
		for _, sample := range tv {
			nEngines = max(nEngines, sample.engine+1)
		}
	}
	a := compressWithCum(outTV, cum, total, end, w, nEngines)
	b := compressWithCum(inTV, cum, total, end, w, nEngines)
	return a, b, bounds
}

// throughputTitle is the chart heading: the current rate, the peak the plot is
// scaled against, the timescale mode and the key that changes it.
//
// The peak is the plot's text alternative (WCAG 1.1.1). Braille marks are one
// wall of dot patterns: a screen reader announces them as pattern glyphs or
// skips them, and a monochrome terminal loses the height encoding entirely, so
// the shape of the curve survives only as a number. The current rate says where
// the plot is now; the peak says how tall the window has got, which is the one
// measurement that gives the rest of the curve meaning.
//
// A panel title is not clipped by panel(), and an over-wide one stretches every
// row below it past the pane, so the peak joins only while it fits.
func (m Model) throughputTitle(w int, peak float64) string {
	kind := dim("  decode")
	if len(m.snap.Providers) == 0 {
		kind = dim("  output")
	}
	title := "THROUGHPUT " + wrap(valueFgRun(heatColor(norm(m.aggLast, m.aggMax))), "▲ "+fmtRate(m.aggLast)+" tok/s") + kind
	// Advertise the toggle in both modes: the hint only showing while
	// compressed hid how to get back to the uniform timescale. Brackets mark
	// the key so "compressed [t]" reads as mode plus switch rather than one
	// run-together token.
	mode := dim(" · compressed ")
	if !m.chartCompressed {
		mode = dim(" · uniform ")
	}
	tail := mode + wrap(fgRun(cCyan), "[t]") // styleInfo run, memoized
	if !m.canTimescale() {
		// t has nothing to act on here (no chart data yet): canTimescale is
		// the footer/help gate, so the title must not advertise a key the
		// footer just hid. A press still answers with a notice.
		tail = mode
	}
	if peak > 0 {
		p := dim(" · peak ▲") + wrap(valueFgRun(cText), fmtRate(peak)) + dim(" tok/s")
		if widthOf(title)+widthOf(p)+widthOf(tail) <= w {
			title += p
		}
	}
	return title + tail
}

// promptTitle is the PROMPT heading: the current input rate, plus the window
// peak when there is room for it. Same rule as throughputTitle.
func promptTitle(w int, peak, now float64) string {
	title := "PROMPT " + wrap(fgRun(cCyan), "▼ "+fmtRate(now)+" tok/s") // styleInfo run, memoized
	if peak > 0 {
		if p := dim(" · peak ▼") + wrap(valueFgRun(cText), fmtRate(peak)) + dim(" tok/s"); widthOf(title)+widthOf(p) <= w {
			title += p
		}
	}
	return title
}

// timedVal is one sample with its absolute timestamp, its rate, and the
// engine it came from.
type timedVal struct {
	at     time.Time
	rate   float64
	engine int
}

// newestOf is the newest instant a series carries. timedSeries computes the
// same value while it builds the slice; this is for the callers that hold a
// series the frame did not build, so the axis is derived the same way in both.
func newestOf(tv []timedVal) time.Time {
	var out time.Time
	for _, v := range tv {
		if v.at.After(out) {
			out = v.at
		}
	}
	return out
}

// historyOf is one provider's rate history and its stamps for a direction:
// the output series or the prompt series. aggHist and timedSeries both pick
// their half through it, so the two cannot name opposite halves for the same
// direction.
func historyOf(p core.ProviderSnapshot, out bool) (vals []float64, stamps []time.Time) {
	if out {
		return p.OutHist, p.OutStamps
	}
	return p.InHist, p.InStamps
}

// sampleTime is the instant history sample j was taken, or the zero time when
// the snapshot carries no stamps for it. An unstamped sample is not placed on
// any axis: a chart must show when a rate was measured, not guess from the
// sample's position.
func sampleTime(ts []time.Time, j int) time.Time {
	if j < 0 || j >= len(ts) || ts[j].IsZero() {
		return time.Time{}
	}
	return ts[j]
}

// lastSampleTime is the newest instant among the n samples of a history.
func lastSampleTime(ts []time.Time, n int) time.Time {
	var out time.Time
	for j := 0; j < n; j++ {
		if t := sampleTime(ts, j); t.After(out) {
			out = t
		}
	}
	return out
}

// timedSeries flattens every provider's history onto absolute timestamps,
// tagging each sample with its engine: compressed buckets must tell engines
// apart to average within one and sum across all. Each sample carries the
// instant it was taken, so a slow scrape or a coalesced tick lands where it
// happened rather than one cadence per sample index.
//
// out picks the direction (output or prompt); the two directions carry their
// own stamped histories, so the compressed timescale covers both.
//
// The slice is pre-sized: the caller replays this every frame, and growing
// it from nil reallocated per provider row.
//
// The result is in no particular order, and its only consumer leaves it that
// way on purpose. compressSeriesOpts sums each sample into a per-engine
// bucket chosen from that sample's own timestamp, so the grid is a function
// of the multiset of samples, not of the order they arrived in; the one thing
// it read positionally was the newest instant, which it now takes as a
// maximum over the whole slice. This used to sort the series first to put
// that instant last: an O(n log n) comparison sort of a 32-byte record on
// both charts of every frame, about 60us of each chart's budget at 720
// samples, to guarantee an ordering no reader depended on. The samples still
// carry their own stamps and the charts still place each sample where it was
// measured.
func timedSeries(s core.Snapshot, out bool, cadence time.Duration) []timedVal {
	tv, _ := timedSeriesPairEnd(s, out, cadence, time.Time{}, false)
	return tv
}

// timedSeriesPairEnd builds one direction's series and reports the newest
// instant it carries (engine samples and agent feed alike), so a caller
// building both directions of a stacked pair reads the shared axis from
// the builds it already paid for instead of re-walking a series with
// newestOf. aend is the agent feed's newest unattributed instant when the
// caller has already scanned for it (feedScanned), else zero/withheld: the
// pair build scans the feed once and hands each direction the same answer.
func timedSeriesPairEnd(s core.Snapshot, out bool, cadence time.Duration, aend time.Time, feedScanned bool) ([]timedVal, time.Time) {
	n := 0
	for i := range s.Providers {
		vals, _ := historyOf(s.Providers[i], out)
		n += len(vals)
	}
	// The agent block below appends one entry per column of the dense grid
	// only when the feed holds an in-window unattributed event, so reserving
	// the full HistoryLen grid (180 entries, ~5.7 KiB) on every frame --
	// including engine-only runs that never append it -- wasted the reserve
	// it was meant to save. Reserve it only when the feed has any event at
	// all; a stale-only feed still pays the reserve but never grows (it
	// appends nothing), and the dense grid itself stays lazily allocated.
	if len(s.Agents) > 0 {
		n += core.HistoryLen
	}
	tv := make([]timedVal, 0, n)
	var end time.Time
	for i := range s.Providers {
		p := &s.Providers[i]
		vals, stamps := historyOf(*p, out)
		for j, v := range vals {
			t := sampleTime(stamps, j)
			if t.IsZero() {
				continue
			}
			tv = append(tv, timedVal{at: t, rate: v, engine: i})
			if t.After(end) {
				end = t
			}
		}
	}
	if !feedScanned {
		aend = agentHistEnd(s.Agents)
	}
	if aend.After(end) {
		end = aend
	}
	if !end.IsZero() {
		n := core.HistoryLen
		hist := agentDenseHist(s.Agents, out, end, n, cadence)
		engine := len(s.Providers)
		// agentDenseHist allocates its grid only on its first in-window
		// event, so a non-nil grid is already the "some token landed"
		// answer; scanning it for a nonzero entry re-walked n columns to
		// re-derive what the allocation said. Grid entries are sums of
		// positive tokens over a positive cadence, so allocated implies
		// some entry is positive.
		if hist != nil {
			// The dense grid is cadence-spaced from end, so its last sample
			// lands exactly on end and the max above already covers every
			// sample appended here. Nothing below re-derives it. The grid
			// exists only when its own windowStart held, so this one holds
			// too; a refusal skips the block rather than placing samples on
			// a guessed origin.
			if start, ok := windowStart(end, n, cadence); ok {
				for j, v := range hist {
					tv = append(tv, timedVal{at: start.Add(time.Duration(j) * cadence), rate: v, engine: engine})
				}
			}
		}
	}
	return tv, end
}

// compressSeries maps samples onto w columns whose covered timespan doubles
// every `block` columns moving away from the newest sample: the right edge
// spans one second, the far left packs hours. The base span is a fixed second
// rather than the collector cadence, because this mode owns its own
// timescale. bounds marks where each coarser block begins so charts can draw
// faint separators.
//
// Aggregation matches uniform mode (aggHist) and the aggregate the panel
// title prints: engines sum. Within one engine, samples sharing a coarse
// bucket average into that span's mean rate. Dividing a bucket by its total
// sample count instead would scale the chart down by the engine count and
// make the two timescale modes disagree about what a column means.
func compressSeries(tv []timedVal, w, block int) ([]float64, map[int]bool) {
	return compressSeriesOpts(tv, newestOf(tv), w, block, true)
}

// compressSeriesOpts is compressSeries with the grid boundaries made optional.
// Building them is a map insert per compressBlock columns; a caller that draws
// on another chart's grid discards them, and the second chart of a frame is
// exactly that caller.
//
// end is the newest instant in tv, passed in rather than read off the slice.
// It used to be tv[len(tv)-1].at, which pinned the whole grid to the slice
// being sorted and nothing else: it is the only positional read here, so
// taking it as a value is what lets the series arrive in whatever order its
// sources produced. Every sample below is placed by its own timestamp.
func compressSeriesOpts(tv []timedVal, end time.Time, w, block int, wantBounds bool) ([]float64, map[int]bool) {
	if len(tv) == 0 || w <= 0 || block <= 0 || end.IsZero() {
		return nil, nil
	}
	// cum[j] is the age of bucket j's newest edge, cum[0] = 0. It is built
	// in one pass rather than through a separate spans slice: the per-column
	// span has no other reader, and materializing it cost a second w-sized
	// allocation every frame.
	//
	// The linear scan this replaces kept the first bucket with offset >= e[j+1],
	// i.e. the smallest j with cum[j+1] >= total-offset; the binary search
	// below tests exactly that predicate, so bucketing is unchanged while
	// the per-sample walk drops from O(w) to O(log w).
	cum, total, bounds := compressCum(w, block, wantBounds)

	nEngines := 0
	for _, sample := range tv {
		nEngines = max(nEngines, sample.engine+1)
	}
	return compressWithCum(tv, cum, total, end, w, nEngines), bounds
}

// compressCum builds the shared bucket edges for the compressed timescale.
func compressCum(w, block int, wantBounds bool) ([]time.Duration, time.Duration, map[int]bool) {
	cum := make([]time.Duration, w+1)
	total := time.Duration(0)
	maxLevel := spanCap(w)
	for j := range w {
		level := min((w-1-j)/block, maxLevel)
		total += time.Second << level
		cum[j+1] = total
	}
	var bounds map[int]bool
	if wantBounds {
		bounds = make(map[int]bool, w/block+1)
		// Bounds are the columns where (w-1-j) is a multiple of block,
		// excluding the last column: step by block from the first such
		// column instead of testing every column.
		for j := (w - 1) % block; j < w-1; j += block {
			bounds[j] = true
		}
	}
	return cum, total, bounds
}

// compressWithCum buckets one timed series onto shared edges.
func compressWithCum(tv []timedVal, cum []time.Duration, total time.Duration, end time.Time, w, nEngines int) []float64 {
	if nEngines <= 0 {
		return nil
	}
	// Per-engine bucket sums and counts, one flat row per table indexed
	// j*nEngines+e. A row of slices materialized each occupied bucket
	// instead, which is two allocations per bucket with samples: at 200
	// columns that was several hundred allocations a frame from this one
	// function, a quarter of everything the frame allocated. The table is
	// w*nEngines wide, and nEngines is the engine count plus one for the
	// agent feed, so the flat form is the smaller of the two by the width
	// of a chart rather than the depth of a store.
	sums := make([]float64, w*nEngines)
	cnts := make([]int, w*nEngines)
	for _, sample := range tv {
		offset := end.Sub(sample.at)
		if offset < 0 || offset >= total {
			continue
		}
		x := total - offset
		// First j with cum[j+1] >= x. x is in (0, total] and cum[w] == total,
		// so the predicate holds at j = w-1 and the search cannot return w.
		// Inlined over cum directly: sort.Search pays a closure call per
		// probe, and this runs per sample on both charts of every frame.
		lo, hi := 0, w-1
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			if cum[mid+1] < x {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		j := lo
		at := j*nEngines + sample.engine
		sums[at] += sample.rate
		cnts[at]++
	}
	grid := make([]float64, w)
	for j := range grid {
		row := j * nEngines
		for e := range nEngines {
			if cnt := cnts[row+e]; cnt > 0 {
				grid[j] += sums[row+e] / float64(cnt)
			}
		}
	}
	return grid
}

// spanCap is the largest shift keeping w spans, and thus the whole summed
// window, inside a time.Duration: past it the leftward timescale stops
// doubling instead of wrapping negative and collapsing the chart's buckets.
func spanCap(w int) int {
	if w <= 0 || uint64(w) > uint64(math.MaxInt64)/uint64(time.Second) {
		return 0
	}
	maxLevel := 63 - bits.Len64(uint64(w)*uint64(time.Second))
	if maxLevel < 0 {
		return 0
	}
	return maxLevel
}

// chartCadence is the sampling interval charts are drawn at.
func (m Model) chartCadence() time.Duration {
	return cadenceOf(m.cfg.PollEvery)
}

// cadenceOf is the sampling interval every rate in the frame is drawn at: the
// configured poll cadence, or a second when the run set none. Shared with the
// plain report, which states the window its peaks were measured over and would
// otherwise name a span the charts do not use.
func cadenceOf(poll time.Duration) time.Duration {
	if poll > 0 {
		return poll
	}
	return time.Second
}
