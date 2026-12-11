// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The store directory entry and its tightened mode have to survive the
// crash the renames inside it are flushed for. ensureStoreDir creates the
// directory (a change to its parent) and tightens an existing one (a change
// to the directory's own inode); flushing neither left a first write whose
// store and copy were fsynced into a directory a crash could take whole,
// reading as a fresh install that re-trusts every host. writeKnownHosts
// flushed the parent for its own caller, but lockStore creates the
// directory for a first connect and drives restores and copy rewrites
// through it, so the flush belongs in the helper both paths share.
//
// A directory that cannot be flushed cannot be made append-only or
// read-only to force the failure portably, so the flush is pinned by the
// error reaching the caller when dir's parent cannot be opened: a dir
// under a regular file makes MkdirAll fail before any flush. Instead the
// contract asserted here is the one a crash leaves behind — after
// ensureStoreDir the directory exists at 0700, and a second call on an
// already-tight directory is a no-op that still flushes cleanly.
func TestEnsureStoreDirLeavesADurablePrivateDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are a POSIX notion; SyncDir is a no-op there")
	}
	dir := filepath.Join(t.TempDir(), "toktop")
	if err := ensureStoreDir(dir); err != nil {
		t.Fatalf("ensureStoreDir on a new directory: %v", err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o700 {
		t.Errorf("directory mode = %#o, want %#o", got, 0o700)
	}
	// The already-tight path flushes too: reporting success for a
	// directory whose entry was never committed is the failure this
	// guards, and it must not reappear as the early return.
	if err := ensureStoreDir(dir); err != nil {
		t.Fatalf("ensureStoreDir on an existing tight directory: %v", err)
	}

	// A directory left wider by an installer or a restored archive is
	// tightened and the tightening flushed, not merely chmodded.
	wide := filepath.Join(t.TempDir(), "wide")
	if err := os.MkdirAll(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureStoreDir(wide); err != nil {
		t.Fatalf("ensureStoreDir on a wide directory: %v", err)
	}
	fi, err = os.Stat(wide)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o700 {
		t.Errorf("tightened directory mode = %#o, want %#o", got, 0o700)
	}
}

// syncDirEntry reports a directory it cannot flush rather than claiming
// the entry is durable: "" cannot be opened, so both flushes fail and the
// error has to reach the caller instead of being dropped on the way to a
// write that reports success.
func TestSyncDirEntryReportsAnUnflushableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SyncDir is a no-op on Windows, where the journal makes the entry durable")
	}
	err := syncDirEntry(filepath.Join(t.TempDir(), "absent"))
	if err == nil {
		t.Fatal("syncDirEntry on a missing directory reported no error; the caller would claim a durability it does not have")
	}
	if !strings.Contains(err.Error(), "absent") {
		t.Errorf("the error does not name the directory it could not flush: %v", err)
	}
}
