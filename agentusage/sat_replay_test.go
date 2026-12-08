// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"math"
	"testing"
)

// satAdd and satAdd64 sum non-negative counters saturating at
// maxSaneTokens. A negative leg is not a counter: dropping it (the
// zero operand's rule, and SatAddSpan's) keeps an accumulated total
// from being subtracted back down, and a single negative leg must not
// read as the ceiling.
func TestSatAddDropsNegativeLegs(t *testing.T) {
	t.Parallel()
	if got := satAdd(5, -3); got != 5 {
		t.Fatalf("satAdd(5, -3) = %d, want 5", got)
	}
	if got := satAdd(-5, 3); got != 3 {
		t.Fatalf("satAdd(-5, 3) = %d, want 3", got)
	}
	if got := satAdd(-5, -3); got != 0 {
		t.Fatalf("satAdd(-5, -3) = %d, want 0", got)
	}
	if got := satAdd(-1, 0); got != 0 {
		t.Fatalf("satAdd(-1, 0) = %d, want 0", got)
	}
	if got := satAdd64(5, -3); got != 5 {
		t.Fatalf("satAdd64(5, -3) = %d, want 5", got)
	}
	if got := satAdd64(-5, 3); got != 3 {
		t.Fatalf("satAdd64(-5, 3) = %d, want 3", got)
	}
	if got := satAdd64(math.MinInt64, math.MinInt64); got != 0 {
		t.Fatalf("satAdd64(min, min) = %d, want 0", got)
	}
}
