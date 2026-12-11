// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package demo

import (
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// A ProbeAll fired twice at one simulated instant — a held 'p', a ticker
// landing on a manual wave — is one logical wave executed twice. It must
// leave the history as one execution did: one sample per backend slot,
// not a second row synthesized from a fresh probe-stream draw. The live
// collector replaces a replayed wave's slot (see
// collector.TestProbeReplayCountsOnce); the demo must answer the same
// way or a replayed frame counts two probes where one ran.
func TestProbeAllReplayAtOneInstantCountsOnce(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(time.Second, 42)
	s.SetOrigin(t0)
	s.stepAt(t0)

	s.ProbeAll()
	s.mu.Lock()
	one := append([]core.ProbeSample(nil), s.probes...)
	s.mu.Unlock()
	if len(one) != len(s.backends) {
		t.Fatalf("one wave left %d samples, want one per backend (%d): %+v", len(one), len(s.backends), one)
	}

	s.ProbeAll()
	s.mu.Lock()
	two := append([]core.ProbeSample(nil), s.probes...)
	s.mu.Unlock()
	if len(two) != len(one) {
		t.Fatalf("replayed wave left %d samples, want %d (one run): %+v", len(two), len(one), two)
	}
	for i := range one {
		if two[i] != one[i] {
			t.Fatalf("replayed wave replaced slot %d: one=%+v two=%+v", i, one[i], two[i])
		}
	}

	// A later instant is a new wave, not a replay: it appends.
	s.stepAt(t0.Add(time.Second))
	s.ProbeAll()
	s.mu.Lock()
	n := len(s.probes)
	s.mu.Unlock()
	if n != 2*len(one) {
		t.Fatalf("wave at a later instant left %d samples, want %d", n, 2*len(one))
	}
}

// The cadence catch-up fires several waves at one frame instant on
// purpose: they are distinct readings at one instant, and the fixture
// keeps them all (see core.ProbeCmp). Deduplicating the UI wave must not
// collapse those.
func TestProbeEveryCatchUpKeepsDistinctWaves(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(4*time.Second, 7)
	s.SetOrigin(t0)
	s.ProbeEvery(time.Second)
	s.stepAt(t0)
	s.stepAt(t0.Add(4 * time.Second))
	if got, want := len(s.probes), 5*len(s.backends); got != want {
		t.Fatalf("catch-up left %d samples, want %d (five waves kept)", got, want)
	}
}

// A cadence wave already fired at the frame instant occupies every
// backend slot there. A UI wave at that same instant is the same
// logical wave executed twice and must synthesize nothing.
func TestCadenceThenUIWaveCountsOnce(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(time.Second, 42)
	s.SetOrigin(t0)
	s.ProbeEvery(time.Second)
	s.stepAt(t0)

	s.mu.Lock()
	one := append([]core.ProbeSample(nil), s.probes...)
	s.mu.Unlock()
	if len(one) != len(s.backends) {
		t.Fatalf("cadence wave left %d samples, want %d", len(one), len(s.backends))
	}
	s.ProbeAll()
	s.mu.Lock()
	two := append([]core.ProbeSample(nil), s.probes...)
	s.mu.Unlock()
	if len(two) != len(one) {
		t.Fatalf("UI wave after cadence left %d samples, want %d", len(two), len(one))
	}
	for i := range one {
		if two[i] != one[i] {
			t.Fatalf("UI wave replaced slot %d: %+v vs %+v", i, one[i], two[i])
		}
	}
}
