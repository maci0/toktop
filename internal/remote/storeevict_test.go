// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"path/filepath"
	"testing"
	"time"
)

// The per-path store table must hold a path only while a section on it is
// running or queued. A never-deleted entry per store path ever seen grows
// for the life of the process when a caller mints a fresh store path per
// operation; eviction at refcount zero is what bounds it.
func TestStoreTableEvictsIdlePaths(t *testing.T) {
	dir := t.TempDir()
	paths := []string{
		filepath.Join(dir, "a", "known_hosts"),
		filepath.Join(dir, "b", "known_hosts"),
	}
	for _, p := range paths {
		release := acquireStoreMutex(p)
		release()
		release() // a second release is a no-op, not a double decrement
	}
	storeMuTableMu.Lock()
	n := len(storeMuTable)
	storeMuTableMu.Unlock()
	if n != 0 {
		t.Fatalf("store table holds %d idle entries after every release, want 0", n)
	}
	// Mutual exclusion survives eviction: a queued acquirer waits behind the
	// holder on the holder's entry, not a fresh one minted beside it.
	held := make(chan struct{})
	unhold := make(chan struct{})
	go func() {
		rel := acquireStoreMutex(paths[0])
		close(held)
		<-unhold
		rel()
	}()
	<-held
	second := make(chan struct{})
	go func() {
		rel := acquireStoreMutex(paths[0])
		rel()
		close(second)
	}()
	select {
	case <-second:
		t.Fatal("second acquire entered beside the holder after eviction")
	case <-time.After(50 * time.Millisecond):
	}
	storeMuTableMu.Lock()
	kept := storeMuTable[paths[0]]
	storeMuTableMu.Unlock()
	if kept == nil {
		t.Fatal("entry evicted while a holder and a waiter reference it")
	}
	close(unhold)
	<-second
}
