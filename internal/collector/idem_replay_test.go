// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Reproduction for the idempotency review: an id-less event resent byte for
// byte (a sender that never saw the 202 and holds no Idempotency-Key) is
// recorded, and counted, twice. feedState/postStream helpers live in
// ingest_replay_test.go (same package).
func TestIdemReplayWithoutKeyCountsOnce(t *testing.T) {
	// Not parallel: SetNow replaces the process-global sysmon, gpu, provider
	// and probe clocks, which a sibling test's sampler goroutines read.
	now := time.Unix(1_700_000_000, 0).UTC()
	c := New(nil, time.Second)
	c.SetNow(func() time.Time { return now })
	t.Cleanup(func() { c.SetNow(nil) })
	url := serveIngest(t, c)

	body := "{\"agent\":\"coder\",\"kind\":\"turn\",\"output_tokens\":300,\"prompt_tokens\":4000}\n"
	first := postStream(t, url, body, "")
	if first == "" {
		t.Fatal("empty first ack")
	}
	one := c.feedState(now)
	if len(one.events) != 1 {
		t.Fatalf("one run left %d events, want 1", len(one.events))
	}
	again := postStream(t, url, body, "")
	t.Logf("replay ack: %s", again)
	two := c.feedState(now)
	// Same logical send executed twice must leave the feed as one run did.
	if !one.equal(two) {
		t.Fatalf("id-less replay moved the feed: one=%+v two=%+v events %d -> %d",
			one.sum.Rates, two.sum.Rates, len(one.events), len(two.events))
	}
	ev := core.AgentEvent{At: now, Agent: "coder", OutputTokens: 300}
	if !c.RecordAgent(ev) {
		t.Fatal("first direct record refused")
	}
	if c.RecordAgent(ev) {
		t.Fatal("identical direct replay recorded twice")
	}
}

// An unstamped event recorded directly, with no ingest stamp between the
// attempts, derives its key on the zero stamp both times: a caller that
// retries from the same value it first sent must not mint a fresh key per
// attempt merely because the arrival instant moved. Two distinct
// unstamped sends with identical counts therefore collide here, the
// documented cost of a content-derived key; a sender that needs them
// distinguished carries an id.
func TestUnstampedDirectReplayCountsOnce(t *testing.T) {
	// Not parallel: SetNow replaces the process-global sysmon, gpu, provider
	// and probe clocks, which a sibling test's sampler goroutines read.
	now := time.Unix(1_700_000_000, 0).UTC()
	clock := now
	c := New(nil, time.Second)
	c.SetNow(func() time.Time { return clock })
	t.Cleanup(func() { c.SetNow(nil) })
	ev := core.AgentEvent{Agent: "coder", OutputTokens: 300}
	if !c.RecordAgent(ev) {
		t.Fatal("first direct record refused")
	}
	c.mu.Lock()
	one := append([]core.AgentEvent(nil), c.agents...)
	c.mu.Unlock()
	if len(one) != 1 || !one[0].At.Equal(now) {
		t.Fatalf("one run left %+v, want one event stamped at arrival", one)
	}
	clock = now.Add(2 * time.Second)
	if c.RecordAgent(ev) {
		t.Fatal("unstamped replay recorded twice")
	}
	c.mu.Lock()
	two := append([]core.AgentEvent(nil), c.agents...)
	c.mu.Unlock()
	if len(two) != len(one) || two[0] != one[0] {
		t.Fatalf("replay moved the feed: one=%+v two=%+v", one, two)
	}
}

// A probe sample recorded twice — a retried wave, a replayed fan-out —
// must leave the ring as recording it once did: one entry for the slot
// the wave stamps, carrying the later reading. Distinct slots at one
// instant (another backend, another model) stay distinct rows.
func TestProbeReplayCountsOnce(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_000, 0).UTC()
	c := New(nil, time.Second)
	s := core.ProbeSample{At: now, Addr: "http://127.0.0.1:11434", Model: "llama3", OK: true, TokPS: 42, Tokens: 100}
	c.RecordProbe(s)
	c.mu.Lock()
	one := append([]core.ProbeSample(nil), c.probes...)
	c.mu.Unlock()
	if len(one) != 1 {
		t.Fatalf("one run left %d probes, want 1", len(one))
	}
	c.RecordProbe(s)
	c.mu.Lock()
	two := append([]core.ProbeSample(nil), c.probes...)
	c.mu.Unlock()
	if len(two) != len(one) || two[0] != one[0] {
		t.Fatalf("replay moved the ring: one=%+v two=%+v", one, two)
	}
	// A replay carrying a fresher reading replaces the slot, not adds a row.
	later := s
	later.TokPS = 43
	c.RecordProbe(later)
	c.mu.Lock()
	three := append([]core.ProbeSample(nil), c.probes...)
	c.mu.Unlock()
	if len(three) != 1 || three[0].TokPS != 43 {
		t.Fatalf("replayed reading did not replace its slot: %+v", three)
	}
	// Other slots at the same instant are other probes.
	c.RecordProbe(core.ProbeSample{At: now, Addr: "http://127.0.0.1:8000", Model: "llama3", OK: true, TokPS: 10})
	c.RecordProbe(core.ProbeSample{At: now, Addr: "http://127.0.0.1:11434", Model: "other", OK: true, TokPS: 11})
	c.mu.Lock()
	n := len(c.probes)
	c.mu.Unlock()
	if n != 3 {
		t.Fatalf("distinct slots collapsed: %d probes, want 3", n)
	}
	// A zero sample occupying a slot holds no reading to preserve, so a
	// real reading for the slot replaces it outright (still one row).
	c2 := New(nil, time.Second)
	zero := core.ProbeSample{At: now, Addr: "http://127.0.0.1:8000", Model: "m"}
	c2.RecordProbe(zero)
	c2.RecordProbe(core.ProbeSample{At: now, Addr: "http://127.0.0.1:8000", Model: "m", OK: true, TokPS: 9})
	c2.mu.Lock()
	got := append([]core.ProbeSample(nil), c2.probes...)
	c2.mu.Unlock()
	if len(got) != 1 || !got[0].OK || got[0].TokPS != 9 {
		t.Fatalf("zero slot then reading left %+v, want one OK row", got)
	}
}
