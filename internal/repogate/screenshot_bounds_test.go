// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
		want string
	}{
		{"scale over cap", []string{capture, out, "100000"}, "scale must be <="},
		{"cols over cap", []string{capture, out, "2", "99999"}, "cols must be <="},
		{"rows over cap", []string{capture, out, "2", "0", "99999"}, "rows must be <="},
		// The low side of the same bounds: scale 0 would draw a
		// zero-size font/image silently instead of refusing, and a
		// negative cols is an unknown option, not a geometry.
		{"scale zero", []string{capture, out, "0"}, "scale must be >= 1"},
		{"scale negative", []string{capture, out, "-1"}, "-1"},
		{"cols negative", []string{capture, out, "2", "-1"}, "-1"},
		// A non-integer names the argument it failed on; a bare exit 2
		// would also pass if the wrong argument were blamed.
		{"scale not integer", []string{capture, out, "notanint"}, "scale must be an integer"},
		{"cols not integer", []string{capture, out, "2", "notanint"}, "cols must be an integer"},
		{"rows not integer", []string{capture, out, "2", "0", "notanint"}, "rows must be an integer"},
		// Help must not swallow a bogus flag after it, and an extra
		// positional must be refused rather than ignored.
		{"help with bogus flag", []string{"--help", "--bogus"}, "unknown option '--bogus'"},
		{"extra argument", []string{capture, out, "2", "0", "0", "extra"}, "unexpected argument 'extra'"},
		{"missing arguments", []string{capture}, "Usage:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := exec.Command(py, append([]string{script}, tc.args...)...).CombinedOutput()
			if err == nil {
				t.Fatalf("render succeeded, want a usage refusal:\n%s", got)
			}
			if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 2 {
				t.Fatalf("exit = %v, want 2:\n%s", err, got)
			}
			if tc.want != "" && !strings.Contains(string(got), tc.want) {
				t.Fatalf("output = %s, want it to name %q", got, tc.want)
			}
		})
	}
}
