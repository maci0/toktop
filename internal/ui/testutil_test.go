// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import (
	"runtime/debug"
	"testing"
)

// skipIfInstrumentedAllocBudget mirrors core's testutil helper: an
// allocation budget asserts a count through the runtime allocator, and an
// instrumented build (-race/-asan/-msan) intercepts that allocator, so the
// number reads the sanitizer's bookkeeping. TestStaticFrameAllocBudget
// measures 3805 objects/frame under -asan against a 1420 budget holding at
// 1328 uninstrumented. Skipping with the mode named keeps the shipped-mode
// budget the only verdict; `make test-alloc` asserts it uninstrumented.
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
