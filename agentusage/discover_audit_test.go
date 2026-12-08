// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"errors"
	"strings"
	"testing"
)

// A process table that cannot be read returned nil, indistinguishable from
// a host with no agents running, on every poll for the life of the run. The
// failure now latches one audit line per outage and clears on the next read
// that lands, the way the store-read and walk latches do.
func TestDiscoverFailureIsReportedOnceAndClearsOnSuccess(t *testing.T) {
	discoverFailures.Range(func(k, _ any) bool {
		discoverFailures.Delete(k)
		return true
	})
	t.Cleanup(func() {
		discoverFailures.Range(func(k, _ any) bool {
			discoverFailures.Delete(k)
			return true
		})
	})
	lines := captureAudit(t)
	err := errors.New("open /proc: no such file or directory")
	for range 3 {
		auditDiscoverFailure(err)
	}
	if got := strings.Count(lines.String(), "process table unreadable"); got != 1 {
		t.Errorf("%d audit lines for 3 failed reads, want 1 latched:\n%s", got, lines.String())
	}
	noteDiscoverOK()
	if got := strings.Count(lines.String(), "process table readable again"); got != 1 {
		t.Errorf("%d recovery lines, want 1:\n%s", got, lines.String())
	}
	auditDiscoverFailure(err)
	if got := strings.Count(lines.String(), "process table unreadable"); got != 2 {
		t.Errorf("%d audit lines after recovery+refail, want 2:\n%s", got, lines.String())
	}
}
