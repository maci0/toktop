package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/maci0/toktop/internal/core"
)

func downFleet(t *testing.T, plain bool) Model {
	t.Helper()
	now := time.Now()
	snap := core.Snapshot{
		At:        now,
		Providers: []core.ProviderSnapshot{{Label: "vllm", OK: true, OutTokPS: 10}},
		Agents:    []core.AgentEvent{{Agent: "claude", Kind: "turn", At: now, OutputTokens: 100}},
	}
	m := New(Config{Version: "t", Plain: plain, PollEvery: time.Second, IngestAddr: "127.0.0.1:8420"}, make(chan core.Snapshot))
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 36})
	m = nm.(Model)
	nm, _ = m.Update(feedDownMsg("ingest stopped: boom"))
	m = nm.(Model)
	nm, _ = m.Update(snapMsg(snap))
	return nm.(Model)
}

func TestFleetFeedDownCarriesRemedy(t *testing.T) {
	for _, plain := range []bool{false, true} {
		out := strip(downFleet(t, plain).View())
		for _, want := range []string{"ingest stopped: boom", "fix the cause named above, then q and restart toktop"} {
			if !strings.Contains(out, want) {
				t.Errorf("plain=%v dead feed missing %q:\n%s", plain, want, out)
			}
		}
	}
	assertFitsPane(t, "fleet dead feed", downFleet(t, false).View(), 110, 36)
}

func TestProbeTimeoutNotice(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	t0 := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	nm, _ := m.Update(tickMsg(t0))
	m = nm.(Model)
	m.w, m.h, m.ready = 110, 36, true
	m.probeReq = t0
	nm, _ = m.Update(tickMsg(t0.Add(16 * time.Second)))
	m = nm.(Model)
	if !strings.Contains(strip(m.View()), "probe timed out") {
		t.Errorf("timed-out probe left no outcome:\n%s", strip(m.View()))
	}
}
