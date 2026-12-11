package ui

import (
	"math"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// TestWindowStartRefusesUnrepresentableWindow pins the guard on the
// (w-1) by cadence product every cadence grid forms: past
// MaxInt64/cadence columns the product wraps negative and the grid
// origin lands after its end, bucketing samples onto future columns.
// The refusal is the empty answer each grid function already gives a
// zero end or a non-positive cadence.
func TestWindowStartRefusesUnrepresentableWindow(t *testing.T) {
	end := time.Unix(1_700_000_000, 0)
	day := 24 * time.Hour
	// One column past the largest window a day cadence admits.
	wide := int(math.MaxInt64/int64(day)) + 2
	if _, ok := windowStart(end, wide, day); ok {
		t.Fatalf("windowStart(w=%d, cadence=%v) held, want refusal (the product wraps)", wide, day)
	}
	// The widest representable window still holds and lands where it should.
	fit := int(math.MaxInt64/int64(day)) + 1
	start, ok := windowStart(end, fit, day)
	if !ok {
		t.Fatalf("windowStart(w=%d, cadence=%v) refused, want the widest fitting window", fit, day)
	}
	if want := end.Add(-time.Duration(fit-1) * day); !start.Equal(want) {
		t.Fatalf("windowStart = %v, want %v", start, want)
	}
	// A single column needs no product at all, at any cadence.
	if start, ok := windowStart(end, 1, day); !ok || !start.Equal(end) {
		t.Fatalf("windowStart(w=1) = (%v, %v), want (end, true)", start, ok)
	}
	if _, ok := windowStart(end, 0, day); !ok {
		t.Fatal("windowStart(w=0) refused, want (end, true): callers guard w before asking")
	}
	if _, ok := windowStart(end, 10, 0); ok {
		t.Fatal("windowStart(cadence=0) held, want refusal")
	}
	// The grid builders answer their empty grid, never an allocated one
	// bucketed on a wrapped origin.
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	feed := []core.AgentEvent{{At: at, Agent: "a", OutputTokens: 100}}
	if got := agentDenseHist(feed, true, at, wide, day); got != nil {
		t.Fatalf("agentDenseHist(wide window) = %v, want nil", got)
	}
	if out, in := agentDenseHistBoth(feed, at, wide, day); out != nil || in != nil {
		t.Fatalf("agentDenseHistBoth(wide window) = (%v, %v), want (nil, nil)", out, in)
	}
}
