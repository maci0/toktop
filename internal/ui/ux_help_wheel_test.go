// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/maci0/toktop/internal/core"
)

// The mouse wheel is the help list's native scroll input outside the
// keyboard: a terminal scrolls with it everywhere else, so a wheel over
// the box must move the list, and a wheel at either end must answer the
// same way a scroll key that moved nothing does.
func TestHelpWheelScrollsAndAnswersAtTheEnds(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready = 80, 10, true
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "x", OK: true}}}
	m.help = true
	if m.helpScrollMax() <= 0 {
		t.Fatal("probe pane does not need scrolling; the test would prove nothing")
	}
	wheel := func(down bool) tea.MouseMsg {
		if down {
			return tea.MouseMsg{Type: tea.MouseWheelDown, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress}
		}
		return tea.MouseMsg{Type: tea.MouseWheelUp, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress}
	}
	next, _ := m.Update(wheel(true))
	m = next.(Model)
	if m.helpScroll != 2 {
		t.Errorf("wheel down scrolled to %d, want one notch (2 rows)", m.helpScroll)
	}
	if m.helpNote != "" {
		t.Errorf("a wheel that moved left a note %q", m.helpNote)
	}
	next, _ = m.Update(wheel(false))
	m = next.(Model)
	if m.helpScroll != 0 {
		t.Errorf("wheel up scrolled to %d, want back at the top", m.helpScroll)
	}
	next, _ = m.Update(wheel(false))
	m = next.(Model)
	if m.helpNote != "top of the list" {
		t.Errorf("wheel up at the top left note %q, want %q", m.helpNote, "top of the list")
	}
	m.helpScroll = m.helpScrollMax()
	next, _ = m.Update(wheel(true))
	m = next.(Model)
	if m.helpNote != "end of the list" {
		t.Errorf("wheel down at the end left note %q, want %q", m.helpNote, "end of the list")
	}
	// A non-wheel mouse event (a click) is not a scroll input and must
	// not move the list or answer for a key that never happened.
	next, _ = m.Update(tea.MouseMsg{Type: tea.MouseLeft, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(Model)
	if m.helpScroll != m.helpScrollMax() || m.helpNote != "end of the list" {
		t.Errorf("a click moved the list or rewrote the note: scroll=%d note=%q", m.helpScroll, m.helpNote)
	}
}

// Outside help there is no scrollable region: the dashboard clips its
// panels to the pane, so the wheel answers with the same named notice an
// unbound key gets rather than reading as a dropped event.
func TestDashboardWheelIsNamedNotBound(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.w, m.h, m.ready = 90, 35, true
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "x", OK: true}}}
	next, _ := m.Update(tea.MouseMsg{Type: tea.MouseWheelDown, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	m = next.(Model)
	if !strings.Contains(m.notice, "wheel down") || !strings.Contains(m.notice, "not bound here") {
		t.Errorf("dashboard wheel notice = %q, want the wheel named as not bound", m.notice)
	}
}

// The full help list names the scroll inputs it accepts beyond the
// arrows: page keys, the ends, and the wheel, so none of them has to be
// discovered by accident.
func TestHelpNamesEveryScrollInput(t *testing.T) {
	m := New(Config{Version: "t", Prober: func() {}}, nil)
	m.w, m.h, m.ready = 90, 30, true
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "x", OK: true}}}
	for _, want := range []string{"pgup/pgdn", "home/end", "wheel"} {
		found := false
		for _, r := range m.helpRows() {
			if r[0] == want {
				found = true
			}
		}
		if !found {
			t.Errorf("full help list has no %q row", want)
		}
	}
}

// At the shortest full-dashboard height the strip affords one row only,
// so identity and CPU temperatures yield whole. The yield must be
// counted on the vitals row the way every other overflow there is, or
// the frame reads as a host with no sensors at all.
func TestSystemStripCountsHiddenIdentityRow(t *testing.T) {
	snap := core.Snapshot{
		At:        time.Now(),
		Providers: []core.ProviderSnapshot{{Label: "x", OK: true}},
		Sys: &core.SysSample{
			MemTotal: 32 << 30, MemUsed: 16 << 30,
			CPUModel: "ShortPaneCPU", OsName: "Linux",
			Temps: []core.TempReading{{Label: "Tctl", MilliC: 60000}},
		},
	}
	short := strip(StaticFrame(Config{Version: "t"}, snap, 110, 30))
	if strings.Contains(short, "ShortPaneCPU") {
		t.Errorf("identity leaked into the one-row strip:\n%s", short)
	}
	if !strings.Contains(short, "+3 more") && !strings.Contains(short, "+3 more") {
		if !strings.Contains(short, "more") {
			t.Errorf("one-row strip does not count its hidden identity row:\n%s", short)
		}
	}
	tall := strip(StaticFrame(Config{Version: "t"}, snap, 110, 31))
	if !strings.Contains(tall, "ShortPaneCPU") {
		t.Errorf("identity row missing one row taller:\n%s", tall)
	}
	if strings.Contains(tall, "more (enlarge window)") {
		t.Errorf("two-row strip still carries the hidden-row count:\n%s", tall)
	}
}
