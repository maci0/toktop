// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Counters saturate at core.MaxEventTokens and a span can be a nanosecond,
// so the bare quotient reads ~1e21 tok/s. Rates saturate at the same
// ceiling an engine-reported gauge gets, on both the recorded-span and
// wall-gap arms.
func TestRateSaturatesQuotient(t *testing.T) {
	t0 := time.Unix(1_000_000, 0)
	prev := Sample{Output: 0, Input: 0, Span: 0, At: t0}
	recorded := Sample{Output: core.MaxEventTokens, Input: core.MaxEventTokens, Span: time.Nanosecond, At: t0.Add(time.Minute)}
	if r, ok := Rate(prev, recorded); !ok || r != core.MaxSaneTokPS {
		t.Errorf("Rate over recorded span = %v,%v want %v,true", r, ok, float64(core.MaxSaneTokPS))
	}
	if r, ok := InputRate(prev, recorded); !ok || r != core.MaxSaneTokPS {
		t.Errorf("InputRate over recorded span = %v,%v want %v,true", r, ok, float64(core.MaxSaneTokPS))
	}
	wall := Sample{Output: core.MaxEventTokens, Input: core.MaxEventTokens, At: t0.Add(time.Nanosecond)}
	if r, ok := Rate(prev, wall); !ok || r != core.MaxSaneTokPS {
		t.Errorf("Rate over wall gap = %v,%v want %v,true", r, ok, float64(core.MaxSaneTokPS))
	}
}
