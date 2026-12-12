package ui

import (
	"math"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

// tailCols returns exactly w columns carrying the last w values, zero-padded
// on the left so charts hug the right edge like a scope trace, plus their
// peak (floored at 1 so an all-zero series still renders).
func tailCols(vals []float64, w int) ([]float64, float64) {
	vs := vals
	if len(vs) > w {
		vs = vs[len(vs)-w:]
	}
	vMax := seriesPeak(vs)
	if vMax <= 0 {
		vMax = 1
	}
	// When the tail already fills the width it is the columns verbatim:
	// copying it into a same-sized slice every frame was a full-chart copy
	// (and an allocation) that left the caller's series untouched anyway.
	// brailleChart only reads the result.
	if len(vs) == w {
		return vs, vMax
	}
	pad := max(w-len(vs), 0)
	cols := make([]float64, pad+len(vs))
	copy(cols[pad:], vs)
	return cols, vMax
}

// seriesPeak is the largest value in vals, NaN skipped, and 0 for an empty
// series. It is the vertical scale a chart is drawn against, and the callers
// that publish it (throughputTitle, the plain report) are what give the braille
// plot a text alternative: the marks themselves carry no value a screen reader
// or a monochrome terminal can read.
func seriesPeak(vals []float64) float64 {
	peak := 0.0
	for _, v := range vals {
		if !math.IsNaN(v) && v > peak {
			peak = v
		}
	}
	return peak
}

// brailleRowMask is the pair of dots a filled sub-row sets. Dots 1-3 are the
// left column and 4-6 the right, and 7 and 8 are the bottom sub-row, so each
// entry is one sub-row filled across both columns of the cell.
var brailleRowMask = [4]byte{0x09, 0x12, 0x24, 0xC0}

// brailleGuideDot is the left dot of the bottom sub-row, drawn alone.
const brailleGuideDot = 0x40

// brailleRuneBytes is the encoded width of one braille cell: a U+2800..U+28FF
// rune, which is 3 bytes in UTF-8. A chart row's buffer is reserved against
// it, so it is named once here rather than assumed at the reservation.
const brailleRuneBytes = 3

// chartStyle tunes brailleChart rendering.
type chartStyle struct {
	Heat func(float64) lipgloss.Color
	Grid map[int]bool // columns marked true get a faint baseline tick where the data leaves the bottom row empty
}

const hexDigits = "0123456789abcdef"

// formatHexRGB assembles the 7-byte "#rrggbb" form by hand: the chart fade
// calls it per bisection step, where fmt.Sprintf allocated several objects
// for one short string.
func formatHexRGB(r, g, b uint64) string {
	var out [7]byte
	out[0] = '#'
	for i, ch := range [3]uint64{r, g, b} {
		out[1+i*2] = hexDigits[ch>>4&0xf]
		out[2+i*2] = hexDigits[ch&0xf]
	}
	return string(out[:])
}

// minGraphicContrast is the WCAG 2.2 AA non-text floor (SC 1.4.11): a
// data-bearing chart mark must keep at least this ratio against the panel
// background, bloom or no bloom.
const minGraphicContrast = 3.0

// rgb is a parsed "#rrggbb" color, cached so a per-column fade does not
// re-parse the same palette entry for every column of every chart.
type rgb struct {
	r, g, b uint64
	ok      bool
}

// colorMemo caches work keyed by a color string. The chart fade asks for one
// color per column of every chart, on every frame, and the colors it asks
// about are drawn from a five-entry palette, so a live dashboard cycles
// through a bounded set of keys. The cap bounds it regardless: a caller that
// keeps producing fresh keys falls back to computing rather than growing the
// map for the life of the process.
type colorMemo[T any] struct {
	mu    sync.Mutex
	items map[memoKey]T
}

// memoKey is a memo entry's identity: the color and, for the escape-run
// memos, the termenv profile its run was resolved under. A run resolved
// under Ascii is empty, so a memo that ignored the profile handed plain
// cells to a TrueColor frame (and the reverse) once anything switched
// profiles mid-process: the test suite does, and a renderer reprofiled by
// its embedding program would. Parsing memos pass profile 0: a parsed
// color means the same under every profile.
type memoKey struct {
	profile byte
	color   string
}

// fgKey is the load key for a color's escape run under the active profile.
// The profile is termenv.Profile's value, which fits a byte, so the key
// stays allocation-free.
func fgKey(c lipgloss.Color) memoKey {
	return memoKey{profile: byte(lipgloss.ColorProfile()), color: string(c)}
}

// cap is where a memo drops itself. Sized above the palette a dashboard
// actually cycles through, so the steady state never reaches it.
const colorMemoCap = 512

func (m *colorMemo[T]) load(key string, build func() T) T {
	return m.loadKey(memoKey{color: key}, build)
}

func (m *colorMemo[T]) loadKey(key memoKey, build func() T) T {
	m.mu.Lock()
	if v, ok := m.items[key]; ok {
		m.mu.Unlock()
		return v
	}
	m.mu.Unlock()
	v := build()
	m.mu.Lock()
	if m.items == nil {
		m.items = make(map[memoKey]T, colorMemoCap)
	}
	if len(m.items) >= colorMemoCap {
		clear(m.items)
	}
	m.items[key] = v
	m.mu.Unlock()
	return v
}

// hexRGB memoizes parseHexRGB. The fade runs it once per column, on colors
// the heat palette hands out by constant, so the same handful of strings were
// being split and re-parsed a few hundred times a frame.
var hexRGB colorMemo[rgb]

// plainFore, boldFore and valueFore memoize the escape runs a foreground color
// resolves to. A Style.Render resolves the color against the active termenv
// profile on every call, and that resolution allocates: the gauge bars, the sys
// strip and the rate labels between them were a ninth of every object a frame
// makes, and all of them ask for the same handful of palette colors on every
// frame. Keyed by the color's own spelling, so a palette entry's run is
// rendered once.
//
// One memo per base style, because a Style.Render reads every property it
// carries: a bold foreground is a different render from a plain one, and
// sharing a memo between them would hand back whichever was built first.
var (
	plainFore colorMemo[[2]string]
	boldFore  colorMemo[[2]string]
	valueFore colorMemo[[2]string]
)

// fgRun is a plain foreground: the gauge bars and the swap meter.
func fgRun(c lipgloss.Color) [2]string {
	return plainFore.loadKey(fgKey(c), func() [2]string {
		return styleSides(lipgloss.NewStyle().Foreground(c))
	})
}

// boldFgRun is the bold foreground the temperature readings are drawn in.
func boldFgRun(c lipgloss.Color) [2]string {
	return boldFore.loadKey(fgKey(c), func() [2]string {
		return styleSides(lipgloss.NewStyle().Bold(true).Foreground(c))
	})
}

// valueFgRun is the value style's own foreground, which the header and the
// per-agent rates take a heat color on.
func valueFgRun(c lipgloss.Color) [2]string {
	return valueFore.loadKey(fgKey(c), func() [2]string {
		return styleSides(styleValue.Foreground(c))
	})
}

// fadeClamped blends c toward black by factor f, but never past the darkest
// point that still meets min contrast against the dashboard background, so
// the age fade cannot melt data past legibility. Colors that cannot reach
// the floor at all (non-hex encodings, colors darker than the background)
// come back at full strength rather than half-hidden.
func fadeClamped(c lipgloss.Color, f, min float64) lipgloss.Color {
	parsed := hexRGB.load(string(c), func() rgb {
		r, g, b, ok := parseHexRGB(c)
		return rgb{r: r, g: g, b: b, ok: ok}
	})
	if !parsed.ok {
		return c
	}
	rf, gf, bf := float64(parsed.r), float64(parsed.g), float64(parsed.b)

	// The three conversions index linearChannel, so a factor outside 0..1
	// (or NaN) would index past the array rather than blend. core.Clamp01 also
	// pins the bisection below to a range lumOf can answer for.
	lumOf := func(factor float64) (float64, uint64, uint64, uint64) {
		factor = core.Clamp01(factor)
		// Round each channel to nearest: a truncating cast darkens every
		// blended colour by up to a step per channel (255 becomes 254 at
		// full strength), so the returned colour is not the blend asked
		// for and bisection can land a step below its own floor.
		r := uint64(math.Round(rf * factor))
		g := uint64(math.Round(gf * factor))
		b := uint64(math.Round(bf * factor))
		lum := 0.2126*linearChannel[r] + 0.7152*linearChannel[g] + 0.0722*linearChannel[b]
		return lum, r, g, b
	}

	lum, r, g, b := lumOf(f)
	if contrastAgainstBaseLum(lum) >= min {
		return lipgloss.Color(formatHexRGB(r, g, b))
	}

	// The early return above means contrast(f) is below the floor, so over
	// [f,1] the only region meeting it is the one the full-strength color is
	// in: a single interval ending at 1, whatever the base luminance is. The
	// shallowest factor still above the floor can therefore be bisected without
	// allocating intermediate strings.
	lo, hi := f, 1.0
	for range 16 {
		mid := (lo + hi) / 2
		midLum, _, _, _ := lumOf(mid)
		if contrastAgainstBaseLum(midLum) >= min {
			hi = mid
		} else {
			lo = mid
		}
	}
	_, rHi, gHi, bHi := lumOf(hi)
	return lipgloss.Color(formatHexRGB(rHi, gHi, bHi))
}

// brailleChart renders an area chart as braille dot-matrix, btop-style: every
// terminal cell is a 2x4 dot grid, so a w*h chart resolves w*2 by h*4 dots -
// far finer than the block ramp. Values fill upward from the baseline. Older
// columns fade toward black; Grid columns draw a faint dotted guide on the
// bottom row wherever the data leaves it empty (marking timescale boundaries).
func brailleChart(vals []float64, w, h int, st chartStyle) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	cols, peak := tailCols(vals, w)

	dotH := h * 4
	levels := make([]float64, w)
	// One style render per column, not per cell: a cell's bytes are its
	// color's escape prefix, the dot rune and the reset suffix, and only the
	// middle one changes as the pattern fills in. Style.Render measured the
	// widest part of this loop (word wrap, getLines, width on every call), so
	// the escape run is taken once per column and the cells concatenate.
	//
	// The run is indexed by column, not looked up by color in a map. The age
	// fade gives every column its own color, so such a map never hit: it cost
	// a Style.Render per column and a map hash per cell, which is a chart's
	// cells rather than its columns. styleSides is memoized by color instead,
	// so a column that keeps its color across frames is rendered once ever.
	// The fade factor is a pure function of column x and width, and the
	// heat palette has five entries, so the faded color per (column,
	// width, base color) recurs every frame. fadeClamped itself stays
	// exact (its tests pin rounded hex at arbitrary factors); the chart
	// quantizes its factor to 1/256 steps and memoizes the blend, which
	// moves a blended channel by at most one RGB step from the
	// unquantized value. The memo is keyed by a fadeKey holding the base
	// color and the quantized factor, and the floor is the one
	// minGraphicContrast this caller passes.
	colSides := make([][2]string, w)
	denom := float64(max(w-1, 1))
	for cx := range w {
		frac := core.Clamp01(cols[cx] / peak)
		levels[cx] = frac * float64(dotH)
		col := st.Heat(frac)
		if frac > 0.02 {
			q := uint64(math.Round((0.30 + 0.70*(float64(cx)/denom)) * 256))
			col = fadeMemo.load(fadeKey{color: string(col), q: uint16(q)}, func() lipgloss.Color {
				return fadeClamped(col, float64(q)/256, minGraphicContrast)
			})
		}
		colSides[cx] = sideMemo.loadKey(fgKey(col), func() [2]string {
			return styleSides(lipgloss.NewStyle().Foreground(col))
		})
	}

	// Build into one buffer rather than one Builder per row plus a
	// strings.Join copy: the rows are joined with "\n" immediately, so the
	// per-row Builders, the row-string slice and the Join's fresh copy were
	// three allocations (and two full-chart copies) for one chart string.
	// A drawn cell is the color run, the 3-byte braille rune, and the reset
	// run; a blank cell is one byte. The budget is the widest drawn cell, taken
	// from the runs themselves, because a fixed per-cell constant under-reserves
	// under a color profile (truecolor runs are ~19 bytes in, 4 out) and made
	// every row regrow and memmove several times a frame. A run-free profile
	// draws a bare rune, and the budget follows it to 3.
	cellBytes := brailleRuneBytes
	for _, sd := range colSides {
		cellBytes = max(cellBytes, len(sd[0])+brailleRuneBytes+len(sd[1]))
	}
	var out strings.Builder
	out.Grow(h * (w*cellBytes + 1))
	for cy := range h {
		if cy > 0 {
			out.WriteByte('\n')
		}
		for cx := range w {
			level := levels[cx]
			pattern := 0
			for sr := range 4 {
				dy := cy*4 + sr
				if float64(dotH-dy) <= level {
					pattern |= int(brailleRowMask[sr])
				}
			}
			// faint guides only where data leaves the bottom row empty
			if pattern == 0 && cy == h-1 && st.Grid[cx] {
				pattern = brailleGuideDot
			}
			if pattern == 0 {
				out.WriteByte(' ')
				continue
			}
			sd := colSides[cx]
			out.WriteString(sd[0])
			out.WriteRune(0x2800 + rune(pattern))
			out.WriteString(sd[1])
		}
	}
	return out.String()
}

// gaugeBar renders "━━━━── 62%": a heavy rule for the filled part, a dim one
// for the rest, then the percentage. No label, no brackets.
// barRunes and barRunesDim are prebuilt runs of the gauge's two glyphs,
// sliced by byte count (each glyph is one 3-byte rune) instead of built by
// strings.Repeat per call. 256 cells covers every caller: the widest gauge
// is capped at 20, and a wider ask falls back to Repeat in gaugeRun.
var (
	barRunes    = strings.Repeat("━", 256)
	barRunesDim = strings.Repeat("─", 256)
)

// gaugeRun is n copies of one gauge glyph: a slice of the prebuilt run when
// it is long enough, Repeat past it.
func gaugeRun(table string, glyph rune, n int) string {
	if n <= len(table)/3 {
		return table[:n*3]
	}
	return strings.Repeat(string(glyph), n)
}

func gaugeBar(pct float64, w int, heat func(float64) lipgloss.Color) string {
	if w < 3 {
		w = 3
	}
	pct = core.Clamp01(pct/100) * 100
	// Fill to the nearest cell, not by truncation: 99.9% labels "100%"
	// beside a bar one cell short when the fraction truncates. Rounding
	// the cell count keeps a full reading full; a 1%-of-ten-cells reading
	// still rounds to no cells, which is the bar's own granularity.
	filled := min(int(math.Round(pct/100*float64(w))), w)
	sides := fgRun(heat(pct))
	// The dim remainder takes the same memoized escape run as the filled
	// part: styleDim is a plain foreground in cDim, so fgRun(cDim) is its
	// prefix and suffix, and a Render here re-measured a one-rune rule on
	// every gauge of every frame.
	//
	// Each run is sliced out of the blanks table's glyph rows instead of
	// built by Repeat: a w-cell rule is one allocation either way, but
	// Repeat fills its result byte by byte in a loop and the slice is a
	// memmove off a constant that is already resident.
	bar := wrap(sides, gaugeRun(barRunes, '━', filled)) + wrap(fgRun(cDim), gaugeRun(barRunesDim, '─', w-filled))
	// The percentage is text, so it needs a foreground that holds 4.5:1 on
	// the painted cBase backdrop (WCAG 1.4.3). Left unstyled it inherited
	// the terminal's own fg — and on a light terminal profile that is
	// near-black text, which reads fine, but on a terminal whose default
	// fg is mid-grey it fell under the floor with no test able to see it,
	// because the palette tests only measured styled runs. cText is the
	// primary text color: always >= 4.5:1 on cBase.
	return bar + " " + wrap(valueFgRun(cText), fmtPct(pct))
}

// styleSides splits a style's rendering of one rune into the escape prefix and
// reset suffix around it, so a caller that draws many cells in the same color
// renders the style once instead of once per cell.
//
// The split reads the style's own output for a sentinel rune rather than
// composing the escape itself, so it tracks the active color profile: a
// terminal that gets truecolor, 256-color or no color at all gets exactly what
// Style.Render would have written for that profile, prefix and suffix included.
//
// A style writes the same prefix and the same suffix whatever it wraps, so
// prefix+suffix is the run's frame: the caller substitutes its own text
// between them and gets the bytes Style.Render would have produced.
func styleSides(st lipgloss.Style) [2]string {
	const sentinel = 'X'
	out := st.Render(string(rune(sentinel)))
	at := strings.IndexByte(out, sentinel)
	if at < 0 { // a profile that rewrote the rune: no prefix to recover
		return [2]string{out, ""}
	}
	return [2]string{out[:at], out[at+1:]}
}

// sideMemo holds the escape runs styleSides has already recovered. A chart
// fades one color per column, but the palette behind it is a handful of
// entries, so the same color comes back on the next frame and the run it
// resolved to is reused rather than re-rendered.
var sideMemo colorMemo[[2]string]

// fadeKey is the fade memo's identity: base color plus the quantized
// factor (0..256, see brailleChart). Packed as a struct it hashes without
// building a fresh string per column per frame — the concatenated key
// allocated once per drawn column, which the StaticFrame profile put at
// a third of a frame's objects.
type fadeKey struct {
	color string
	q     uint16
}

// fadeMemo holds brailleChart's faded colors, keyed by base color and
// quantized factor (see brailleChart). Bounded by colorMemoCap like the
// other memos, so a caller producing fresh keys falls back to computing.
var fadeMemo fadeMemoType

func (m *fadeMemoType) load(key fadeKey, build func() lipgloss.Color) lipgloss.Color {
	m.mu.Lock()
	if v, ok := m.items[key]; ok {
		m.mu.Unlock()
		return v
	}
	m.mu.Unlock()
	v := build()
	m.mu.Lock()
	if m.items == nil {
		m.items = make(map[fadeKey]lipgloss.Color, colorMemoCap)
	}
	if len(m.items) >= colorMemoCap {
		clear(m.items)
	}
	m.items[key] = v
	m.mu.Unlock()
	return v
}

type fadeMemoType struct {
	mu    sync.Mutex
	items map[fadeKey]lipgloss.Color
}

// wrap applies a style's escape run around s. It is Style.Render for text this
// package has already measured and knows to be a single line of cells: the
// render measured it with a grapheme-cluster walk to learn a length the caller
// already had.
func wrap(s [2]string, text string) string {
	if s[0] == "" && s[1] == "" {
		return text
	}
	return s[0] + text + s[1]
}
