// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A second Run while the first is live is refused and starts nothing: one
// poll loop owns the offsets and the published sample, and a second loop on
// the same watcher would serialize on pollMu over those offsets and deliver
// the same growth to its onChange a second time, billing it twice to a
// caller differencing consecutive samples. The mirror of the same claim in
// internal/collector and internal/agentwatch, asserted the same way.
func TestWatcherSecondRunRefusedWhileFirstIsLive(t *testing.T) {
	store := withStore(t, "claude")
	work := t.TempDir()
	_ = store
	w := Watch("claude", work, time.Now())
	if w == nil {
		t.Fatal("claude should be supported")
	}

	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan struct{})
	go func() {
		defer close(first)
		w.Run(ctx, time.Hour, nil)
	}()

	// The first Run has claimed by the time any scheduling lets the second
	// reach Run, so poll rather than assume: a refusal asserted before the
	// claim was taken would pass for the wrong reason.
	deadline := time.Now().Add(2 * time.Second)
	for {
		w.mu.Lock()
		live := w.running
		w.mu.Unlock()
		if live {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first Run never claimed the watcher")
		}
		time.Sleep(time.Millisecond)
	}

	// The second Run returns promptly, having started no loop of its own.
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx, time.Hour, nil)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("second Run did not return promptly; it started a second poll loop")
	}

	cancel()
	select {
	case <-first:
	case <-time.After(2 * time.Second):
		t.Fatal("first Run did not return after its context was canceled")
	}

	// The claim is released with the run, so a run started after a finished
	// one is a fresh join rather than a second live loop.
	after, cancelAfter := context.WithCancel(context.Background())
	cancelAfter()
	doneAfter := make(chan struct{})
	go func() {
		defer close(doneAfter)
		w.Run(after, time.Hour, nil)
	}()
	select {
	case <-doneAfter:
	case <-time.After(2 * time.Second):
		t.Fatal("Run after the first returned did not finish")
	}
	w.mu.Lock()
	reread := w.running
	w.mu.Unlock()
	if reread {
		t.Fatal("claim was not released when the first Run returned")
	}
}

// Two concurrent Runs race for the claim, and exactly one wins: the loser
// must be refused rather than admitted, or the guard holds only against a
// caller that happens to be slow.
func TestWatcherConcurrentRunsExactlyOneHoldsTheClaim(t *testing.T) {
	store := withStore(t, "claude")
	work := t.TempDir()
	_ = store
	w := Watch("claude", work, time.Now())
	if w == nil {
		t.Fatal("claude should be supported")
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var refusals atomic.Int32
	start := make(chan struct{})
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// A refused Run returns at once; the winner blocks until the
			// cancel below. Count a prompt return while the context is
			// still live as the refusal.
			done := make(chan struct{})
			go func() {
				defer close(done)
				w.Run(ctx, time.Hour, nil)
			}()
			select {
			case <-done:
				if ctx.Err() == nil {
					refusals.Add(1)
				}
			case <-time.After(2 * time.Second):
			}
		}()
	}
	close(start)
	deadline := time.Now().Add(5 * time.Second)
	for refusals.Load() != 1 {
		if time.Now().After(deadline) {
			t.Fatalf("refusals = %d, want 1", refusals.Load())
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	wg.Wait()
	if refusals.Load() != 1 {
		t.Fatalf("%d of 2 runs refused, want 1", refusals.Load())
	}
}
