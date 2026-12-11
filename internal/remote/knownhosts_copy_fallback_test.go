// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Recovery tries the copies in copiesByRecency order, so a damaged fresher
// copy ends the recovery even when the older copy beside it still parses and
// holds pins. That includes the plain `cp .bak known_hosts` the refusal
// itself tells the operator to run: a .bak whose tail a filesystem lost
// reads back as no pins at all, while the displaced copy beside it is still
// whole. Falling back to a copy that parses recovers those pins instead of
// forcing a re-TOFU for every host while a usable copy sits beside the store.
func TestReadKnownHostsFallsBackToAnOlderCopyThatParses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "known_hosts")
	pin := pinLine("h:22", "remembered")
	if err := os.WriteFile(displacedPath(path), []byte(pin+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-time.Hour)
	_ = os.Chtimes(displacedPath(path), old, old)
	// The fresher copy is the one damaged: a truncated tail reads as a store
	// holding no records, which parseKnownHosts refuses.
	if err := os.WriteFile(backupPath(path), []byte("h:22 \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(backupPath(path), now, now)
	stageInterrupted(t, path)

	store, err := readKnownHosts(path)
	if err != nil {
		t.Fatalf("a damaged fresher copy ends the recovery though an older copy parses: %v", err)
	}
	if store["h:22"] != pin {
		t.Fatalf("store = %v, want the pin the older copy held", store)
	}
	// The freshest copy that parses is the one a refusal names for an
	// operator restore, so the same fallback has to hold there: a store
	// present but damaged names the displaced copy, not the damaged .bak.
	if err := os.WriteFile(path, []byte("h:22 \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = readKnownHosts(path)
	if err == nil {
		t.Fatal("readKnownHosts accepted a damaged store")
	}
	if !strings.Contains(err.Error(), displacedPath(path)) || strings.Contains(err.Error(), backupPath(path)) {
		t.Errorf("error should name the copy that parses, got: %v", err)
	}
}

// An over-cap store is refused by name, never truncated into a parse
// error or read as holding no pins: the read is spent on every connect,
// so an unbounded read would grow memory for the life of the dashboard.
func TestReadKnownHostsRefusesOverCapStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	big := pinLine("h:22", "remembered") + "\n" + strings.Repeat("# pad\n", maxKnownHostsBytes/6+1)
	if err := os.WriteFile(path, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readKnownHosts(path); err == nil {
		t.Fatal("readKnownHosts accepted an over-cap store")
	} else if !strings.Contains(err.Error(), "over") || !strings.Contains(err.Error(), path) {
		t.Errorf("error should name the over-cap store, got: %v", err)
	}
}
