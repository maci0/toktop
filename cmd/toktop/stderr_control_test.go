// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"
)

// Runtime error lines on stderr carry the same risk as usage errors: an
// attach failure wraps an SSH peer's error text, and an ingest or
// shutdown error can name a peer address, so the direct Fprintf sinks in
// main.go sanitize at the print like reportError's text branch does.
type errString string

func (e errString) Error() string { return string(e) }

func TestRuntimeStderrStripsTerminalControl(t *testing.T) {
	const osc = "\x1b]52;c;ZXZpbA==\x07"
	err := errString("boom" + osc + "rest\nFAKE LINE")
	got := captureStderr(t, func() {
		if code := outputStatus(err); code != 1 {
			t.Fatalf("outputStatus = %d, want 1", code)
		}
	})
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("outputStatus stderr = %q, must not carry terminal controls", got)
	}
	if !strings.Contains(got, "boomrest") {
		t.Fatalf("outputStatus stderr = %q, want the stripped error readable", got)
	}
}
