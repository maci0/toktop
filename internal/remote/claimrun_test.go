// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Executing Run twice at once must leave the polls as one execution did:
// the second loop is refused and polls nothing, and a run started after
// the first finished is unaffected.
func TestStatsRunSecondConcurrentRefused(t *testing.T) {
	s := &Stats{}
	pace := core.NewVirtualPacer()
	s.SetPacer(pace)
	ctx, cancel := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() { first <- s.Run(ctx, time.Hour) }()
	// The ticker registers only after the claim is taken, so its presence
	// proves the first run holds it; poll with a nil Client is a no-op, so
	// nothing else settles the race.
	deadline := time.Now().Add(5 * time.Second)
	for pace.Live() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the first Run never registered its ticker")
		}
		time.Sleep(time.Millisecond)
	}
	pace.Fire(time.Unix(1_700_000_000, 0))
	if err := s.Run(ctx, time.Hour); !errors.Is(err, errRunInProgress) {
		t.Fatalf("second Run = %v, want errRunInProgress", err)
	}
	cancel()
	select {
	case err := <-first:
		if err != nil {
			t.Fatalf("first Run = %v, want nil", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("first Run did not return after cancel")
	}

	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	restart := make(chan error, 1)
	go func() { restart <- s.Run(ctx2, time.Hour) }()
	deadline = time.Now().Add(5 * time.Second)
	for pace.Live() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the restarted Run never registered its ticker")
		}
		time.Sleep(time.Millisecond)
	}
	pace.Fire(time.Unix(1_700_000_100, 0))
	cancel2()
	select {
	case err := <-restart:
		if err != nil {
			t.Fatalf("restarted Run = %v, want nil", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("restarted Run did not return after cancel")
	}
}
