// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package sysmon

import (
	"math"
	"testing"
	"time"
)

func TestDurationFromTicksMsSaturates(t *testing.T) {
	if got := durationFromTicksMs(0); got != 0 {
		t.Errorf("durationFromTicksMs(0) = %v, want 0", got)
	}
	if got, want := durationFromTicksMs(1500), 1500*time.Millisecond; got != want {
		t.Errorf("durationFromTicksMs(1500) = %v, want %v", got, want)
	}
	// Past MaxInt64 nanoseconds the plain product wraps negative; a tick
	// count near MaxUint64 must saturate, not render a negative uptime.
	if got := durationFromTicksMs(math.MaxUint64); got != time.Duration(math.MaxInt64) {
		t.Errorf("durationFromTicksMs(MaxUint64) = %v, want MaxInt64", got)
	}
	const maxMs = uint64(math.MaxInt64 / int64(time.Millisecond))
	if got := durationFromTicksMs(maxMs + 1); got != time.Duration(math.MaxInt64) {
		t.Errorf("durationFromTicksMs(maxMs+1) = %v, want MaxInt64", got)
	}
	if got := durationFromTicksMs(maxMs - 1); !(got > 0 && got < time.Duration(math.MaxInt64)) {
		t.Errorf("durationFromTicksMs(maxMs-1) = %v, want a large positive duration", got)
	}
}
