package core

import (
	"slices"
	"sync"
	"testing"
	"time"
)

// LocaleEnvVars is the published precedence list --help, the README table
// and the near-miss env check all read: reordering or dropping a name here
// silently changes which variable wins. It is a func returning a fresh
// slice, so a caller mutating its result cannot reorder the precedence the
// package parses with.
func TestLocaleEnvVarsAreThePOSIXPrecedenceList(t *testing.T) {
	want := []string{"LC_NUMERIC", "LC_COLLATE", "LC_TIME", "LC_ALL", "LANG"}
	got := LocaleEnvVars()
	if !slices.Equal(got, want) {
		t.Fatalf("LocaleEnvVars() = %q, want %q", got, want)
	}
	got[0] = "MUTATED"
	if again := LocaleEnvVars(); !slices.Equal(again, want) {
		t.Fatalf("LocaleEnvVars() after mutating a returned slice = %q, want %q; the slice must be a copy", again, want)
	}
}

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

// Summarize is reached from more than one goroutine in a live run (the
// dashboard render and a plain-text or JSON frame can summarize the same
// feed concurrently), and the collator it tie-breaks rates with keeps
// per-comparison iterator state. Concurrent compares must not race, and
// must not scramble the order: run this under -race.
func TestCompareNamesConcurrent(t *testing.T) {
	t.Parallel()
	names := []string{"zebra", "Éclair", "eclair", "Äpfel", "apple", "ßeta", "zoo", "Ångström", "claude", "alpha"}
	want := slices.Clone(names)
	slices.SortFunc(want, compareNames)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 500 {
				got := slices.Clone(names)
				slices.SortFunc(got, compareNames)
				if !slices.Equal(got, want) {
					t.Errorf("concurrent compareNames order = %q, want %q", got, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}
