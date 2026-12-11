package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/maci0/toktop/internal/core"
)

// The plain report is the screen-reader frame: its contract is words in
// reading order, with the decorative glyphs the drawn frame spends on
// badges stripped out. The paused and probing lines carried ‖ and ● —
// the header's and PROBES title's badge art — so a reader met a nameless
// symbol immediately before the word it decorated (WCAG 1.1.1). The
// words stay; the glyphs do not.
func TestPlainPausedAndProbingLinesCarryNoBadgeGlyphs(t *testing.T) {
	m := New(Config{Version: "t", Plain: true, Prober: func() {}}, nil)
	m.w, m.h, m.ready, m.clock = 110, 36, true, time.Now()
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "e", OK: true}}}
	m.paused = true
	m.probeReq = m.clock
	out := m.View()
	for _, g := range []string{"‖", "●"} {
		if strings.Contains(out, g) {
			t.Errorf("plain view carries drawn-badge glyph %q (WCAG 1.1.1):\n%s", g, out)
		}
	}
	for _, want := range []string{"PAUSED", "probing…"} {
		if !strings.Contains(out, want) {
			t.Errorf("plain view missing %q:\n%s", want, out)
		}
	}
}

// The gauge percentage is text on the painted cBase backdrop, so it needs
// a foreground held to the 4.5:1 floor (WCAG 1.4.3). It was emitted
// unstyled, inheriting the terminal's own fg — a color no palette test
// measured, and one that falls under the floor on a mid-grey default
// profile while the painted backdrop stays dark. pin the cText run.
func TestGaugePercentageIsStyledText(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(prev)
	got := gaugeBar(50, 10, kvHeat)
	if !strings.Contains(got, wrap(valueFgRun(cText), fmtPct(50))) {
		t.Errorf("gauge percentage is not in cText: %q", got)
	}
	if r := contrastRatioT(t, cText, cBase); r < 4.5 {
		t.Errorf("gauge percentage color cText on cBase = %.2f:1, want >= 4.5:1", r)
	}
}

// A critical memory reading on the drawn strip was carried by the gauge
// bar's hue alone — the one channel a monochrome or colorblind reader
// loses (WCAG 1.4.1). KV rows spell the band word when they fit; the SYS
// memory gauge now does the same. The plain report already spelled it.
func TestSystemStripMemorySeveritySpelledOnDrawnStrip(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready = 170, 40, true
	m.snap = core.Snapshot{Sys: &core.SysSample{MemTotal: 100, MemUsed: 95}}
	out := strip(m.renderSystem())
	if !strings.Contains(out, "critical") {
		t.Errorf("SYS strip at 95%% memory names no severity word (colour alone, WCAG 1.4.1):\n%s", out)
	}
	m.snap.Sys.MemUsed = 75
	if out := strip(m.renderSystem()); !strings.Contains(out, "high") {
		t.Errorf("SYS strip at 75%% memory names no severity word:\n%s", out)
	}
	// A cool reading spells nothing: the percentage already says it.
	m.snap.Sys.MemUsed = 10
	if out := strip(m.renderSystem()); strings.Contains(out, "critical") || strings.Contains(out, "high") {
		t.Errorf("SYS strip at 10%% memory spells a severity it does not have:\n%s", out)
	}
}

// The narrowest drawn engine row fell back to a bare arrow plus number
// with no unit and no label: tok/s, out, or either (WCAG 1.1.1).
// The fallback now spells the unit where the pane allows it, and squeezes
// to "/s" where it does not, before giving up the unit entirely.
func TestEngineStatsFallbackSpellsItsUnit(t *testing.T) {
	p := core.ProviderSnapshot{OK: true, OutTokPS: 48.3, InTokPS: 153.7, Running: 1, Waiting: 3}
	if got := engineStats(p, 11); got != "\u25b2"+localeDecimal("48.3")+" tok/s" {
		t.Errorf("stats at w=11 = %q, want the out rate spelled with its unit", got)
	}
	if got := engineStats(p, 10); got != "\u25b2"+localeDecimal("48.3")+"/s" {
		t.Errorf("stats at w=10 = %q, want the squeezed unit kept", got)
	}
	if got := engineStats(p, 6); got != "\u25b2"+localeDecimal("48.3") {
		t.Errorf("stats at w=6 = %q, want the bare number rather than a cut reading", got)
	}
	// The plain report carries no ballot-x glyph: a screen reader meets it
	// as "ballot x" ahead of the word it decorates (WCAG 1.1.1). The word
	// down, spelled out as unreachable, carries the state alone.
	m := New(Config{Version: "t", Plain: true}, nil)
	m.w, m.h, m.ready, m.clock = 110, 36, true, time.Now()
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "box", OK: false, Err: "no route"}}}
	if out := m.View(); strings.Contains(out, "\u2717") {
		t.Errorf("plain view carries the drawn ballot glyph (WCAG 1.1.1):\n%s", out)
	} else if !strings.Contains(out, "down (unreachable): box") {
		t.Errorf("plain view does not spell the unreachable engine:\n%s", out)
	}
	// The SYS memory gauge carries its band marks the way swap constraints
	// and temperature readings beside it do, so the mark survives where the
	// severity word is dropped for width (WCAG 1.4.1).
	d := New(Config{Version: "t"}, nil)
	d.w, d.h, d.ready = 170, 40, true
	d.snap = core.Snapshot{Sys: &core.SysSample{MemTotal: 100, MemUsed: 95}}
	if out := strip(d.renderSystem()); !strings.Contains(out, "!!") {
		t.Errorf("SYS strip at 95%% memory carries no critical mark (WCAG 1.4.1):\n%s", out)
	}
}
