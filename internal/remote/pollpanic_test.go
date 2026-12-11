// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"context"
	"strings"
	"testing"
)

// A Client with no conn must fail the poll as a latched, audited failure,
// not crash the process: openSession's parked NewSession dereferenced a
// nil *ssh.Client on its own goroutine, which no caller's recover can
// catch. Run polls on its own goroutine (attachRemote), so the crash
// took the dashboard down with only a runtime trace.
func TestPollWithoutConnFailsCleanly(t *testing.T) {
	logs := captureAudit(t)
	s := &Stats{Client: &Client{Target: Target{Host: "box"}, closed: make(chan struct{})}}
	s.poll(context.Background()) // must not panic out
	if s.err == "" {
		t.Fatal("failed poll recorded no reason")
	}
	if s.failedPolls != 1 {
		t.Fatalf("failedPolls = %d, want 1", s.failedPolls)
	}
	lines := linesWith(logs, "remote vitals poll failed")
	if len(lines) == 0 {
		t.Fatalf("no failure audit line; all: %q", logs.String())
	}
	if !strings.Contains(lines[0], "target=box") {
		t.Errorf("failure line does not name target: %q", lines[0])
	}
}
