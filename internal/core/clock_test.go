// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"testing"
	"time"
)

// Clock is the one instant source every seeded run installs its timeline
// through: the wall clock in production, a fixed or stepped func in a
// replay. Its contract is small and load-bearing -- Now returns exactly
// the installed func's reading, Set(nil) restores the wall clock (the
// cleanup every SetNow test in the tree relies on), and Now calls the
// func outside the lock so a clock that re-enters its own holder does
// not deadlock. A regression in any leg silently stamps a whole replay
// on the wrong timeline, which no downstream duration check would see.
func TestClockInstallsAndRestores(t *testing.T) {
	c := NewClock()
	base := time.Unix(1_700_000_000, 0).UTC()
	c.Set(func() time.Time { return base })
	if got := c.Now(); !got.Equal(base) {
		t.Fatalf("Now() after Set(fixed) = %v, want %v", got, base)
	}
	// Set(nil) restores the wall clock: the result must be at or after
	// the instant just before the call and not the fixed stamp.
	before := time.Now()
	c.Set(nil)
	got := c.Now()
	if got.Before(before) || got.Equal(base) {
		t.Fatalf("Now() after Set(nil) = %v, want wall clock at or after %v", got, before)
	}
	// A fresh clock agrees with the wall clock it was built on.
	if got := NewClock().Now(); got.Before(before) {
		t.Fatalf("NewClock().Now() = %v, before %v", got, before)
	}
}

// A caller-supplied clock may re-enter the holder (Clock's doc: reads copy
// the func under the lock and call it outside). If Now held the read lock
// across the call, a func that Sets a new clock would block forever on
// the write lock; run it under a bound so a deadlock fails instead of
// hanging the suite.
func TestClockNowCallsOutsideTheLock(t *testing.T) {
	c := NewClock()
	c.Set(func() time.Time {
		c.Set(func() time.Time { return time.Unix(1_700_000_000, 0).UTC() })
		return time.Unix(1_700_000_100, 0).UTC()
	})
	done := make(chan time.Time, 1)
	go func() { done <- c.Now() }()
	select {
	case got := <-done:
		if want := time.Unix(1_700_000_100, 0).UTC(); !got.Equal(want) {
			t.Fatalf("re-entrant Now() = %v, want the outer reading %v", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Now() deadlocked on a re-entrant clock func")
	}
	if got := c.Now(); !got.Equal(time.Unix(1_700_000_000, 0).UTC()) {
		t.Fatalf("Now() after the re-entrant Set = %v, want the installed instant", got)
	}
}
