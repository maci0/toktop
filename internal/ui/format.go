package ui

// Formatting and small layout helpers used by the renderers in ui.go:
// number/duration/byte formatting plus visible-width text cutting.
// Rendering primitives live in spark.go, styles in theme.go.

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/rivo/uniseg"
	"golang.org/x/text/message"
	"golang.org/x/text/number"

	"github.com/maci0/toktop/internal/core"
)

// numPrinter renders the dashboard's numbers in the numeric locale
// (core.NumericTag): the decimal separator and percent placement follow the
// operator's locale (de renders 1,5 and "42 %"; ar-EG renders percent with
// its marks) instead of Go's invariant ".". Grouping stays off
// (number.NoSeparator): the compact capital suffixes (1.0k, 12.5M) are the
// grouping, and inserting locale group marks into a 4-cell field would
// overflow its budget. Digits stay Latin (the pattern's numbering system):
// a terminal table is scanned by magnitude, and mixing digit scripts across
// adjacent panels would break that scan; the separator is the locale fact
// a reader misreads (1.5 read as 15 in a decimal-comma locale).
//
// The root and English locales (no LANG, LANG=C, en_US) render exactly as
// the old "%.Nf" calls did, so they keep the fast path: the frame path
// allocates per cell (see TestStaticFrameAllocBudget) and number.Decimal
// allocates several objects per call. Any other locale pays that cost on
// the numbers it actually formats.
var numPrinter = message.NewPrinter(core.NumericTag())

// numInvFast reports whether the display locale's number patterns are the
// invariant ones ("." separator, "42%" percent): the root tag and English,
// which is also what most terminals run. Those keep the fast "%.Nf" path
// the frame budget requires; any other locale renders through
// x/text/number. Computed once: the tag is fixed at startup. Language
// alone does not settle it (en-150 renders "1,5", en-u-nu-arab renders
// Arabic-Indic digits), so it is the printer-output check in core.
var numInvFast = core.InvariantNumericFast()

// fmtDec renders v with exactly prec fraction digits, in the display
// locale. It replaces the "%.Nf" calls whose "." a decimal-comma reader
// parses as a thousands mark.
func fmtDec(v float64, prec int) string {
	if numInvFast && prec >= 0 {
		// strconv.AppendFloat is the call fmt's %f verb makes internally, so
		// the bytes are the same; going through Sprintf additionally built
		// and pooled a printer per call. A frame formats a few hundred
		// numbers, and each of those was an allocation the budget test
		// counted. The 32-byte scratch covers every value this package
		// formats (prec is 0, 1 or 2 and the magnitudes are rates, counts
		// and temperatures); a wider one grows the slice and stays correct.
		var buf [32]byte
		return string(strconv.AppendFloat(buf[:0], v, 'f', prec, 64))
	}
	if numInvFast {
		return fmt.Sprintf("%.*f", prec, v)
	}
	return numPrinter.Sprintf("%v", number.Decimal(v,
		number.NoSeparator(),
		number.MinFractionDigits(prec), number.MaxFractionDigits(prec)))
}

// fmtPct renders a 0..100 percentage with no fraction digits, in the
// display locale: the percent sign's side and spacing are the locale's.
func fmtPct(v float64) string {
	if numInvFast {
		// The %.0f%% fast path of fmtDec, percent included before the one
		// string conversion, so a percentage costs one allocation not two.
		var buf [32]byte
		return string(append(strconv.AppendFloat(buf[:0], v, 'f', 0, 64), '%'))
	}
	return numPrinter.Sprintf("%v", number.Percent(v/100,
		number.NoSeparator(),
		number.MinFractionDigits(0), number.MaxFractionDigits(0)))
}

// timePrinter renders clock stamps in the LC_TIME locale (core.TimeTag):
// its numbering system decides the digits (ar renders ١٣:٠٥:٠٧), while the
// 24-hour HH:MM:SS field order and colon stay, matching the fixed-width
// column every stamp shares.
var timePrinter = message.NewPrinter(core.TimeTag())

// timeInvFast reports whether the time locale's digits are the invariant
// Latin ones: the root tag and English keep the time.Time.Format fast path
// below (and every pinned test expectation), any other locale renders its
// digits through the printer. Arabic-Indic digits are two bytes each, so
// a stamp in that locale is wider than eight cells; callers measure the
// rendered string with widthOf rather than assuming a length.
var timeInvFast = func() bool {
	tag := core.TimeTag()
	if tag.IsRoot() {
		return true
	}
	// Language alone does not settle the digits: en-u-nu-arab renders
	// Arabic-Indic clock digits with base "en". The invariant path is
	// taken only when the printer's own clock spelling is Latin.
	return message.NewPrinter(tag).Sprintf("%02d:%02d:%02d", 5, 7, 9) == "05:07:09"
}()

// fmtClock renders t as HH:MM:SS in the time locale.
func fmtClock(t time.Time) string {
	if timeInvFast {
		return t.Format("15:04:05")
	}
	h, m, s := t.Clock()
	return timePrinter.Sprintf("%02d:%02d:%02d", h, m, s)
}

// fmtInt renders an integer count in the numeric locale without grouping
// (the compact suffixes are the grouping, as fmtDec's comment): digit
// script follows the locale, so ar counts read ٢/٣ beside ١٫٥ decimals
// while de/en keep Latin digits. Callers format counts that sit beside
// fmtDec/fmtPct output; routing them through fmt here made ar show
// Latin counts next to Arabic decimals.
func fmtInt(v int64) string {
	if numInvFast {
		return strconv.FormatInt(v, 10)
	}
	return numPrinter.Sprintf("%v", number.Decimal(v, number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0)))
}

// fmtUint is fmtInt for the unsigned counts (running/waiting, GPU index).
func fmtUint(v uint64) string {
	if numInvFast {
		return strconv.FormatUint(v, 10)
	}
	return numPrinter.Sprintf("%v", number.Decimal(v, number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0)))
}

// pad2Int renders v (0..59) as a two-cell field in the numeric locale:
// fmtInt, zero-padded on the left with the locale's own zero digit. A
// Latin "0" prefix via %02d would wedge a Latin glyph inside Arabic-Indic
// digits ("٥m0٣s"); the pad is the locale fact, the count is fmtInt's.
func pad2Int(v int64) string {
	s := fmtInt(v)
	if widthOf(s) >= 2 {
		return s
	}
	zero := fmtInt(0)
	for i := 0; i < 2-widthOf(s); i++ {
		s = zero + s
	}
	return s
}

func primaryModel(p core.ProviderSnapshot) string {
	if len(p.Models) > 0 {
		return p.Models[0].Name
	}
	return "-"
}

func norm(v, vMax float64) float64 {
	if vMax <= 0 || math.IsNaN(vMax) || !(v > 0) {
		return 0
	}
	return core.Clamp01(v / vMax)
}

// unitRound is the fraction a value must reach in the next unit up for the
// rounded rendering to cross the boundary: 999.5 to "%.0f" prints 1000, and
// 999.95 to "%.1f" prints 1000.0. The unit is chosen on the rounded value, so
// a count or rate reads 1.0M rather than 1000.0k, and the same magnitude does
// not change spelling across a boundary.
//
// Both are compared in the unit the rendering is about to use: fmtRate and
// fmtCount have already computed k, and fmtMs compares the millisecond value
// on its way to seconds. Comparing in the caller's own unit instead is what
// puts a k on a rate below a thousand.
const (
	unitRound   = 999.95
	unitRoundTo = 999.5
)

// Values past which the scaled form changes spelling. rateNoDecimal is where a
// rate drops its decimal (10.0k/tok/s reads better as 10k, and a dot-separated
// rate looks like a float the reader must convert); countNoDecimal is where a
// count changes unit to M, keeping its one decimal since the trailing zero
// there is uniform, and gigaNoDecimal is the same step for G. Every tier
// keeps one decimal, so the unit changes spelling on a rounded value rather
// than on a bare multiple: that is what stops the M form printing "1000.0M"
// for a count of 999,950,000 and the k form printing "1000k" for 999,500.
const (
	rateNoDecimal  = 10000
	countNoDecimal = 1000000
	gigaNoDecimal  = 1000000000
	// teraNoDecimal is the same step one tier further up, and it is not
	// hypothetical: core.MaxEventTokens (1<<40, the ceiling both event
	// producers clamp to and every retained sum saturates at) is a magnitude
	// the G form cannot name. A window that saturated printed "1000000.0G",
	// so the ladder stopped a magnitude one tier too low and named the next
	// one instead.
	teraNoDecimal = 1000000000000
)

// The k suffix starts at a whole thousand, the same place fmtCount starts
// it: 999 reads "999" and 1000 reads "1.0k", so no rate under a thousand
// carries the unit of a rate over it. unitRoundTo is the threshold for a
// value about to be divided by a larger unit (fmtMs, where ms is compared
// against it before the switch to seconds), not one to compare a raw
// tok/s count against.
func fmtRate(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmtDec(0, 1)
	}
	k := v / 1000
	switch {
	case k/1000/1000 >= unitRound:
		// The same overflow one tier further up, for the same reason the G arm
		// exists at all: a rate that saturates (a sender claiming more tokens
		// than core.MaxEventTokens over a one-millisecond span is a rate of
		// 10^15) printed "1000000.0G", the G form naming a magnitude it
		// cannot hold.
		return fmtDec(k/1000/1000/1000, 1) + "T"
	case k/1000 >= unitRound:
		// Past this point the M form cannot hold the value either, for the
		// same reason the k form cannot: "%.1f" of 999.95 prints 1000.0, so a
		// rate of 999,950,000 reads as 1,000,000,000.
		return fmtDec(k/1000/1000, 1) + "G"
	case k >= unitRound:
		// Past this point the k form cannot hold the value: "%.0f" of 999.95
		// prints 1000, so a rate of 999,950 reads as 1,000,000. The M form
		// is fmtCount's, for the reason unitRound gives.
		return fmtDec(k/1000, 1) + "M"
	case k >= unitRoundTo:
		// "%.0f" rounds 999.5 up, so every rate from 999,500 to 999,950
		// printed "1000k" in the arm below. The decimal keeps the k
		// honest right up to the M boundary.
		return fmtDec(k, 1) + "k"
	case v >= rateNoDecimal:
		// Safe to drop the decimal: %.0f is exact over [10000, 999500).
		return fmtDec(k, 0) + "k"
	case v >= 1000:
		return fmtDec(k, 1) + "k"
	case v >= 100:
		return fmtDec(v, 0)
	default:
		return fmtDec(v, 1)
	}
}

func fmtCount(n int64) string {
	k := float64(n) / 1000
	switch {
	case n >= teraNoDecimal || k/1000/1000 >= unitRound:
		// The T tier, for the reason humanBytes has one: a session total that
		// saturated at core.MaxEventTokens (1<<40) printed "1000000.0G", which
		// is the same overflow the G arm below was added to stop, one tier up.
		// The count comparison is on n, the exact int64, because
		// teraNoDecimal is an exact integer boundary and n carries the whole
		// value up to 2^53; the scaled comparison covers a count past 2^53,
		// where k/1000/1000 still orders the value correctly even though the
		// last division has lost the low digits.
		return fmtDec(k/1000/1000/1000, 1) + "T"
	case n >= gigaNoDecimal || k/1000 >= unitRound:
		// The same overflow the M arm below is guarded against, one tier up:
		// a session total past a billion tokens printed "1000.0M", which is
		// the M form already carrying a magnitude it cannot name. The
		// count comparison is on n, the exact int64, because
		// gigaNoDecimal is an exact integer boundary and n carries the
		// whole value up to 2^53; the scaled comparison covers a count
		// past 2^53, where k/1000 still orders the value correctly even
		// though k/1000/1000 has lost the low digits.
		return fmtDec(k/1000/1000, 1) + "G"
	case n >= countNoDecimal || k >= unitRound:
		return fmtDec(k/1000, 1) + "M"
	case n >= 1000:
		return fmtDec(k, 1) + "k"
	default:
		return fmtDec(float64(n), 0)
	}
}

func fmtMs(ms float64) string {
	if !(ms > 0) || math.IsInf(ms, 0) {
		return "-"
	}
	// unitRoundTo, for the reason unitRound gives: the unit is chosen on the
	// value as rendered, so 999.6 does not print "1000ms" one frame before
	// 1000 prints "1.00s".
	if ms >= unitRoundTo {
		return fmtDec(ms/1000, 2) + "s"
	}
	return fmtDec(ms, 0) + "ms"
}

func fmtDur(d time.Duration) string {
	if d < 0 {
		// A future event (sender clock ahead) or a stepped wall clock can
		// yield a negative idle/uptime; "idle -5s" is not a duration.
		d = 0
	}
	d = d.Truncate(time.Second)
	// Every field goes through fmtInt, not d.String() or %d: durations sit
	// beside the header counts and rates in the same row ("session …",
	// "idle …"), and under an Arabic-Indic numeric locale those render
	// Arabic digits while a Latin duration would mix scripts in one scan —
	// the same rule fmtInt's comment gives for counts beside fmtDec output.
	// The trailing field keeps its two-cell zero padding ("1h02m"), rendered
	// by padding the localized digits, so an Arabic-Indic zero pads in its
	// own script rather than as a Latin "0" wedged inside Arabic digits.
	if d < time.Minute {
		return fmtInt(int64(d/time.Second)) + "s"
	}
	// Past an hour, minutes-only strings ("75m30s") make the reader do the
	// hours math; uptimes and agent idle spans routinely cross that mark.
	// int64, not int: a 32-bit int wraps a duration past ~68 years of
	// seconds, which host uptime can approach; the hour/minute breakdown
	// would then print garbage.
	if d < time.Hour {
		return fmtInt(int64(d/time.Minute)) + "m" + pad2Int(int64(d/time.Second)%60) + "s"
	}
	return fmtInt(int64(d/time.Hour)) + "h" + pad2Int(int64(d/time.Minute)%60) + "m"
}

// humanBytes renders a byte count. The KiB tier exists because a sub-MiB
// value (a small size_vram) would otherwise round to a flat "0MiB", reading
// as no allocation at all.
//
// The TiB tier is the same overflow unitRound guards for fmtCount, one unit
// up: "%.1f" of 1023.95 prints 1024.0, so a host with 2TiB of RAM printed
// "2048.0GiB" and a saturated VRAM sum printed "16777216.0GiB". Both are
// magnitudes the GiB tier cannot name, and the longer suffix costs a column
// the footer budgets for a shorter one, so the unit is chosen before the
// rendering rather than after.
func humanBytes(b uint64) string {
	const g = 1 << 30
	// The unit is chosen on the value as rendered, the rule fmtCount and
	// fmtRate follow: "%.1f" of 1023.95GiB prints 1024.0GiB beside a 1.0TiB
	// one byte-flip later, and "%.0f" of 1023.5MiB prints 1024MiB. Promote
	// at the rounding threshold, not at the unit boundary.
	if b >= 1024*g || float64(b)/g >= 1023.95 {
		return fmtDec(float64(b)/(g*1024), 1) + "TiB"
	}
	if b >= g || float64(b)/(1<<20) >= 1023.5 {
		return fmtDec(float64(b)/g, 1) + "GiB"
	}
	if b >= 1<<20 || float64(b)/(1<<10) >= 1023.5 {
		return fmtDec(float64(b)/(1<<20), 0) + "MiB"
	}
	return fmtDec(float64(b)/(1<<10), 0) + "KiB"
}

// humanBytesShort is the compact form used in the system strip. Same unit,
// shorter suffix: the strip has no room for "iB". The TiB tier carries the
// same rounding humanBytes guards: without it a host with 2TiB of RAM read
// "2048G", and the G tier below is the whole number its suffix promises
// only up to the point "%.0f" still has three digits to print.
func humanBytesShort(b uint64) string {
	const m = 1 << 20
	// Same rendered-value rule as humanBytes: "%.0f" of 1023.5G prints
	// 1024G beside 1.0T, and "%.0f" of 1023.5M prints 1024M.
	if b >= 1024<<30 || float64(b)/(1<<30) >= 1023.5 {
		return fmtDec(float64(b)/(1<<40), 1) + "T"
	}
	if b >= 10<<30 {
		return fmtDec(float64(b)/(1<<30), 0) + "G"
	}
	if b >= 1<<30 || float64(b)/m >= 1023.5 {
		return fmtDec(float64(b)/(1<<30), 1) + "G"
	}
	if b >= m || float64(b)/(1<<10) >= 1023.5 {
		return fmtDec(float64(b)/m, 0) + "M"
	}
	return fmtDec(float64(b)/(1<<10), 0) + "K"
}

// plainWidth returns the visible width of s when every rune is single-cell,
// else -1. The Width fast path: every frame calls Width on dozens of short
// labels ("TOKTOP", "engine-0", "v0.12.0") and on whole chart and border
// lines, and Width splits on "\n" (genSplit alloc) then walks graphemes.
// Printable ASCII is one cell per byte, and a rune in singleCellRunes is one
// cell per rune, so a byte scan answers for both. Everything else falls back to
// Width, which knows about wide runes and combining marks.
//
// SGR and OSC escape sequences are skipped rather than treated as a bail: the
// styled strings are most of what a frame measures (every chart row, every
// panel body, every clipped frame line), and each one otherwise sent Width
// through a grapheme-cluster walk to arrive at the same count. An escape shape
// this does not recognize is a bail, not a guess.
func plainWidth(s string) int {
	w := 0
	for i := 0; i < len(s); {
		// Printable-ASCII run: one cell per byte, no per-byte width of a
		// run. Most measured lines are ASCII outside their escapes and
		// chart glyphs, and the inner loop decodes nothing. Any byte
		// outside 0x20..0x7E (ESC, a control, a non-ASCII lead) stops the
		// run and takes the general path below.
		start := i
		for i < len(s) && s[i] >= 0x20 && s[i] < 0x7f {
			i++
		}
		if i > start {
			w += i - start
			continue
		}
		c := s[i]
		if c == 0x1b {
			next, ok := skipEscape(s, i+1)
			if !ok {
				return -1
			}
			i = next
			continue
		}
		if c < 0x20 || c >= 0x7f {
			// The frame's own glyphs -- box drawing (U+2500..255F), block
			// elements and braille (U+2800..28FF) -- are three-byte runes
			// under lead 0xE2, and singleCellRunes holds both families
			// whole, so a second byte of 0x94..0x97 or 0xA0..0xAB with
			// valid continuations is one cell without decoding the rune
			// or binary-searching the table for it. The StaticFrame
			// profile puts those two rune families at most of plainWidth's
			// non-ASCII work; every other shape still decodes below.
			if c == 0xe2 && i+2 < len(s) && s[i+1]&0xc0 == 0x80 && s[i+2]&0xc0 == 0x80 &&
				((s[i+1] >= 0x94 && s[i+1] <= 0x97) || (s[i+1] >= 0xa0 && s[i+1] <= 0xab)) {
				i += 3
				w++
				continue
			}
			r, size := utf8.DecodeRuneInString(s[i:])
			if !singleCellRune(r) {
				return -1
			}
			i += size
			w++
			continue
		}
		i++
		w++
	}
	return w
}

// singleCellRunes are the ranges plainWidth counts one cell per rune in. Each
// is a run of code points lipgloss.Width reports as one cell, and each holds
// no Extend, SpacingMark, regional indicator or emoji code point, so no two
// neighbours in them join into one grapheme cluster: a per-rune count is
// therefore the same answer a cluster walk arrives at.
//
// Box drawing and braille dots carry the charts and the panel frames, and the
// typographic marks (dashes, quotes, arrows, daggers, ellipsis) and Latin-1
// punctuation carry the labels. Wide and zero-width code points (CJK, Hangul,
// combining accents, emoji) are outside every range, so they still defer.
var singleCellRunes = [...][2]rune{
	{0x00A0, 0x00AC},
	{0x00AE, 0x00FF},
	{0x2000, 0x200A},
	{0x2010, 0x2027},
	{0x202F, 0x205F},
	{0x2070, 0x20CF},
	{0x20F1, 0x22FF},
	{0x2500, 0x25FC},
	{0x25FF, 0x25FF},
	{0x2700, 0x2704},
	{0x2706, 0x2709},
	{0x270C, 0x2727},
	{0x2729, 0x274B},
	{0x274D, 0x274D},
	{0x274F, 0x2752},
	{0x2756, 0x2756},
	{0x2758, 0x2794},
	{0x2798, 0x27AF},
	{0x27B1, 0x27BE},
	{0x2800, 0x28FF},
}

// The table is searched, not walked: plainWidth calls this for every
// box-drawing, braille and typographic rune in a frame, and the panels are
// built mostly of them. The linear scan read up to 20 pairs per rune, which
// the StaticFrame profile put at 15% of the frame's instructions on its own;
// a binary search over the same sorted table answers in five comparisons.
// The fuzz test over plainWidth and the two tests above pin the answer, so the
// ranges are already known sorted and disjoint.
func singleCellRune(r rune) bool {
	lo, hi := 0, len(singleCellRunes)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if r < singleCellRunes[mid][0] {
			hi = mid
		} else if r > singleCellRunes[mid][1] {
			lo = mid + 1
		} else {
			return true
		}
	}
	return false
}

// skipEscape returns the index just past one escape sequence whose ESC is at
// i-1, for the two shapes that carry no cells: CSI and OSC.
// ok is false for anything else, so a string with a sequence this does not
// model is measured by lipgloss instead of by a rule that might be wrong.
//
// An unterminated sequence is a bail: swallowing the rest of the string would
// report a width for a payload whose cells were never counted. So is every
// shape but CSI and OSC. ESC followed by a plain byte is a two-byte escape to
// a terminal, but the escape this measures against resolves it differently:
// "\x1bX0" measures 0 cells there and one cell here, and a two-cell answer for
// "\x1bXab" against none. The styled strings the frame measures are all CSI
// (SGR) or OSC, so declining the rest costs the fast path nothing and keeps it
// from answering a shape it has no rule for.
func skipEscape(s string, i int) (int, bool) {
	if i >= len(s) {
		return 0, false
	}
	switch s[i] {
	case '[': // CSI: parameter bytes 0x30-0x3F, then intermediates 0x20-0x2F,
		// then the final byte 0x40-0x7E. The two classes are walked in that
		// order because the sequence puts them there: "\x1b[ 0A" carries a
		// parameter after an intermediate, which is malformed, and measuring
		// it as a well-formed sequence would report a cell fewer than the
		// escape it is not.
		i++
		for i < len(s) && s[i] >= 0x30 && s[i] <= 0x3f {
			i++
		}
		for i < len(s) && s[i] >= 0x20 && s[i] <= 0x2f {
			i++
		}
		if i < len(s) && s[i] >= 0x40 && s[i] <= 0x7e {
			return i + 1, true
		}
		return 0, false
	case ']': // OSC: terminated by BEL or ST (ESC backslash). A body carrying a
		// control byte is a bail, the way a control byte in a CSI body is:
		// lipgloss resolves "\x1b]\x1a0\a" to a cell, this scan to none, and
		// the difference lands in the column the row is padded to.
		i++
		for i < len(s) {
			switch c := s[i]; {
			case c == 0x07:
				return i + 1, true
			case c == 0x1b:
				if i+1 < len(s) && s[i+1] == '\\' {
					return i + 2, true
				}
				return 0, false
			case c < 0x20 || (c >= 0x7f && c <= 0x9f):
				return 0, false
			}
			i++
		}
		return 0, false
	default:
		return 0, false
	}
}

func widthOf(s string) int {
	if w := plainWidth(s); w >= 0 {
		return w
	}
	return lipgloss.Width(s)
}

// shorten truncates s to n visible cells with an ellipsis. Cells, not
// runes: CJK and other wide glyphs occupy two columns, and cutting by rune
// count would let the result render wider than n and break panel alignment.
// The cut also only ever lands between grapheme clusters (user-perceived
// characters): slicing a flag emoji into lone regional indicators or an
// accented letter off its combining mark would print garbage in the pane. A
// ZWJ the cut strands is dropped, the rule core.TruncateClusters applies for
// the same reason.
//
// The strings shortened here are the agent names, model ids, notes, engine
// labels and event text a run displays, so they arrive in every script the
// engines and agents using it happen to speak: Latin with combining marks,
// CJK, Cyrillic, Arabic, Devanagari, and emoji built from ZWJ sequences. A cut
// has to be right for all of them, which is why it counts cells rather than
// runes (CJK and most emoji are two columns wide) and lands on cluster
// boundaries rather than byte or rune ones.
func shorten(s string, n int) string {
	if n <= 0 {
		return ""
	}
	// Probe first: most inputs fit, and the probe is one grapheme walk
	// without building output. The builder below only runs on overflow,
	// where its cost is unavoidable. A single-scan variant built on every
	// call and raised per-frame allocs (8316 to 8682 at 200x50).
	if widthOf(s) <= n {
		return s
	}
	var b strings.Builder
	w := 0
	state := -1
	for rest := s; rest != ""; {
		var cluster string
		cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
		rw := lipgloss.Width(cluster)
		if w+rw > n-1 { // reserve one cell for the ellipsis
			break
		}
		b.WriteString(cluster)
		w += rw
	}
	// A cluster boundary is not always far enough back to avoid a stranded
	// joiner, which is why core.TruncateClusters and core.TailClusters drop
	// them at both ends: a base letter with a trailing ZWJ is one cluster to
	// uniseg and the emoji it points at is the next, so the cut above lands
	// between the two and the joiner survives into the result. A joiner with
	// nothing on one side of it has lost its partner, and a pane printing one
	// renders a mark no reader can name.
	//
	// The joiners are dropped here for the same reason the sanitizer keeps
	// them everywhere else: these strings are agent names, model ids, notes
	// and engine labels in any script, and ZWJ is what every emoji sequence is
	// built from, so "café" + U+200D is an input this cut really takes.
	return strings.TrimRight(strings.TrimLeft(b.String(), core.ZWJ), core.ZWJ) + "…"
}

// clip cuts a rendered (possibly styled) line to w visible cells, appending
// an ellipsis when it has to. Styling is dropped across the whole line, since
// strip removes escape sequences; good enough for our own strings.
func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if widthOf(s) <= w {
		return s
	}
	return shorten(strip(s), w)
}

// strip is core.SanitizeText under a shorter name, for the untrusted strings
// (engine-supplied names, agent events) that must never reach the raw
// terminal. Width clipping is clip's job, and happens after this.
func strip(s string) string { return core.SanitizeText(s) }

// blanks is the pad every layout helper fills with. Slicing a constant
// instead of calling strings.Repeat keeps a row that needs padding from
// allocating one: padBlock pads every line of every panel and joinBlocks and
// joinAcross pad every row of every block, once per frame. A gap wider than
// the table falls back to strings.Repeat, which no terminal reaches.
const blanks = "                                                                " +
	"                                                                " +
	"                                                                " +
	"                                                                "

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	if n <= len(blanks) {
		return blanks[:n]
	}
	return strings.Repeat(" ", n)
}

func padTo(s string, w int) string {
	if gap := w - widthOf(s); gap > 0 {
		return s + spaces(gap)
	}
	return s
}

func padStart(s string, w int) string {
	if gap := w - widthOf(s); gap > 0 {
		return spaces(gap) + s
	}
	return s
}

// joinSpread places a left segment row and right segment on one padded line.
func joinSpread(left, right string, width int) string {
	lw := widthOf(left)
	rw := widthOf(right)
	gap := max(width-lw-rw, 1)
	return left + spaces(gap) + right
}

func dim(s string) string {
	// styleDim is a plain foreground in cDim, so fgRun(cDim) is its escape
	// run, memoized: dim() is called for every dim cell of every frame, and
	// a Render re-measured each one. wrap is Render's bytes for the
	// single-line text dim() is handed, which is all a cell ever is.
	return wrap(fgRun(cDim), s)
}

// joinBlocks concatenates blocks vertically, padding every row of the result
// to the widest row across all of them. It is lipgloss.JoinVertical measured
// with widthOf: that call was a fifth of a frame's CPU, spent splitting each
// block and re-measuring rows this package had already cut to a known width.
//
// Each row is measured once, in the pass that splits the blocks, and the
// widths are kept for the copy. Measuring again while padding walked the
// frame's whole byte volume a second time per frame.
func joinBlocks(blocks ...string) string {
	if len(blocks) == 0 {
		return ""
	}
	if len(blocks) == 1 {
		return blocks[0] // a lone block is already the join, trailing rows and all
	}
	rows := make([][]string, len(blocks))
	widths := make([][]int, len(blocks))
	widest := 0
	total := 0
	for i, b := range blocks {
		rows[i] = strings.Split(b, "\n")
		total += len(rows[i])
		ws := make([]int, len(rows[i]))
		for j, ln := range rows[i] {
			w := widthOf(ln)
			ws[j] = w
			if w > widest {
				widest = w
			}
		}
		widths[i] = ws
	}
	var out strings.Builder
	out.Grow(total * (widest + 1))
	for i, lines := range rows {
		for j, ln := range lines {
			out.WriteString(ln)
			if gap := widest - widths[i][j]; gap > 0 {
				out.WriteString(spaces(gap))
			}
			out.WriteByte('\n')
		}
	}
	// The trailing newline JoinVertical does not leave behind.
	s := out.String()
	return strings.TrimSuffix(s, "\n")
}

// joinAcross is joinBlocks' sibling for side-by-side blocks: every block is
// padded to its own width and the rows of all of them are zipped, with the
// shorter blocks blank-filled at the bottom (lipgloss.Top). The width each
// block is padded to is recorded while it is walked for the row count, so a
// block list is measured once and copied once. The width of each row is
// recorded beside its line, because the copy pass needs the gap under that
// row, and measuring it there re-walked every row of the frame.
//
// The blocks here are panels of a known inner width, so this is the same
// result lipgloss.JoinHorizontal produces without its per-row width walk.
func joinAcross(blocks ...string) string {
	if len(blocks) == 0 {
		return ""
	}
	if len(blocks) == 1 {
		return blocks[0]
	}
	rows := make([][]string, len(blocks))
	rowWidths := make([][]int, len(blocks))
	widths := make([]int, len(blocks))
	height := 0
	for i, b := range blocks {
		rows[i] = strings.Split(b, "\n")
		ws := make([]int, len(rows[i]))
		for j, ln := range rows[i] {
			w := widthOf(ln)
			ws[j] = w
			if w > widths[i] {
				widths[i] = w
			}
		}
		rowWidths[i] = ws
		height = max(height, len(rows[i]))
	}
	var out strings.Builder
	out.Grow(height * (len(blocks) + 1))
	for row := range height {
		if row > 0 {
			out.WriteByte('\n')
		}
		for i, lines := range rows {
			if row >= len(lines) {
				out.WriteString(spaces(widths[i]))
				continue
			}
			out.WriteString(lines[row])
			if gap := widths[i] - rowWidths[i][row]; gap > 0 {
				out.WriteString(spaces(gap))
			}
		}
	}
	return out.String()
}
