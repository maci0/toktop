// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build sqlite

package agentusage

import (
	"path/filepath"
	"testing"
	"time"
)

// A cached connection must carry a lifetime bound: the handle cache holds one
// connection per store for the life of the process, and without a bound a
// dashboard left running for weeks pins every store's page cache and
// descriptor against a writer that has long since closed. database/sql
// exposes no getter for the bound, so this pins the constant the opener must
// apply and that the bound is a real duration a poll can outlive.
func TestOpenReadOnlyBoundsConnectionLifetime(t *testing.T) {
	if storeConnMaxLifetime <= 0 {
		t.Fatalf("storeConnMaxLifetime = %v, want a positive bound so an idle cached connection is retired", storeConnMaxLifetime)
	}
	if storeConnMaxLifetime > time.Hour {
		t.Fatalf("storeConnMaxLifetime = %v, want at most an hour so a weeks-old dashboard revalidates its handles", storeConnMaxLifetime)
	}
	dir := t.TempDir()
	crushDB(t, dir, map[string][3]int64{"s1": {10, 20, 1789581724}})
	db, err := openReadOnly(filepath.Join(dir, ".crush", "crush.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if db.Stats().MaxOpenConnections != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1", db.Stats().MaxOpenConnections)
	}
}
