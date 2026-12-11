// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package selfreload

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A panic in onChange must be audited and end the loop, not crash the
// process: Watch runs on its own goroutine from main, so an unrecovered
// panic here takes the dashboard down with it and leaves no audit line
// naming the loop that died.
func TestWatchRecoversOnChangePanic(t *testing.T) {
	rec := captureAudit(t)
	dir := t.TempDir()
	exe := filepath.Join(dir, "toktop")
	writeExe(t, exe, "v1")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		Watch(ctx, exe, 5*time.Millisecond, func() { panic("boom-onchange") })
	}()

	// Let the first sight set the baseline, then replace the image so the
	// panicking onChange fires.
	time.Sleep(30 * time.Millisecond)
	writeExe(t, exe, "v2-different-size")

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not return after the onChange panic")
	}

	var panicked bool
	for _, l := range rec.snapshot() {
		if strings.Contains(l, "hot reload watcher panic") && strings.Contains(l, "boom-onchange") {
			panicked = true
		}
	}
	if !panicked {
		t.Fatalf("no panic audit line; lines: %v", rec.snapshot())
	}
}
