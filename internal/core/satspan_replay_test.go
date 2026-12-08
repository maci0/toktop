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
