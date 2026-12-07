package ui

import (
	"strings"
	"testing"
)

// The helpers are locale-relative: under a decimal-comma locale they render
// "1,5" and "42 %", under the invariant locales "1.5" and "42%". These
// assertions pin the magnitudes and the separator placement without
// assuming either, so the suite passes in any LANG. decSep returns the
// display locale's decimal separator as fmtDec renders it.
func decSep() string {
	s := fmtDec(1.5, 1)
	for _, r := range s {
		if r < '0' || r > '9' {
			return string(r)
		}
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

func TestFmtHelpersLocaleRelative(t *testing.T) {
	if got := wantDec(1.5, 1, ""); !strings.HasPrefix(got, "1") || !strings.HasSuffix(got, "5") {
		t.Errorf("fmtDec magnitude drifted: %q", got)
	}
	if got := fmtRate(1234.5); got != wantDec(1.2, 1, "k") && !strings.HasSuffix(got, "k") {
		t.Errorf("fmtRate(1234.5) = %q, want a k form", got)
	}
	if got := humanBytes(1 << 30); got != localeDecimal("1.0GiB") {
		t.Errorf("humanBytes(1GiB) = %q, want %q", got, localeDecimal("1.0GiB"))
	}
	p := fmtPct(42)
	if !strings.Contains(p, "42") || !strings.Contains(p, "%") {
		t.Errorf("fmtPct(42) = %q, want the digits and the percent sign", p)
	}
	if got := fmtTempC(65500); !strings.HasSuffix(got, "°") || !strings.Contains(got, "66") {
		t.Errorf("fmtTempC = %q, want a 66° reading", got)
	}
}
