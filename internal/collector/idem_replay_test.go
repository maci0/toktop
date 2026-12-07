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
	t.Parallel()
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
