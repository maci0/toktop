// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"sync"
	"testing"
)

// Two concurrent probes for one engine must not downgrade the shape memo: a
// probe answering at shapeBoth stores after a probe answering at shapeLegacy
// raised the memo. rememberShape compared and stored in two steps, so the
// later Store won regardless of shape and every later wave paid the refused
// shapes again.
func TestRememberShapeConcurrentDoesNotDowngrade(t *testing.T) {
	base := "http://memo-race.example"
	forgetShape(base)
	t.Cleanup(func() { forgetShape(base) })

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() { rememberShape(base, shapeLegacy) })
		wg.Go(func() { rememberShape(base, shapeBoth) })
	}
	wg.Wait()

	if got, ok := memoShape(base); !ok || got != shapeLegacy {
		t.Fatalf("memo = %v,%v, want shapeLegacy,true", got, ok)
	}
}

// A refusal at the shape a probe started from must not discard a memo a
// concurrent probe raised past it in the meantime: that proof is the only
// thing keeping the next wave off the refused shapes.
func TestForgetShapeUpToKeepsRaisedMemo(t *testing.T) {
	base := "http://memo-forget.example"
	forgetShape(base)
	t.Cleanup(func() { forgetShape(base) })

	rememberShape(base, shapeReasoning)
	forgetShapeUpTo(base, shapeLegacy)
	if got, ok := memoShape(base); !ok || got != shapeReasoning {
		t.Fatalf("memo = %v,%v, want shapeReasoning,true", got, ok)
	}

	forgetShapeUpTo(base, shapeReasoning)
	if _, ok := memoShape(base); ok {
		t.Fatal("memo survived a refusal at its own shape")
	}
}
