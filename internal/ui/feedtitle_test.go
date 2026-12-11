package ui

import (
	"fmt"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A dead feed is the second stopped state a title must name: the badge
// spells it on screen, but a screen reader refocusing the window hears
// only the title, so a dead ingest kept the plain app name. The segment
// rides before numbers stopped, like paused, and the first death
// republishes the title without a keypress, the latch for a closed
// channel does the same, while a later death keeps the first reason and
// stays silent.
func TestWindowTitleNamesDeadFeed(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.feedDown = "ingest stopped: boom"
	if got := m.windowTitle(); got != "toktop (feed down)" {
		t.Errorf("feed-down title = %q, want the feed-down segment", got)
	}
	m.paused = true
	m.snapClosed = true
	if got := m.windowTitle(); got != "toktop (paused) (feed down) (numbers stopped)" {
		t.Errorf("paused+feed-down+stopped title = %q, want feed down before numbers stopped", got)
	}

	// The first feedDownMsg latches the reason and republishes the title
	// in the same Update, batched with the feed watcher re-arm.
	m = New(Config{Version: "t"}, nil)
	nm, cmd := m.Update(feedDownMsg("ingest stopped: boom"))
	m = nm.(Model)
	if m.feedDown != "ingest stopped: boom" {
		t.Fatalf("feedDownMsg not recorded: %q", m.feedDown)
	}
	if cmd == nil {
		t.Fatal("first feed death returned no command, want the title republish")
	}
	// batchCmds executes the command to flatten it, which would block
	// on the watcher leaf (a nil channel here), so flatten the batch by
	// type instead and run leaves in goroutines.
	leaves := cmdLeaves(cmd)
	found := false
	done := make(chan tea.Msg, len(leaves))
	for _, leaf := range leaves {
		go func(c func() tea.Msg) { done <- c() }(leaf)
	}
	for i := 0; i < len(leaves); i++ {
		select {
		case msg := <-done:
			if msg != nil && fmt.Sprintf("%v", msg) == "toktop (feed down)" {
				found = true
			}
		case <-time.After(300 * time.Millisecond):
			i = len(leaves)
		}
	}
	if !found {
		t.Errorf("first feed death did not publish %q", "toktop (feed down)")
	}

	// A later death keeps the first reason and publishes no new title.
	nm, cmd = m.Update(feedDownMsg("collector stopped: boom"))
	m = nm.(Model)
	if m.feedDown != "ingest stopped: boom" {
		t.Fatalf("later feed death overwrote the first reason: %q", m.feedDown)
	}
	if cmd == nil {
		t.Fatal("later feed death returned no command, want the watcher re-arm")
	}
	for _, leaf := range cmdLeaves(cmd) {
		done := make(chan tea.Msg, 1)
		go func(c func() tea.Msg) { done <- c() }(leaf)
		select {
		case msg := <-done:
			if msg != nil {
				t.Errorf("later feed death published a message: %v", msg)
			}
		case <-time.After(100 * time.Millisecond):
		}
	}

	// A closed feed channel with no reason yet latches its own reason and
	// republishes too; with a reason recorded it stays silent and keeps it.
	m = New(Config{Version: "t"}, nil)
	nm, cmd = m.Update(feedClosedMsg{})
	m = nm.(Model)
	if m.feedDown != "agent feed closed" {
		t.Fatalf("feedClosedMsg not recorded: %q", m.feedDown)
	}
	if cmd == nil || fmt.Sprintf("%v", cmd()) != "toktop (feed down)" {
		t.Errorf("feed close did not publish the feed-down title")
	}
	m.feedDown = "collector stopped: boom"
	nm, cmd = m.Update(feedClosedMsg{})
	m = nm.(Model)
	if m.feedDown != "collector stopped: boom" {
		t.Fatalf("feed close overwrote the collector reason: %q", m.feedDown)
	}
	if cmd != nil {
		t.Errorf("feed close with a reason recorded returned a command, want nil")
	}
}
