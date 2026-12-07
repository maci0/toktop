// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The renderer's image is cols by rows cells at a scale, so an unbounded
// scale or dimension multiplies straight into the Pillow allocation: a
// capture rendered at scale 100000 asks for terabytes instead of a usage
// error. The bounds refuse that shape before any image is built, and the
// measured geometry of an over-wide capture is refused the same way.
func TestScreenshotRefusesUnboundedGeometry(t *testing.T) {
	py := screenshotPython(t)
	dir := t.TempDir()
	capture := filepath.Join(dir, "cap.txt")
	if err := os.WriteFile(capture, []byte("hello\n"), 0o600); err != nil {
		t.Fatalf("write capture: %v", err)
	}
	out := filepath.Join(dir, "out.png")
	script := filepath.Join(moduleRoot, "scripts", "screenshot.py")
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"scale", []string{capture, out, "100000"}},
		{"cols", []string{capture, out, "2", "99999"}},
		{"rows", []string{capture, out, "2", "0", "99999"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := exec.Command(py, append([]string{script}, tc.args...)...).CombinedOutput()
			if err == nil {
				t.Fatalf("render succeeded, want a usage refusal:\n%s", got)
			}
			if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 2 {
				t.Fatalf("exit = %v, want 2:\n%s", err, got)
			}
		})
	}
}
