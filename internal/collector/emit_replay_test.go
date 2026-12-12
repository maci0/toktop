// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"context"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/provider"
)

// An emit executed twice at the same instant (a driver firing a tick
// twice, a warm pass landing on a tick) must leave the history rings as
// one execution did: rates already holds its EMA on a zero-length
// interval, so the push must not append a second point for it either.
func TestEmitReplayAtSameInstantCountsOnce(t *testing.T) {
	// Not parallel: SetNow replaces the process-global sysmon, gpu, provider
	// and probe clocks, which a sibling test's sampler goroutines read.
	m := &provider.Metrics{OutTotal: 100, Models: []core.ModelInfo{{Name: "m"}}}
	ch := make(chan core.Snapshot, 2)
	now := time.Unix(1_700_000_000, 0).UTC()
	c := New([]provider.Provider{(&fakeProvider{label: "e", addr: "http://127.0.0.1:9", m: m}).asProvider()}, time.Second)
	c.SetNow(func() time.Time { return now })
	t.Cleanup(func() { c.SetNow(nil) })
	c.emit(context.Background(), ch)
	one := <-ch
	c.emit(context.Background(), ch) // duplicate execution, same instant
	two := <-ch
	if len(two.Providers[0].OutHist) != len(one.Providers[0].OutHist) {
		t.Fatalf("duplicate emit appended history: %d -> %d (%v -> %v)",
			len(one.Providers[0].OutHist), len(two.Providers[0].OutHist),
			one.Providers[0].OutHist, two.Providers[0].OutHist)
	}
	// A wrapped ring replaces its newest slot on a duplicate instant
	// rather than overwriting its oldest.
	r := &timedRing{}
	for i := range core.HistoryLen {
		r.push(float64(i), now.Add(time.Duration(i)*time.Second))
	}
	r.push(999, now.Add(time.Duration(core.HistoryLen-1)*time.Second))
	if got := r.copy(); len(got) != core.HistoryLen || got[len(got)-1] != 999 || got[0] != 0 {
		t.Fatalf("wrapped duplicate push left len=%d first=%v last=%v, want %d/0/999", len(got), got[0], got[len(got)-1], core.HistoryLen)
	}
}
