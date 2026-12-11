// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

// TERM=dumb cannot paint the drawn frame (no color, no cursor addressing),
// and the box/braille glyphs that frame spends on charts read as noise or
// nothing through the assistive tech that setting usually rides with
// (WCAG 1.1.1). A text run there defaults to the linear report; an explicit
// --plain=false opts out, and JSON replaces the report either way.
func TestTermDumbDefaultsToPlainTextReport(t *testing.T) {
	runOncePlain := func(t *testing.T, args ...string) string {
		t.Helper()
		// runMain writes to os.Stdout; redirect it like captureStderr does,
		// draining concurrently so a full frame cannot wedge the pipe.
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		old := os.Stdout
		os.Stdout = w
		out := make(chan string, 1)
		go func() {
			b, _ := io.ReadAll(r)
			out <- string(b)
		}()
		code := 0
		// Stderr carries the startup lines; capture it so the test stays quiet.
		_ = captureStderr(t, func() { code = runMainArgs(t, args) })
		os.Stdout = old
		w.Close()
		got := <-out
		r.Close()
		if code != 0 {
			t.Fatalf("code = %d, want 0 (stdout %q)", code, got[:min(len(got), 120)])
		}
		return got
	}

	t.Run("dumb defaults to plain", func(t *testing.T) {
		t.Setenv("TERM", "dumb")
		got := runOncePlain(t, "--demo", "--once", "-o", "text")
		if !strings.Contains(got, "engines up") || strings.Contains(got, "┌") || strings.Contains(got, "│") {
			t.Fatalf("TERM=dumb text run is not the linear report:\n%.400s", got)
		}
	})

	t.Run("explicit plain=false opts out", func(t *testing.T) {
		t.Setenv("TERM", "dumb")
		got := runOncePlain(t, "--demo", "--once", "-o", "text", "--plain=false")
		if !strings.Contains(got, "│") {
			t.Fatalf("--plain=false on TERM=dumb lost the drawn frame:\n%.400s", got)
		}
	})

	// ASCII trims only, like every other config reader (frameEnv, the log
	// level, the env paths): a Unicode space around "dumb" is not the
	// terminal word, and strings.TrimSpace would have forgiven it into
	// the plain report while every sibling reader refused the padding.
	t.Run("unicode-padded dumb does not select plain", func(t *testing.T) {
		t.Setenv("TERM", "\u2003dumb")
		got := runOncePlain(t, "--demo", "--once", "-o", "text")
		if !strings.Contains(got, "│") {
			t.Fatalf("TERM with U+2003 padding selected plain:\n%.400s", got)
		}
	})

	t.Run("dumb keeps json", func(t *testing.T) {
		t.Setenv("TERM", "dumb")
		got := runOncePlain(t, "--demo", "--once", "-o", "json")
		if !strings.HasPrefix(strings.TrimSpace(got), "{") {
			t.Fatalf("TERM=dumb json run is not JSON:\n%.400s", got)
		}
	})

}
