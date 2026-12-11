package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// The drawn feed row carried its kind as a glyph plus a color only:
// screen readers drop or punctuate ▸ ⚙ ✎, and color alone was the
// remaining channel, where the plain report already spelled the word.
// Every kind now names itself in text on the row.
func TestFeedLineNamesKindInWords(t *testing.T) {
	for _, kind := range []string{core.AgentKindTurn, core.AgentKindTool, core.AgentKindError, core.AgentKindNote} {
		ev := core.AgentEvent{At: time.Now(), Agent: "claude", Kind: kind, Model: "m"}
		out := strip(feedLine(ev, false))
		if !strings.Contains(out, kind) {
			t.Errorf("feedLine kind %q = %q, want the kind word in the row", kind, out)
		}
	}
	// An unknown kind keeps its own sanitized word with the dim middot,
	// so a new kind is announced rather than dropped.
	ev := core.AgentEvent{At: time.Now(), Agent: "claude", Kind: "weird-kind", Model: "m"}
	out := strip(feedLine(ev, false))
	if !strings.Contains(out, "weird-kind") {
		t.Errorf("feedLine unknown kind = %q, want its word kept", out)
	}
	// An empty kind still renders a middot row, never a bare name.
	ev.Kind = ""
	out = strip(feedLine(ev, false))
	if !strings.Contains(out, "·") {
		t.Errorf("feedLine empty kind = %q, want the middot fallback", out)
	}
}
