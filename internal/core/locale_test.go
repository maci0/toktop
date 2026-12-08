package core

import (
	"slices"
	"testing"
	"time"
)

// The tie-break between equal-rate agents is the one comparison a reader
// sees, and byte order put every non-ASCII name behind "zebra": "Éclair"
// after "zebra", "Ωmega" after that. Locale collation folds case and
// accent to secondary weights, so the order is the reader's.
func TestCompareNamesCollatesByLocale(t *testing.T) {
	names := []string{"zebra", "Éclair", "eclair", "claude", "alpha"}
	slices.SortFunc(names, compareNames)
	want := []string{"alpha", "claude", "eclair", "Éclair", "zebra"}
	if !slices.Equal(names, want) {
		t.Fatalf("compareNames order = %q, want %q", names, want)
	}
}

func TestSortRatesTieBreakUsesCollation(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var evs []AgentEvent
	for _, n := range []string{"zebra", "Éclair", "alpha"} {
		evs = append(evs, AgentEvent{At: now, Agent: n, OutputTokens: 10})
	}
	sum := Summarize(evs, now)
	var got []string
	for _, r := range sum.Rates {
		got = append(got, r.Agent)
	}
	want := []string{"alpha", "Éclair", "zebra"}
	if !slices.Equal(got, want) {
		t.Fatalf("rate tie order = %q, want %q", got, want)
	}
}
