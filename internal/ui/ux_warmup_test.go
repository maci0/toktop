// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import (
	"strings"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

// The warm-up frame advertises "? help", so the press must open the help
// list even before the first WindowSizeMsg made the model ready: state a
// frame never draws reads as a dropped keystroke on the first screen.
func TestWarmupHelpPressOpensHelp(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.w, m.h = 90, 35
	next, _ := m.Update(keyMsg("?"))
	nm := next.(Model)
	if !nm.help {
		t.Fatal("warm-up ? did not set help")
	}
	out := strip(nm.View())
	for _, want := range []string{"KEYS", "action keys are muted here"} {
		if !strings.Contains(out, want) {
			t.Errorf("warm-up help view missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "warming up") {
		t.Errorf("help view still draws the warm-up line:\n%s", out)
	}
	// Plain mode: the warm-up line is bare text, help is bare text too.
	mp := New(Config{Version: "t", Plain: true}, nil)
	mp.w, mp.h = 90, 35
	next, _ = mp.Update(keyMsg("?"))
	nm = next.(Model)
	if out := nm.View(); !strings.Contains(out, "KEYS") {
		t.Errorf("plain warm-up help view has no KEYS:\n%s", out)
	}
}

// Before the first snapshot there is no sweep to attribute "no engines" to:
// p and t answer that they are too early, on the warm-up screen itself
// (the frame has no footer to carry the notice).
func TestWarmupProbeAndTimescaleNameTheWait(t *testing.T) {
	for key, want := range map[string]string{
		"p": "still warming up",
		"t": "still warming up",
	} {
		m := New(Config{Version: "t", Prober: func() {}}, nil)
		m.w, m.h = 90, 35
		next, _ := m.Update(keyMsg(key))
		nm := next.(Model)
		if !strings.Contains(nm.notice, want) {
			t.Errorf("%s on warm-up: notice = %q, want %q", key, nm.notice, want)
		}
		if out := strip(nm.View()); !strings.Contains(out, want) {
			t.Errorf("%s on warm-up: notice not on screen:\n%s", key, out)
		}
	}
	// Once a snapshot has landed (ready), the old causes apply again.
	m := New(Config{Version: "t", Prober: func() {}}, nil)
	m.w, m.h, m.ready = 50, 24, true
	next, _ := m.Update(keyMsg("p"))
	if nm := next.(Model); !strings.Contains(nm.notice, "no engines to probe") {
		t.Errorf("ready empty p: notice = %q, want no-engines cause", nm.notice)
	}
}

// Agents-only plain reports lead with the work, not the missing engines:
// the empty-setup complaint belongs to runs with neither engines nor
// agents (PlainTextFrame's other branch), matching drawn agents-only and
// the compact "watching local agents…" line.
func TestPlainAgentsOnlyDoesNotLeadWithEngineComplaint(t *testing.T) {
	snap := core.Snapshot{Agents: []core.AgentEvent{{Agent: "codex", OutputTokens: 10}}}
	out := PlainTextFrame(Config{Version: "t"}, snap)
	if strings.Contains(out, "no inference engines detected; --add") {
		t.Errorf("agents-only plain leads with the setup complaint:\n%s", out)
	}
	// The empty run keeps the complaint and its remedy.
	empty := PlainTextFrame(Config{Version: "t"}, core.Snapshot{})
	if !strings.Contains(empty, "no inference engines detected") || !strings.Contains(empty, "attach an engine with --add") {
		t.Errorf("empty plain lost its complaint:\n%s", empty)
	}
}
