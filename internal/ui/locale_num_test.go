package ui

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/text/number"

	"github.com/maci0/toktop/internal/core"
)

// The helpers are locale-relative: under a decimal-comma locale they render
// "1,5" and "42 %", under the invariant locales "1.5" and "42%". These
// assertions pin the magnitudes and the separator placement without
// assuming either, so the suite passes in any LANG. decSep returns the
// display locale's decimal separator as fmtDec renders it.
func decSep() string {
	// Derive the separator from the printer's own rendering, pinned
	// between the locale's 1 and 5: scanning for the first non-Latin
	// rune mistakes an Arabic-Indic digit for the separator under a
	// non-Latin numbering system.
	s := numPrinter.Sprintf("%v", number.Decimal(1.5,
		number.NoSeparator(), number.MinFractionDigits(1), number.MaxFractionDigits(1)))
	one, five := fmtInt(1), fmtInt(5)
	if strings.HasPrefix(s, one) && strings.HasSuffix(s, five) && len(s) > len(one)+len(five) {
		return s[len(one) : len(s)-len(five)]
	}
	return "."
}

func wantDec(v float64, prec int, suffix string) string {
	return strings.Replace(fmtDec(v, prec), decSep(), ".", 1) + suffix
}

// localeDecimal rewrites an invariant "."-decimal expectation into the
// display locale's separator, so a table written against "1.0k" still pins
// the magnitude under LANG=de_DE ("1,0k").
func localeDecimal(s string) string {
	if decSep() == "." {
		return s
	}
	return strings.Replace(s, ".", decSep(), 1)
}

// localeDigits rewrites an invariant Latin-digit expectation into the
// numeric locale's digits, field by field, so a table written against
// "42s"/"1h02m"/"nv0" still pins the magnitude and padding under LANG=ar
// (٤٢s / ١h٠٢m / nv٠). Each Latin digit maps through fmtInt's own rendering
// of that digit, so the expectation follows the printer's script.
func localeDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteString(fmtInt(int64(r - '0')))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func TestFmtHelpersLocaleRelative(t *testing.T) {
	if got := fmtDec(1.5, 1); !strings.HasPrefix(got, fmtInt(1)) || !strings.HasSuffix(got, fmtInt(5)) {
		t.Errorf("fmtDec magnitude drifted: %q", got)
	}
	if got := fmtRate(1234.5); got != localeDigits(wantDec(1.2, 1, "k")) && !strings.HasSuffix(got, "k") {
		t.Errorf("fmtRate(1234.5) = %q, want a k form", got)
	}
	if got, want := humanBytes(1<<30), localeDigits(localeDecimal("1.0GiB")); got != want {
		t.Errorf("humanBytes(1GiB) = %q, want %q", got, want)
	}
	p := fmtPct(42)
	if !strings.Contains(p, localeDigits("42")) {
		t.Errorf("fmtPct(42) = %q, want the locale's 42", p)
	}
	if got := fmtTempC(65500); !strings.HasSuffix(got, "°") || !strings.Contains(got, localeDigits("66")) {
		t.Errorf("fmtTempC = %q, want a locale-66° reading", got)
	}
	// fmtInt/fmtUint follow the numeric locale's digits without grouping:
	// Latin under de/en, Arabic-Indic under ar. Equality with the printer
	// pins both the digit script and NoSeparator (a grouped rendering of
	// 1234 would carry the locale's group separator).
	if got := fmtInt(0); got != numPrinter.Sprintf("%v", number.Decimal(0, number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0))) {
		t.Errorf("fmtInt(0) = %q, want the numeric locale's zero", got)
	}
	if got, want := fmtInt(1234), numPrinter.Sprintf("%v", number.Decimal(1234, number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0))); got != want {
		t.Errorf("fmtInt(1234) = %q, want ungrouped %q", got, want)
	}
	if got := fmtUint(2); got != numPrinter.Sprintf("%v", number.Decimal(uint64(2), number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0))) {
		t.Errorf("fmtUint(2) = %q, want the numeric locale's two", got)
	}
	fixed := time.Date(2026, 1, 2, 13, 5, 7, 0, time.UTC)
	rendered := fmtClock(fixed)
	h, m, s := fixed.Clock()
	wantClock := timePrinter.Sprintf("%02d:%02d:%02d", h, m, s)
	if rendered != wantClock {
		t.Errorf("fmtClock = %q, want the time locale's %q", rendered, wantClock)
	}
	if timeInvFast && rendered != fixed.Format("15:04:05") {
		t.Errorf("fmtClock invariant path = %q, want %q", rendered, fixed.Format("15:04:05"))
	}
	// fmtDur's components are counts beside fmtRate/fmtCount output, so
	// they follow the numeric locale's digits and zero-padding through the
	// printer, not the invariant Sprintf/d.String() forms.
	if got, want := fmtDur(90*time.Second), numPrinter.Sprintf("%dm%02ds", int64((90*time.Second)/time.Minute), int64((90*time.Second)/time.Second)%60); got != want {
		t.Errorf("fmtDur(90s) = %q, want the numeric locale's %q", got, want)
	}
	if got, want := fmtDur(30*time.Second), numPrinter.Sprintf("%ds", int64(30)); got != want {
		t.Errorf("fmtDur(30s) = %q, want the numeric locale's %q", got, want)
	}
	if got, want := fmtDur(2*time.Hour+3*time.Minute), numPrinter.Sprintf("%dh%02dm", int64(2), int64(3)); got != want {
		t.Errorf("fmtDur(2h3m) = %q, want the numeric locale's %q", got, want)
	}
}

// The host identity strip names driver families in the order a reader of
// the display locale expects, beside the agent-name tie-break that already
// collates. Byte order put every non-ASCII key behind zebra; the strip
// must not be the one user-facing list still sorted that way. Uncapped
// segments keep the whole joined line in view, so the order is asserted
// on the full string rather than a clipped prefix.
func TestHostSegmentsCollatesDriverKeys(t *testing.T) {
	sy := &core.SysSample{Drivers: map[string]string{
		"zebra": "1", "\u00c9clair": "2", "eclair": "3", "\u00c4pfel": "4", "cuda": "12.4",
	}}
	segs := hostSegments(sy, hostSegmentLimits{}, true)
	if len(segs) != 1 {
		t.Fatalf("got %d segments, want 1: %q", len(segs), segs)
	}
	line := segs[0]
	order := []string{"\u00c4pfel", "cuda", "eclair", "\u00c9clair", "zebra"}
	prev := -1
	for _, key := range order {
		idx := strings.Index(line, key)
		if idx < 0 {
			t.Fatalf("driver segment lost key: %q", line)
		}
		if idx <= prev {
			t.Errorf("driver order in %q: key at %d does not follow previous at %d", line, idx, prev)
		}
		prev = idx
	}
}
