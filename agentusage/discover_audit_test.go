// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func countDiscoverFailures() int {
	n := 0
	discoverFailures.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}

// A process table that keeps failing with a new error text each time must
// not grow the latch table one entry per text for the life of the process:
// noteDiscoverOK only clears it on a read that lands, which a failing table
// never produces. The bound drops the oldest latches past the cap, and an
// evicted failure reports again on its next read.
func TestDiscoverFailureLatchIsBounded(t *testing.T) {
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
	oldest := errors.New("process table outage 0")
	auditDiscoverFailure(oldest)
	for i := 1; i <= maxDiscoverFailures+16; i++ {
		auditDiscoverFailure(fmt.Errorf("process table outage %d", i))
	}
	if got := countDiscoverFailures(); got > maxDiscoverFailures {
		t.Errorf("%d latches held, over the %d cap", got, maxDiscoverFailures)
	}
	if _, ok := discoverFailures.Load(fmt.Sprintf("process table outage %d", maxDiscoverFailures+16)); !ok {
		t.Error("the newest latch was evicted instead of the oldest")
	}
	before := strings.Count(lines.String(), "process table unreadable")
	auditDiscoverFailure(oldest)
	if got := strings.Count(lines.String(), "process table unreadable"); got <= before {
		t.Errorf("evicted latch stayed silent on its next failure: %d lines before and after", before)
	}
}

// Latching missing from concurrent polls must not duplicate the report or
// exceed the bound by racing past it.
func TestDiscoverFailureConcurrentLatch(t *testing.T) {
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
	var wg sync.WaitGroup
	for i := range 300 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			auditDiscoverFailure(fmt.Errorf("concurrent outage %d", i%64))
		}(i)
	}
	wg.Wait()
	if got := countDiscoverFailures(); got > maxDiscoverFailures {
		t.Errorf("%d latches held under concurrency, over the %d cap", got, maxDiscoverFailures)
	}
}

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
