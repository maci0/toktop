package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/maci0/toktop/internal/core"
)

// A held toggle key repeats. Without a guard space toggles pause on and
// straight back off within the repeat interval, so the key reads as
// dropped (WCAG 2.1.1). The stamp expires on the tick clock: a deliberate
// second press after the window still toggles.
func TestHeldToggleKeyDoesNotToggleTwice(t *testing.T) {
	at := time.Now()
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready, m.clock, m.tickAt = 110, 36, true, at, at
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}}}

	pressKey(&m, " ")
	if !m.paused {
		t.Fatal("space did not pause")
	}
	// Auto-repeat of the held key: identical press, inside the window.
	nm, _ := m.Update(keyMsg(" "))
	m = nm.(Model)
	if !m.paused {
		t.Error("held space repeat un-paused the frame")
	}
	// A deliberate press after the window still toggles.
	m.tickAt = m.tickAt.Add(toggleRepeatWindow + time.Second)
	nm, _ = m.Update(keyMsg(" "))
	m = nm.(Model)
	if m.paused {
		t.Error("space after the repeat window did not resume")
	}

	// t and a answer the same way: held repeats must not flip twice.
	m.tickAt = m.tickAt.Add(toggleRepeatWindow + time.Second)
	pressKey(&m, "t")
	flipped := m.chartCompressed
	nm, _ = m.Update(keyMsg("t"))
	m = nm.(Model)
	if m.chartCompressed != flipped {
		t.Error("held t repeat flipped the timescale back")
	}
	m.tickAt = m.tickAt.Add(toggleRepeatWindow + time.Second)
	pressKey(&m, "a")
	if !m.focusAgents {
		t.Fatal("a did not focus agents")
	}
	nm, _ = m.Update(keyMsg("a"))
	m = nm.(Model)
	if !m.focusAgents {
		t.Error("held a repeat swapped focus back")
	}
}

// Alt chords must not dispatch as their plain spelling: alt+q quit at
// once, alt+space paused, alt+? opened help. Any Alt press on the
// dashboard answers with the unbound notice and changes nothing pressed.
func TestAltChordsDoNotDispatchAsPlainKeys(t *testing.T) {
	at := time.Now()
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready, m.clock, m.tickAt = 110, 36, true, at, at
	alt := func(r rune) tea.KeyMsg {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: true}
	}
	for _, k := range []tea.KeyMsg{alt('q'), alt('Q')} {
		nm, cmd := m.Update(k)
		m = nm.(Model)
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Errorf("%s quit", k.String())
			}
		}
		if !strings.Contains(m.notice, "not bound here") {
			t.Errorf("%s set notice %q, want the unbound answer", k.String(), m.notice)
		}
	}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeySpace, Alt: true})
	m = nm.(Model)
	if m.paused {
		t.Error("alt+space paused the frame")
	}
	nm, _ = m.Update(alt('?'))
	m = nm.(Model)
	if m.help {
		t.Error("alt+? opened help")
	}
	// Plain q right after still quits: the guard is spelling, not the key.
	nm, cmd := m.Update(keyMsg("q"))
	_ = nm
	assertQuits(t, "plain q after alt chords", cmd)
}

// A notice raised before the pause must still be readable after it: the
// frame is frozen on purpose, so expiring it on the tick clock dropped
// the explanation mid-read (WCAG 2.2.1).
func TestNoticeRaisedBeforePauseSurvivesIt(t *testing.T) {
	at := time.Now()
	m := New(Config{Version: "t", Prober: func() {}}, nil)
	m.w, m.h, m.ready, m.clock, m.tickAt = 110, 36, true, at, at
	nm, _ := m.Update(keyMsg("p"))
	m = nm.(Model)
	if m.notice == "" {
		t.Fatal("inert p set no notice")
	}
	m.paused = true // as the space toggle leaves it; clock stops with it
	nm, _ = m.Update(tickMsg(at.Add(noticeTTL + time.Second)))
	m = nm.(Model)
	if m.notice == "" {
		t.Error("notice expired while the frame was paused")
	}
	if !strings.Contains(strip(m.renderFooter()), strip(m.notice)) {
		t.Errorf("paused footer hides the held notice:\n%s", strip(m.renderFooter()))
	}
}

// A held ? repeats inside the window the opening press stamped. The repeat
// must not close the box that same held press opened (WCAG 2.1.1).
func TestHeldHelpKeyRepeatDoesNotCloseImmediately(t *testing.T) {
	at := time.Now()
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready, m.clock, m.tickAt = 110, 36, true, at, at
	pressKey(&m, "?")
	if !m.help {
		t.Fatal("? did not open help")
	}
	nm, _ := m.Update(keyMsg("?"))
	m = nm.(Model)
	if !m.help {
		t.Error("held ? repeat inside the toggle window closed the help it opened")
	}
	pressKey(&m, "?")
	if m.help {
		t.Error("? after the repeat window did not close help")
	}
	nm, _ = m.Update(keyMsg("?"))
	m = nm.(Model)
	if m.help {
		t.Error("held ? repeat of the closing press reopened help")
	}
}

// An Alt chord inside the help box answers on the box's own mute line:
// the footer notice slot is covered by the box, so setting it there
// would read as a dropped keystroke in the reference.
func TestAltChordInHelpAnswersOnMuteLine(t *testing.T) {
	at := time.Now()
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready, m.clock, m.tickAt = 110, 36, true, at, at
	pressKey(&m, "?")
	if !m.help {
		t.Fatal("? did not open help")
	}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}, Alt: true})
	m = nm.(Model)
	if !m.help {
		t.Error("alt+q inside help closed it")
	}
	if !strings.Contains(m.helpNote, "alt+q") {
		t.Errorf("help mute line %q does not name the chord", m.helpNote)
	}
	if !strings.Contains(strip(m.View()), "alt+q") {
		t.Errorf("help view does not draw the chord answer:\n%s", strip(m.View()))
	}
}
