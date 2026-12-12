package core

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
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
	slices.SortFunc(names, CompareNames)
	want := []string{"alpha", "claude", "eclair", "Éclair", "zebra"}
	if !slices.Equal(names, want) {
		t.Fatalf("CompareNames order = %q, want %q", names, want)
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
	slices.SortFunc(want, CompareNames)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 500 {
				got := slices.Clone(names)
				slices.SortFunc(got, CompareNames)
				if !slices.Equal(got, want) {
					t.Errorf("concurrent CompareNames order = %q, want %q", got, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// FormatInt follows the numeric locale's digits without grouping, the
// spelling the dashboard's own counts use: a bound or an offending value
// in a help line or a validation error must read in the same script as
// the frame beside it, and must not gain a group mark an operator would
// type back as a different number. Under the root and English locales it
// is the plain strconv spelling every pinned expectation uses.
func TestFormatIntFollowsNumericLocale(t *testing.T) {
	want := message.NewPrinter(NumericTag()).Sprintf("%v", number.Decimal(86400,
		number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0)))
	if got := FormatInt(86400); got != want {
		t.Errorf("FormatInt(86400) = %q, want the numeric locale's ungrouped %q", got, want)
	}
	if got := FormatInt(-5); !strings.Contains(got, message.NewPrinter(NumericTag()).Sprintf("%v", number.Decimal(5,
		number.NoSeparator()))) {
		t.Errorf("FormatInt(-5) = %q, want the locale's 5 with its sign", got)
	}
}

// The invariant fast path is a property of the tag's rendered patterns,
// not of its base language: en-150 renders a comma decimal and
// en-u-nu-arab renders Arabic-Indic digits, both with base "en", so
// neither may take the strconv path. Pinned on constructed tags so the
// check runs in any test locale.
func TestInvariantFastTagIsPrinterOutputNotBaseLanguage(t *testing.T) {
	cases := []struct {
		tag  string
		want bool
	}{
		{"en", true},
		{"en-US", true},
		{"en-GB", true},
		{"en-u-nu-latn", true},
		{"en-150", false},
		{"en-u-nu-arab", false},
		{"en-u-nu-deva", false},
		{"de", false},
		{"ar", false},
		{"tr", false},
	}
	for _, tc := range cases {
		tag, err := language.Parse(tc.tag)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.tag, err)
		}
		if got := invariantFastTag(tag); got != tc.want {
			t.Errorf("invariantFastTag(%s) = %v, want %v", tag, got, tc.want)
		}
	}
	if !invariantFastTag(language.Und) {
		t.Errorf("invariantFastTag(root) = false, want true")
	}
	wantU := message.NewPrinter(NumericTag()).Sprintf("%v", number.Decimal(uint64(86400),
		number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0)))
	if got := FormatUint(86400); got != wantU {
		t.Errorf("FormatUint(86400) = %q, want the numeric locale's %q", got, wantU)
	}
}
