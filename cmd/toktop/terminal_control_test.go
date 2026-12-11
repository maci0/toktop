// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
)

// Text-mode usage errors splice argv unquoted (the flag package's
// "flag provided but not defined: --x" carries the bare token), so the
// reportError text branch and the direct-print subcommand paths must strip
// terminal controls at the print. JSON mode stays verbatim: the encoder
// escapes controls and a pipe consumer reads the field as data.
func TestTextUsageErrorsStripTerminalControl(t *testing.T) {
	const osc = "\x1b]52;c;ZXZpbA==\x07"
	got := captureStderr(t, func() {
		reportError("text", "usage", "flag provided but not defined: --bogus"+osc+"rest", "see help")
	})
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("reportError text = %q, must not carry terminal controls", got)
	}
	if !strings.Contains(got, "--bogusrest") {
		t.Fatalf("reportError text = %q, want the stripped token readable", got)
	}
	got = captureStderr(t, func() {
		reportError("json", "usage", "flag provided but not defined: --bogus"+osc, "")
	})
	if strings.Contains(got, "\x1b") {
		t.Fatalf("reportError json = %q, must not carry a raw ESC", got)
	}
	if !strings.Contains(got, `\u001b`) {
		t.Fatalf("reportError json = %q, want the control escaped verbatim", got)
	}
	var code int
	got = captureStderr(t, func() {
		code = runMainArgs(t, []string{"-o", "text", "--bogus" + osc + "rest", "--once"})
	})
	if code != exitUsage {
		t.Fatalf("top-level unknown flag code = %d, want %d (stderr %q)", code, exitUsage, got)
	}
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("top-level unknown flag stderr = %q, must not carry terminal controls", got)
	}
	got = captureStderr(t, func() {
		code = runVersionMode(nil, []string{"--bogus" + osc + "rest"}, "text")
	})
	if code != exitUsage {
		t.Fatalf("version unknown flag code = %d, want %d (stderr %q)", code, exitUsage, got)
	}
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("version unknown flag stderr = %q, must not carry terminal controls", got)
	}
}
