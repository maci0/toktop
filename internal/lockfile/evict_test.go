// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package lockfile

import (
	"path/filepath"
	"testing"
	"time"
)

// The per-path table must hold a path only while an acquire on it is running
// or queued. A never-deleted entry per path ever seen grows for the life of
// the process when a caller mints a fresh lock path per operation; eviction
// at refcount zero is what bounds it, and a fresh acquire re-mints.
func TestInProcessTableEvictsIdlePaths(t *testing.T) {
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "a.lock"),
		filepath.Join(dir, "b.lock"),
	}
	for _, p := range paths {
		release := acquireInProcess(p)
		release()
		release() // a second release is a no-op, not a double decrement
	}
	// Count only this test's paths: the table is package-global, and another
	// test's lock still settling under -shuffle is not an idle entry of ours.
	n := 0
	inProcessLocksMu.Lock()
	for _, p := range paths {
		if _, ok := inProcessLocks[p]; ok {
			n++
		}
	}
	inProcessLocksMu.Unlock()
	if n != 0 {
		t.Fatalf("in-process table holds %d idle entries after every release, want 0", n)
	}
	// Mutual exclusion survives eviction: a queued acquirer waits behind the
	// holder on the holder's entry, not a fresh one minted beside it.
	held := make(chan struct{})
	unhold := make(chan struct{})
	go func() {
		rel := acquireInProcess(paths[0])
		close(held)
		<-unhold
		rel()
	}()
	<-held
	second := make(chan struct{})
	go func() {
		rel := acquireInProcess(paths[0])
		rel()
		close(second)
	}()
	select {
	case <-second:
		t.Fatal("second acquire entered beside the holder after eviction")
	case <-time.After(50 * time.Millisecond):
	}
	inProcessLocksMu.Lock()
	kept := inProcessLocks[paths[0]]
	inProcessLocksMu.Unlock()
	if kept == nil {
		t.Fatal("entry evicted while a holder and a waiter reference it")
	}
	close(unhold)
	<-second
}
