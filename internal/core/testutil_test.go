package core

import (
	"runtime/debug"
	"testing"
)

// skipIfInstrumentedAllocBudget skips an allocation-budget test when the test
// binary was built with an instrumented allocator (-race, -asan or -msan).
// testing.AllocsPerRun counts allocations through the runtime's allocator, and
// an instrumented build intercepts that allocator: the count then reads the
// sanitizer's bookkeeping, not the code path's. TestStaticFrameAllocBudget
// measures 3805 objects/frame under -asan against a 1420 budget that holds at
// 1328 uninstrumented, and TestRedactAnyUserHomeCopiesOnceForAMatch measures 6
// against a budget of 4. Asserting either number there fails for the
// instrumentation, not the code; skipping with the reason named keeps the
// shipped-mode budget the only verdict. The zero-allocation cases
// (TestSpacesDoesNotAllocateWithinTheTable and kin) pass under -asan and are
// not routed here: only a positive budget reads a number the allocator moves.
//
// This lives beside the core tests it serves; the ui, procs and sysmon budget
// tests carry the same check against their own package's binary, reading the
// same BuildInfo settings, so no production file imports testing and no
// _test.go helper is expected to be visible across packages (it is not).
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
