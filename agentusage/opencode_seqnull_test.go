// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build sqlite

package agentusage

import (
	"path/filepath"
	"testing"
	"time"
)

// A sequenced store whose event.seq holds a NULL (the sessionsTx probe
// checks the column exists, not that rows obey it) must not fail the
// retries read, and with it every bounded poll, for as long as the row
// stands. The NULL-seq failed event is dropped; the well-formed one
// beside it still reads.
func TestOpenCodeV2NullEventSeqDoesNotBreakRetries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	execSQL(t, path, `CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT, fork_session_id TEXT, time_created INTEGER)`)
	execSQL(t, path, testSessionMessageSchema)
	execSQL(t, path, `CREATE TABLE event (id TEXT PRIMARY KEY, aggregate_id TEXT, seq INTEGER, type TEXT, created INTEGER, data TEXT)`)
	start := time.Now().Add(-time.Second).Truncate(time.Millisecond)
	at := start.Add(500 * time.Millisecond).UnixMilli()
	execSQL(t, path, `INSERT INTO session_v2 VALUES ('s', '/work', NULL, ?)`, start.UnixMilli())
	execSQL(t, path, `INSERT INTO session_message VALUES ('m', 's', 'assistant', ?, '{"tokens":{"input":10,"output":5}}')`, at)
	execSQL(t, path, `INSERT INTO event VALUES ('bad', 's', NULL, 'session.step.failed.1', 0, '{"assistantMessageID":"m","tokens":{"output":7,"input":3}}')`)
	execSQL(t, path, `INSERT INTO event VALUES ('good', 's', 9, 'session.step.failed.1', 0, '{"assistantMessageID":"m","tokens":{"output":11,"input":4}}')`)
	defer forgetStoreRead("opencode auxiliary", path)
	snap, ok := (openCodeUntimedSource{path: path, since: start}).sessions([]string{"/work"}, start)
	if !ok {
		t.Fatal("bounded auxiliary read failed with a NULL-seq event present")
	}
	retries := snap[path+"\x00retry"]
	if got := retries["s\x009"]; got.output != 11 || got.input != 4 {
		t.Fatalf("well-formed retry = %+v, want output 11 input 4 (retries %+v)", got, retries)
	}
	if len(retries) != 1 {
		t.Fatalf("%d retries read, want the 1 well-formed one: %+v", len(retries), retries)
	}
}
