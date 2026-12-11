// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package demo

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Executing Run twice at once must leave the timeline as one execution
// did: the second loop is refused, emits nothing, and a run started after
// the first finished is unaffected.
func TestRunSecondConcurrentRefused(t *testing.T) {
	s := NewSource(5*time.Millisecond, 7)
	ch := make(chan core.Snapshot, 8)
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { first <- s.Run(ctx, ch) }()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("the first Run never emitted")
	}
	if err := s.Run(ctx, ch); !errors.Is(err, errRunInProgress) {
		t.Fatalf("second Run = %v, want errRunInProgress", err)
	}
	// Drain what the live run buffered so a stale frame cannot stand in
	// for the refused run's silence.
	for len(ch) > 0 {
		<-ch
	}
	cancel()
	if err := <-first; err != nil {
		t.Fatalf("first Run = %v, want nil", err)
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	restart := make(chan error, 1)
	go func() { restart <- s.Run(ctx2, ch) }()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("the restarted Run never emitted")
	}
	cancel2()
	if err := <-restart; err != nil {
		t.Fatalf("restarted Run = %v, want nil", err)
	}
}
