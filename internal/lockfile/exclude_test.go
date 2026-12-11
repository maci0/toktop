// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package lockfile

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Under load — many acquirers, releases landing while waiters judge the lock
// stale — no two critical sections overlap. The release and the stale break
// both claim the name by renaming it aside (removeIfStillLockedTo /
// removeIfStale): a read-then-remove release deleted a breaker's fresh lock
// when the break landed between its token read and its remove, admitting a
// third holder beside the breaker. This drives that interleave at scale and
// asserts the exclusion the lock exists to provide.
//
// Stale is far beyond any section's hold (2ms) plus queueing: a lock naming
// this process's own pid answers holderAlive=false by design (it is the age
// rule's business), so a Stale shorter than a section's lifetime lets a
// waiter break a live holder's lock on age alone — exclusion is not
// guaranteed under a policy that licenses breaking live holders. The race
// this test pins (release vs break on a lock that is never legitimately
// stale) needs the age arm silent, not short.
func TestWithExcludesUnderConcurrentReleaseAndBreak(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "store.lock")
	policy := Policy{Wait: 10 * time.Second, Poll: time.Millisecond, Stale: time.Minute}

	var inSection, maxInSection atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Go(func() {
			_ = With(lock, "store", policy, Raw, func() error {
				n := inSection.Add(1)
				for {
					m := maxInSection.Load()
					if n <= m || maxInSection.CompareAndSwap(m, n) {
						break
					}
				}
				// Hold briefly so a peer judging staleness (the holder's
				// own release racing a break) overlaps the section.
				time.Sleep(2 * time.Millisecond)
				inSection.Add(-1)
				return nil
			})
		})
	}
	wg.Wait()
	if got := maxInSection.Load(); got != 1 {
		t.Fatalf("max concurrent holders = %d, want exactly 1 (two sections overlapped)", got)
	}
}
