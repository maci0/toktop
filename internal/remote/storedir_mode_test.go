// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A store directory MkdirAll did not create keeps whatever mode it arrived
// with: an installer, an earlier tool, or a restored backup archive leaving
// it at 0755 left the pins listable by every account on a shared host while
// the store inside was written 0600. The first write promising 0700 has to
// hold for a directory that already exists, not only for one it creates.
func TestStoreDirIsTightenedWhenItAlreadyExists(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are a POSIX notion; Windows reports ACL-inherited modes")
	}
	dir := filepath.Join(t.TempDir(), "toktop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "known_hosts")
	if err := writeKnownHosts(path, map[string]string{"h:22": pinLine("h:22", "pinned")}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o700 {
		t.Errorf("store directory mode = %#o, want %#o: a pre-existing 0755 directory must not stay world-listable around a 0600 store", got, 0o700)
	}
}

// lockStore creates the directory before taking the lock, on a first connect
// where no write has created it yet. That path reaches the same helper, so a
// lock taken in a wider pre-existing directory tightens it too rather than
// leaving the lock file listable beside a private store.
func TestLockStoreTightensAPreExistingStoreDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are a POSIX notion; Windows reports ACL-inherited modes")
	}
	dir := filepath.Join(t.TempDir(), "toktop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "known_hosts")
	if err := lockStore(path, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o700 {
		t.Errorf("store directory mode = %#o, want %#o", got, 0o700)
	}
}
