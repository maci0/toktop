// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build linux

package agentusage

import (
	"strings"
	"testing"
)

// TestDshHostLineMatchesDshHosts pins the Linux twin of dshHosts: the /proc
// walk never splits the command line, so it asks dshHostLine whether any
// NUL-separated word is exactly "web". dshHosts is pinned in gap_test.go and
// the fuzz corpus proves the split spelling; this spelling had no test, so
// a regression here (a prefix match, a case fold, a missed trailing word)
// would silently stop or start reporting every dsh project on Linux while
// the suite stayed green. Both spellings must answer alike on every line.
func TestDshHostLineMatchesDshHosts(t *testing.T) {
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"server", "bun\x00dsh\x00web\x00", true},
		{"no trailing nul", "bun\x00dsh\x00web", true},
		{"web first", "web\x00dsh\x00", true},
		{"web only", "web", true},
		{"empty", "", false},
		{"no web", "bun\x00dsh\x00", false},
		{"web as prefix", "bun\x00dsh\x00website\x00", false},
		{"web as suffix", "bun\x00dsh\x00--web\x00", false},
		{"web wrong case", "bun\x00dsh\x00WEB\x00", false},
		{"web inside word", "bun\x00dsh\x00awebb\x00", false},
		{"empty words around web", "\x00web\x00\x00", true},
	}
	for _, tc := range cases {
		if got := dshHostLine(tc.line); got != tc.want {
			t.Errorf("%s: dshHostLine(%q) = %v, want %v", tc.name, tc.line, got, tc.want)
		}
		argv := strings.Split(strings.TrimRight(tc.line, "\x00"), "\x00")
		if tc.line == "" {
			argv = nil
		}
		if got := dshHosts(argv); got != tc.want {
			t.Errorf("%s: dshHosts(%q) = %v, want %v (spellings must agree)", tc.name, argv, got, tc.want)
		}
	}
}
