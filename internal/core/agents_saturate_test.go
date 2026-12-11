// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"testing"
	"time"
)

// Token totals saturate per leg at MaxEventTokens and a span can be a
// nanosecond, so the bare quotient reads ~1e21 tok/s. Rates saturate at
// the same ceiling an engine-reported gauge gets.
func TestSummarizeRatesSaturate(t *testing.T) {
	now := time.Unix(1_700_000_100, 0)
	events := []AgentEvent{
		{At: now.Add(-time.Second), Agent: "claude", OutputTokens: MaxEventTokens, PromptTokens: MaxEventTokens},
		{At: now.Add(-time.Second + time.Nanosecond), Agent: "claude", OutputTokens: MaxEventTokens, PromptTokens: MaxEventTokens},
	}
	for _, r := range Summarize(events, now).Rates {
		if r.Agent != "claude" {
			continue
		}
		if r.TokPS != MaxSaneTokPS || r.PromptPS != MaxSaneTokPS {
			t.Fatalf("rates = %v/%v, want saturated %v", r.TokPS, r.PromptPS, float64(MaxSaneTokPS))
		}
		return
	}
	t.Fatal("no claude rate row")
}
