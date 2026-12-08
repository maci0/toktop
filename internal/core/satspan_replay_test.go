// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"testing"
	"time"
)

// SatAddSpan saturates at MaxEventSpan, the ceiling the event boundary
// applies to a single span. A leg already past that ceiling (a raw
// turnSpan value, an event span that never went through
// ClampEventSpan) summed with zero must not come back over the ceiling:
// every accumulator that folds spans through this helper would then
// publish a span the boundary itself refuses to carry, and Summarize
// would divide by it.
func TestSatAddSpanCapsASingleOverCeilingLeg(t *testing.T) {
	t.Parallel()
	if got := SatAddSpan(MaxEventSpan+time.Hour, 0); got != MaxEventSpan {
		t.Fatalf("SatAddSpan(over, 0) = %v, want %v", got, MaxEventSpan)
	}
	if got := SatAddSpan(0, MaxEventSpan+time.Hour); got != MaxEventSpan {
		t.Fatalf("SatAddSpan(0, over) = %v, want %v", got, MaxEventSpan)
	}
}

// Summarize folds spans and tokens through the same event boundary the
// producers use: a leg past MaxEventSpan or MaxEventTokens is dropped, not
// saturated.
func TestSummarizeDropsOverCeilingLegs(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_700_000_100, 0)
	events := []AgentEvent{
		{At: now, Agent: "grok", OutputTokens: MaxEventTokens + 1, PromptTokens: 9000, Span: MaxEventSpan + time.Hour},
	}
	sum := Summarize(events, now)
	if len(sum.Rates) != 1 {
		t.Fatalf("rates = %d, want 1", len(sum.Rates))
	}
	r := sum.Rates[0]
	if r.Tokens != 0 {
		t.Fatalf("Tokens = %d, want 0 (over-ceiling leg dropped)", r.Tokens)
	}
	if r.TokPS != 0 {
		t.Fatalf("TokPS = %v, want 0 (no valid span leg)", r.TokPS)
	}
}
