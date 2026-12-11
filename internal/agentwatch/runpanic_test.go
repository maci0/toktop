// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentwatch

import (
	"context"
	"strings"
	"testing"

	"github.com/maci0/toktop/agentusage"
)

// A panic in a discovery pass must be audited and returned, not crash the
// process: Run runs on its own goroutine from main, so an unrecovered
// panic takes the dashboard down with only a runtime trace under the
// alt screen, and stopAll never runs to close the trackers.
func TestRunRecoversDiscoveryPanic(t *testing.T) {
	logs := captureAudit(t)
	w := New(&recorder{}, nil)
	w.listAgents = func() []agentusage.Process { panic("boom-discover") }

	err := w.Run(context.Background())
	if err == nil || !strings.Contains(err.Error(), "boom-discover") {
		t.Fatalf("Run error = %v, want the panic returned", err)
	}
	found := false
	for _, l := range logs.snapshot() {
		if strings.Contains(l, "agent watcher panic") && strings.Contains(l, "boom-discover") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no panic audit line; lines: %v", logs.snapshot())
	}
}
