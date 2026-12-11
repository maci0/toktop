package core

import (
	"cmp"
	"slices"
	"testing"
	"time"
)

func TestHasAgentID(t *testing.T) {
	events := []AgentEvent{
		{ID: "a", Agent: "coder"},
		{ID: "b", Agent: "coder"},
		{Agent: "no-id"},
	}
	if !hasAgentID(events, "a") || !hasAgentID(events, "b") {
		t.Fatal("present ids must match")
	}
	if hasAgentID(events, "c") {
		t.Fatal("unknown id matched")
	}
	if hasAgentID(events, "") {
		t.Fatal("empty id must never match")
	}
	if hasAgentID(nil, "a") {
		t.Fatal("empty feed matched")
	}
	nfcEvent := []AgentEvent{{ID: "caf\u00e9", Agent: "coder"}}
	if !hasAgentID(nfcEvent, "cafe\u0301") {
		t.Fatal("NFD id must match NFC event id")
	}
	nfdEvent := []AgentEvent{{ID: "cafe\u0301", Agent: "coder"}}
	if !hasAgentID(nfdEvent, "caf\u00e9") {
		t.Fatal("NFC id must match NFD event id")
	}
}

func TestAgentCmp(t *testing.T) {
	t0 := time.Unix(1_000, 0)
	t1 := time.Unix(2_000, 0)
	cases := []struct {
		name string
		a, b AgentEvent
		want int
	}{
		{"time before", AgentEvent{At: t0}, AgentEvent{At: t1}, -1},
		{"time after", AgentEvent{At: t1}, AgentEvent{At: t0}, 1},
		{"agent name", AgentEvent{At: t0, Agent: "a"}, AgentEvent{At: t0, Agent: "b"}, -1},
		{"id", AgentEvent{At: t0, Agent: "a", ID: "1"}, AgentEvent{At: t0, Agent: "a", ID: "2"}, -1},
		{"note", AgentEvent{At: t0, Agent: "a", ID: "1", Note: "alpha"}, AgentEvent{At: t0, Agent: "a", ID: "1", Note: "beta"}, -1},
		{"equal", AgentEvent{At: t0, Agent: "a", ID: "1", Note: "alpha"}, AgentEvent{At: t0, Agent: "a", ID: "1", Note: "alpha"}, 0},
	}
	for _, tc := range cases {
		c := AgentCmp(tc.a, tc.b)
		switch {
		case tc.want < 0 && c >= 0:
			t.Errorf("%s: AgentCmp = %d, want < 0", tc.name, c)
		case tc.want > 0 && c <= 0:
			t.Errorf("%s: AgentCmp = %d, want > 0", tc.name, c)
		case tc.want == 0 && c != 0:
			t.Errorf("%s: AgentCmp = %d, want 0", tc.name, c)
		}
	}
}

func TestProbeCmp(t *testing.T) {
	t0 := time.Unix(1_000, 0)
	t1 := time.Unix(2_000, 0)
	cases := []struct {
		name string
		a, b ProbeSample
		want int
	}{
		{"time before", ProbeSample{At: t0}, ProbeSample{At: t1}, -1},
		{"time after", ProbeSample{At: t1}, ProbeSample{At: t0}, 1},
		{"addr", ProbeSample{At: t0, Addr: "127.0.0.1:8000"}, ProbeSample{At: t0, Addr: "127.0.0.1:9000"}, -1},
		{"model", ProbeSample{At: t0, Addr: "127.0.0.1:8000", Model: "a"}, ProbeSample{At: t0, Addr: "127.0.0.1:8000", Model: "b"}, -1},
		{"equal", ProbeSample{At: t0, Addr: "127.0.0.1:8000", Model: "a"}, ProbeSample{At: t0, Addr: "127.0.0.1:8000", Model: "a"}, 0},
		// One slot under NFC and NFD spellings of the same address and
		// model: a replayed wave must replace, not duplicate.
		{"nfc-nfd slot", ProbeSample{At: t0, Addr: "http://caf\u00e9:11434", Model: "mod\u00e8le"}, ProbeSample{At: t0, Addr: "http://cafe\u0301:11434", Model: "mode\u0300le"}, 0},
	}
	for _, tc := range cases {
		c := ProbeCmp(tc.a, tc.b)
		switch {
		case tc.want < 0 && c >= 0:
			t.Errorf("%s: ProbeCmp = %d, want < 0", tc.name, c)
		case tc.want > 0 && c <= 0:
			t.Errorf("%s: ProbeCmp = %d, want > 0", tc.name, c)
		case tc.want == 0 && c != 0:
			t.Errorf("%s: ProbeCmp = %d, want 0", tc.name, c)
		}
	}
}

// SameProbe is the dedup predicate AppendUniqueSorted trusts for the live
// probe ring: the slot (At, Addr, Model) alone names a probe, so a replay
// carrying a different reading (or error) is still the same slot and must
// replace, while any identity field differing is a different probe. The
// collector replay test exercises it through RecordProbe; this pins the
// predicate itself, including that TokPS/OK/Err/Tokens/RetryAfter never
// split a slot.
func TestSameProbeIsSlotIdentityOnly(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	base := ProbeSample{At: t0, Addr: "http://127.0.0.1:11434", Model: "llama3", OK: true, TokPS: 42, Tokens: 100}
	replay := ProbeSample{At: t0, Addr: "http://127.0.0.1:11434", Model: "llama3", OK: false, Err: "timeout", TokPS: 0, Tokens: 0, RetryAfter: time.Second}
	if !SameProbe(base, replay) {
		t.Errorf("SameProbe(base, replay with a different reading) = false, want true: the reading must not split the slot")
	}
	if !SameProbe(base, base) {
		t.Error("SameProbe(base, base) = false, want true")
	}
	for name, other := range map[string]ProbeSample{
		"different instant": {At: t0.Add(time.Second), Addr: base.Addr, Model: base.Model},
		"different addr":    {At: t0, Addr: "http://127.0.0.1:8000", Model: base.Model},
		"different model":   {At: t0, Addr: base.Addr, Model: "other"},
	} {
		if SameProbe(base, other) {
			t.Errorf("SameProbe(base, %s) = true, want false", name)
		}
	}
	// NFC and NFD spellings of the slot are one slot, matching ProbeCmp.
	nfc := ProbeSample{At: t0, Addr: "http://caf\u00e9:11434", Model: "mod\u00e8le"}
	nfd := ProbeSample{At: t0, Addr: "http://cafe\u0301:11434", Model: "mode\u0300le"}
	if !SameProbe(nfc, nfd) {
		t.Error("SameProbe(NFC slot, NFD slot) = false, want true")
	}
}

func TestAppendSorted(t *testing.T) {
	intCmp := cmp.Compare[int]
	var s []int
	for _, v := range []int{5, 2, 8, 1, 4} {
		s = AppendSorted(s, v, 8, intCmp)
	}
	want := []int{1, 2, 4, 5, 8}
	if !slices.Equal(s, want) {
		t.Fatalf("AppendSorted got %v, want %v", s, want)
	}
}

func TestAppendSortedTrimsToTheWindow(t *testing.T) {
	intCmp := cmp.Compare[int]
	var s []int
	for _, v := range []int{5, 2, 8, 1, 4} {
		s = AppendSorted(s, v, 3, intCmp)
	}
	if !slices.Equal(s, []int{4, 5, 8}) {
		t.Fatalf("AppendSorted got %v, want the newest three [4 5 8]", s)
	}
}

// Stability is the point of the binary search: the element lands after every
// one equal to it, so two equal timestamps order by arrival rather than
// swapping on each insert. Distinct operands cannot tell a stable insert from
// an unstable one, so this inserts duplicates.
func TestAppendSortedKeepsEqualElementsInArrivalOrder(t *testing.T) {
	intCmp := cmp.Compare[int]
	s := []int{}
	for _, v := range []int{5, 2, 5, 2, 5, 2, 1, 5, 1} {
		s = AppendSorted(s, v, 9, intCmp)
	}
	if !slices.Equal(s, []int{1, 1, 2, 2, 2, 5, 5, 5, 5}) {
		t.Fatalf("AppendSorted got %v, want []int{1 1 2 2 2 5 5 5 5}", s)
	}
}

// "Did the feed take it" is reported back to the sender and to the id
// ledger, so it has to be true: a refused event is one the window would
// have trimmed on the same call, and a retained one has to be readable
// afterwards. Arrival order is not time order, so the newest is not always
// the last arrival.
func TestAppendRetainedReportsWhatTheFeedHolds(t *testing.T) {
	intCmp := cmp.Compare[int]
	var s []int
	for _, v := range []int{1, 2, 3} {
		var kept bool
		s, kept = AppendRetained(s, v, 3, intCmp)
		if !kept {
			t.Fatalf("AppendRetained(%d) on a feed of %d = false, want true", v, len(s))
		}
	}
	// A full feed keeps an arrival newer than everything it holds: the
	// oldest entry is the one trimmed.
	s, kept := AppendRetained(s, 4, 3, intCmp)
	if !kept || !slices.Equal(s, []int{2, 3, 4}) {
		t.Fatalf("AppendRetained(4) = %v, %v; want [2 3 4], true", s, kept)
	}
	// An arrival at or ahead of the oldest entry is refused, and refusing
	// must not disturb the feed.
	for _, v := range []int{1, 2} {
		s, kept = AppendRetained(s, v, 3, intCmp)
		if kept {
			t.Errorf("AppendRetained(%d) on a full feed = true, want false", v)
		}
		if !slices.Equal(s, []int{2, 3, 4}) {
			t.Fatalf("a refused arrival changed the feed: %v, want [2 3 4]", s)
		}
	}
	// An arrival that is not the newest is still retained: the window is
	// ordered by value, not by arrival.
	s, kept = AppendRetained(s, 3, 3, intCmp)
	if !kept || !slices.Equal(s, []int{3, 3, 4}) {
		t.Fatalf("AppendRetained(3) = %v, %v; want [3 3 4], true", s, kept)
	}
}

// A feed holding more than the window it is trimmed to has no spare room, so
// it is refused on the same rule a full one is. Reading it as not-yet-full
// inserted an arrival the trim dropped on the same call and answered true for
// an event nothing holds, which is the one answer this function exists to keep
// out of a caller's ledger and its reply to a sender.
func TestAppendRetainedRefusesOnAFeedOverTheCap(t *testing.T) {
	intCmp := cmp.Compare[int]
	s := []int{1, 2, 3, 4, 5}
	for _, v := range []int{0, 1} {
		got, kept := AppendRetained(s, v, 3, intCmp)
		if kept {
			t.Errorf("AppendRetained(%d) on a %d-entry feed trimmed to 3 = true, want false", v, len(s))
		}
		if !slices.Equal(got, []int{1, 2, 3, 4, 5}) {
			t.Fatalf("a refused arrival changed the feed: %v", got)
		}
	}
	// A feed over the cap still admits an arrival that sorts after the oldest
	// entry: the trim drops the two entries before it, and the arrival is in
	// the result. This is the case an exactly-max test got right by accident.
	got, kept := AppendRetained(s, 3, 3, intCmp)
	if !kept || !slices.Equal(got, []int{3, 4, 5}) {
		t.Fatalf("AppendRetained(3) on a %d-entry feed = %v, %v; want [3 4 5], true", len(s), got, kept)
	}
	// The newest arrival is retained too, for the same reason.
	got, kept = AppendRetained(s, 6, 3, intCmp)
	if !kept || !slices.Equal(got, []int{4, 5, 6}) {
		t.Fatalf("AppendRetained(6) on a %d-entry feed = %v, %v; want [4 5 6], true", len(s), got, kept)
	}
}
