package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// cmdLeaves flattens a tea.Cmd without blocking on a watcher leaf:
// the outer call is raced, so a lone blocking re-arm (waitFeedErr on
// a nil channel) reports itself as its own leaf instead of hanging.
func cmdLeaves(cmd tea.Cmd) []tea.Cmd {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			return []tea.Cmd(batch)
		}
		return []tea.Cmd{func() tea.Msg { return msg }}
	case <-time.After(200 * time.Millisecond):
		return []tea.Cmd{cmd}
	}
}

func TestCmdLeavesHelper(t *testing.T) {
	if got := cmdLeaves(nil); got != nil {
		t.Errorf("cmdLeaves(nil) = %v, want nil", got)
	}
}
