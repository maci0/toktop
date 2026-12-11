// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

// FuzzFrameEnv drives frameEnv with arbitrary TOKTOP_COLUMNS / TOKTOP_LINES
// values. The value is whatever the operator's environment holds -- a shell
// export, a systemd unit, a container spec -- and an accepted one sizes the
// frame the whole terminal UI renders into, so a spelling the reader accepts
// must be the integer it names, inside the bound it was read under, and a
// refused one must name the variable and spell the bound: a silent fallback
// size is the failure validateOnceEnv exists to refuse loudly, and a size
// outside the bound is a frame no renderer was built for.
func FuzzFrameEnv(f *testing.F) {
	for _, seed := range []string{
		"", " ", "\t\n", "80", " 80 ", "+80", "-80", "0", "0079",
		"80.0", "1e3", "0x50", "1_0", "٨٠", "80x", "x80", "8 0",
		"99999999999999999999999", "-99999999999999999999999",
		"2147483647", "2147483648", "-2147483648",
		fmt.Sprint(frameColumnsMin), fmt.Sprint(frameColumnsMax),
		fmt.Sprint(frameColumnsMin - 1), fmt.Sprint(frameColumnsMax + 1),
		fmt.Sprint(frameLinesMin), fmt.Sprint(frameLinesMax),
		fmt.Sprint(frameLinesMin - 1), fmt.Sprint(frameLinesMax + 1),
		strings.Repeat("9", 5000), strings.Repeat(" ", 5000),
		"80\x00", "\x1b[80", "８０", "80\r\n", "\u200380",
	} {
		f.Add(seed, frameColumnsMin, frameColumnsMax)
	}
	// The bound pair is fuzzed too: the reader takes its window from the
	// caller, so a window that is empty, inverted or at an int extreme has
	// to refuse everything rather than admit a size outside it.
	for _, bounds := range [][2]int{
		{frameColumnsMin, frameColumnsMax},
		{frameLinesMin, frameLinesMax},
		{0, 0}, {1, 1}, {5, 4}, {-10, -5}, {0, 1},
		{1 << 62, 1<<62 + 1}, {-1 << 62, 1 << 62},
	} {
		f.Add("80", bounds[0], bounds[1])
		f.Add(fmt.Sprint(bounds[0]), bounds[0], bounds[1])
		f.Add(fmt.Sprint(bounds[1]), bounds[0], bounds[1])
		f.Add("", bounds[0], bounds[1])
	}

	const name = "TOKTOP_COLUMNS"
	f.Fuzz(func(t *testing.T, raw string, least, most int) {
		// Set by hand rather than t.Setenv: a fuzz target runs its body
		// many times in one process, and the restore has to land between
		// iterations in both the seed run and a real fuzzing run alike.
		// A value carrying a NUL byte cannot be an environment value at
		// all (Setenv refuses it, and execve's strings are NUL-terminated),
		// so such an input names no spelling frameEnv can be handed.
		old, hadOld := os.LookupEnv(name)
		defer func() {
			if hadOld {
				_ = os.Setenv(name, old)
			} else {
				_ = os.Unsetenv(name)
			}
		}()
		if err := os.Setenv(name, raw); err != nil {
			t.Skipf("environment cannot carry %q: %v", raw, err)
		}

		n, set, err := frameEnv(name, least, most)

		trimmed := core.TrimASCIIWS(raw)
		wantN, wantErr := strconv.Atoi(trimmed)
		wantSet := trimmed != "" && wantErr == nil && least <= wantN && wantN <= most

		if set != wantSet {
			t.Fatalf("frameEnv(%q, %d, %d) set=%v, want %v (atoi=%d err=%v)", raw, least, most, set, wantSet, wantN, wantErr)
		}
		if set {
			if err != nil {
				t.Fatalf("frameEnv(%q, %d, %d) accepted but returned err %v", raw, least, most, err)
			}
			// The pair assertion across the boundary this reader feeds: the
			// size it hands the frame is the integer the environment
			// spelled, inside the window it was read under -- never the
			// fallback clamped into shape.
			if n != wantN || n < least || n > most {
				t.Fatalf("frameEnv(%q, %d, %d) = %d, want the spelled %d inside the window", raw, least, most, n, wantN)
			}
			if again, againSet, againErr := frameEnv(name, least, most); again != n || againSet != set || (againErr == nil) != (err == nil) {
				t.Fatalf("frameEnv(%q, %d, %d) is not deterministic: (%d,%v,%v) then (%d,%v,%v)", raw, least, most, n, set, err, again, againSet, againErr)
			}
			return
		}
		if trimmed == "" {
			// Unset-or-empty is the default, spelled as no value and no
			// error: the sentinel the caller branches on.
			if n != 0 || err != nil {
				t.Fatalf("frameEnv(%q) = (%d, false, %v), want (0, false, nil) for the empty default", raw, n, err)
			}
			return
		}
		// A refusal carries no size and names the variable and the window,
		// which is all a capture sized by a typo'd export has to go on.
		if n != 0 {
			t.Fatalf("frameEnv(%q, %d, %d) refused but returned %d", raw, least, most, n)
		}
		if err == nil {
			t.Fatalf("frameEnv(%q, %d, %d) refused silently, want an error naming $%s", raw, least, most, name)
		}
		if msg := err.Error(); !strings.Contains(msg, "$"+name) ||
			!strings.Contains(msg, fmt.Sprint(least)) || !strings.Contains(msg, fmt.Sprint(most)) ||
			!strings.Contains(msg, strconv.Quote(trimmed)) {
			t.Fatalf("frameEnv(%q, %d, %d) error %q does not name the variable, the window and the value", raw, least, most, msg)
		}
	})
}
