package ui

import (
	"strings"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

// On a pane narrower than the box's longest row, a description cut
// mid-word ("close help, th…") stops answering the key it names. Rows
// grade to shorter whole forms the way minimalHint does.
func TestCompactHelpRowsGradeToWholeWords(t *testing.T) {
	for _, w := range []int{30, 34, 40, 50} {
		m := New(Config{Version: "t", Prober: func() {}}, nil)
		m.help, m.w, m.h, m.ready = true, w, 12, true
		m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}}}
		out := strip(m.View())
		assertFitsPane(t, "compact help", out, w, m.h)
		for _, frag := range []string{"th…", "los…", "resu…", "lis…", "eng…", "the…", "clo…", "qu…"} {
			if strings.Contains(out, frag) {
				t.Errorf("w=%d help clips a row mid-word (%q):\n%s", w, frag, out)
			}
		}
	}
	// At 40 the esc row still carries both jobs it names (close and quit).
	m := New(Config{Version: "t", Prober: func() {}}, nil)
	m.help, m.w, m.h, m.ready = true, 40, 12, true
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}}}
	var esc string
	for _, r := range m.helpRows() {
		if r[0] == "esc" {
			esc = r[1]
		}
	}
	if !strings.Contains(esc, "close") || !strings.Contains(esc, "quit") {
		t.Errorf("esc row at w=40 = %q, want close and quit", esc)
	}
}

// A notice with no short form (an unbound key) graded to a word boundary
// on the compact strip rather than half of "for".
func TestCompactStripUnknownKeyNoticeCutsAtWord(t *testing.T) {
	m := New(Config{Version: "t", Prober: func() {}}, nil)
	m.w, m.h, m.ready = 30, 10, true
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "x", OK: true}}}
	next, _ := m.Update(keyMsg("x"))
	m = next.(Model)
	out := strip(m.renderMinimal())
	if !strings.Contains(out, "press ? for") {
		t.Errorf("compact notice dropped the action:\n%s", out)
	}
	if strings.Contains(out, "fo…") {
		t.Errorf("compact notice ends mid-word:\n%s", out)
	}
	assertFitsPane(t, "compact strip", out, 30, m.h)
}

// The warm-up frame is the first screen a reader sees and carries no
// footer, so it has to name the way out itself.
func TestWarmupFrameNamesQuitAndHelp(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.w, m.h = 90, 35
	if out := strip(m.View()); !strings.Contains(out, "q quit") || !strings.Contains(out, "? help") {
		t.Errorf("warmup frame hides the exit:\n%s", out)
	}
	m.cfg.Plain = true
	if out := m.View(); !strings.Contains(out, "q quit") {
		t.Errorf("plain warmup frame hides the exit:\n%s", out)
	}
}

// Every notice the compact strip can raise grades to a whole short form:
// the enlarging ones did, the rest fell through to a word cut that kept the
// subject and cut the action, so the press that needed an answer got
// half a sentence.
func TestCompactStripNoticesKeepTheirAction(t *testing.T) {
	notices := map[string][]string{
		"p: probing is not available in this run":                      {"not available"},
		"p: already probing, wait for the result":                      {"already probing"},
		"t: the text report has no chart":                              {"no chart"},
		"t: no throughput to plot yet":                                 {"to plot"},
		"a: the text report shows engines and agents together":         {"shown together"},
		"a: already on agents; no engines to swap back to":             {"already on agents"},
		"a: no engines or agents shown yet; see the setup steps above": {"nothing shown"},
	}
	for notice, wants := range notices {
		for _, w := range []int{30, 34, 40} {
			m := New(Config{Version: "t", Prober: func() {}}, nil)
			m.w, m.h, m.ready = w, 10, true
			m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "x", OK: true}}}
			m.setNotice(notice)
			out := strip(m.renderMinimal())
			for _, want := range wants {
				if !strings.Contains(out, want) {
					t.Errorf("w=%d notice %q lost its action %q", w, notice, want)
				}
			}
		}
	}
}

