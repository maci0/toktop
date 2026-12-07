// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package demo

import (
	"testing"
	"time"
)

// A simulated instant that jumps far past the cadence grid — a laptop
// suspended for weeks with the demo running, resumed on a stepped
// timeline — must not fire one wave per missed cadence: at a 1s cadence a
// month is 2.6M waves in a single frame, each synthesizing a sample per
// backend into the retained ring. The catch-up coalesces whole missed
// cadences once the per-frame bound is spent, the frame returns at once,
// and the schedule resumes on its grid from there.
func TestProbeEveryHugeJumpCoalesces(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(time.Second, 7)
	s.SetOrigin(t0)
	s.ProbeEvery(time.Second)
	s.stepAt(t0)

	jumped := t0.Add(100_000_000 * time.Second)
	start := time.Now()
	s.stepAt(jumped)
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("a 100000000s jump took %v to frame; catch-up is bound at %d waves", elapsed, maxProbeCatchUp)
	}
	if want := jumped.Add(time.Second); !s.nextUIProbe.Equal(want) {
		t.Fatalf("next wave due at %v, want the first grid boundary past the jump, %v", s.nextUIProbe, want)
	}

	// The schedule is back on its grid: the next boundary fires a wave
	// stamped there.
	s.stepAt(jumped.Add(time.Second))
	found := false
	for _, p := range s.probes {
		if p.At.Equal(jumped.Add(time.Second)) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no wave stamped at the first boundary after the jump")
	}
}
