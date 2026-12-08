package agentusage

import (
	"errors"
	"testing"
	"time"
)

// Tool/Dir/Err on a nil watcher: callers use the result of Watch without a
// nil check (documented contract), so nil must answer "" / ErrUnsupported
// rather than panic, and a live watcher answers its own tool/dir and nil Err.
func TestNilWatcherAccessorsAreSafe(t *testing.T) {
	var w *Watcher
	if w.Tool() != "" || w.Dir() != "" {
		t.Fatalf("nil Watcher Tool/Dir = %q/%q, want empty", w.Tool(), w.Dir())
	}
	if !errors.Is(w.Err(), ErrUnsupportedTool) {
		t.Fatalf("nil Watcher Err() = %v, want ErrUnsupportedTool", w.Err())
	}
	// SetNow on nil must be a no-op, not a panic (same contract).
	w.SetNow(nil)
	w.SetNow(func() time.Time { return time.Unix(1, 0) })
}
