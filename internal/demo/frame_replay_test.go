// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package demo

import (
	"reflect"
	"testing"
	"time"
)

// A frame executed twice at one simulated instant — a driver stepping the
// same instant twice, a tick landing on the frame it already produced —
// must leave the histories as one execution did. The live collector holds
// its EMA on a zero-length interval and replaces its ring slot for the
// instant; the demo frame is the unit there, so its replay advances
// neither t nor the rings, and its genEvent/genProbe schedules. A later
// instant is a new frame and appends as before.
func TestFrameReplayAtSameInstantCountsOnce(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(time.Second, 42)
	s.SetOrigin(t0)
	s.stepAt(t0)
	s.stepAt(t0.Add(10 * time.Second))
	agents, probes := len(s.agents), len(s.probes)
	hist, stamps := len(s.histOut["ollama"]), len(s.ts["ollama"])
	if hist != 2 {
		t.Fatalf("setup: hist = %d, want 2", hist)
	}

	s.stepAt(t0.Add(10 * time.Second)) // duplicate execution, same instant
	if len(s.agents) != agents || len(s.probes) != probes {
		t.Fatalf("replayed frame added events/probes: agents %d->%d probes %d->%d",
			agents, len(s.agents), probes, len(s.probes))
	}
	if len(s.histOut["ollama"]) != hist || len(s.ts["ollama"]) != stamps {
		t.Fatalf("replayed frame appended history: hist %d->%d stamps %d->%d",
			hist, len(s.histOut["ollama"]), stamps, len(s.ts["ollama"]))
	}

	s.stepAt(t0.Add(11 * time.Second)) // a later instant is a new frame
	if len(s.histOut["ollama"]) != hist+1 {
		t.Fatalf("frame at a later instant left hist %d, want %d", len(s.histOut["ollama"]), hist+1)
	}
}

// The snapshot half of the same replay: stepAt snapshots every step, and
// sysSample draws from the frame stream, so a second snapshot at the
// instant the first was built would redraw the host vitals (and advance
// the stream for every later frame). One step executed twice returns the
// one snapshot; the next instant draws again and differs.
func TestSnapshotReplayAtSameInstantCountsOnce(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(time.Second, 42)
	s.SetOrigin(t0)
	one := s.stepAt(t0)
	two := s.stepAt(t0) // duplicate execution, same instant
	if one.Sys.Load1 != two.Sys.Load1 || len(one.Sys.Temps) != len(two.Sys.Temps) || one.Sys.Temps[0].MilliC != two.Sys.Temps[0].MilliC {
		t.Fatalf("replayed snapshot redrew vitals: load %v/%v temp %v/%v",
			one.Sys.Load1, two.Sys.Load1, one.Sys.Temps[0].MilliC, two.Sys.Temps[0].MilliC)
	}
	if len(two.Providers) != len(one.Providers) || two.Providers[0].OutTokPS != one.Providers[0].OutTokPS {
		t.Fatalf("replayed snapshot moved providers: %+v vs %+v", one.Providers, two.Providers)
	}
	// The returned copies are detached: mutating one cannot move the
	// cached one the next replay is answered from.
	two.Providers[0].OutHist = append(two.Providers[0].OutHist, 999)
	three := s.stepAt(t0)
	if len(three.Providers[0].OutHist) != len(one.Providers[0].OutHist) {
		t.Fatalf("cached snapshot aliased a returned one: %d vs %d entries",
			len(three.Providers[0].OutHist), len(one.Providers[0].OutHist))
	}
}

// A frame executed twice at one simulated instant — a driver stepping
// the same instant twice, a ticker landing on the frame it already
// fired — is one logical frame executed twice. It must leave the
// timeline as one execution did: one history point and the same
// snapshot, not a second point drawn from fresh rng reads. snapshot
// itself draws sysSample from rng, so the replay must reuse that sample
// too, or the next distinct frame reads a stream the duplicate moved.
func TestFrameReplayAtOneInstantCountsOnce(t *testing.T) {
	t0 := time.Unix(1_700_000_000, 0).UTC()
	s := NewSource(time.Second, 7)
	s.SetOrigin(t0)

	one := s.stepAt(t0)
	if n := len(one.Providers[0].OutHist); n != 1 {
		t.Fatalf("one frame left %d history points, want 1", n)
	}
	two := s.stepAt(t0)
	if !reflect.DeepEqual(one, two) {
		t.Fatalf("replayed frame changed the snapshot:\none=%+v\ntwo=%+v", one, two)
	}
	// The next distinct instant follows a single execution's stream:
	// an identical source stepped once per instant agrees throughout.
	want := NewSource(time.Second, 7)
	want.SetOrigin(t0)
	want.stepAt(t0)
	if got, exp := s.stepAt(t0.Add(time.Second)), want.stepAt(t0.Add(time.Second)); !reflect.DeepEqual(got, exp) {
		t.Fatalf("frame after a replay diverged from one execution:\ngot=%+v\nwant=%+v", got, exp)
	}
}
