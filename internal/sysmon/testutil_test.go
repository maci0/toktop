//go:build linux

// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package sysmon

import (
	"runtime/debug"
	"testing"
)

// skipIfInstrumentedAllocBudget mirrors core's testutil helper: an
// allocation comparison asserts counts through the runtime allocator, and an
// instrumented build (-race/-asan/-msan) intercepts that allocator, so the
// numbers read the sanitizer's bookkeeping. Skipping with the mode named
// keeps the shipped-mode comparison the only verdict.
func skipIfInstrumentedAllocBudget(t *testing.T) {
	t.Helper()
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	for _, s := range bi.Settings {
		if s.Value != "true" {
			continue
		}
		switch s.Key {
		case "-race", "-asan", "-msan":
			t.Skipf("allocation budget reads the %s allocator, not the code path; assert it in the shipped (uninstrumented) build", s.Key)
		}
	}
}
