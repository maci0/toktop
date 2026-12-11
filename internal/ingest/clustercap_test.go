// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ingest

import (
	"strings"
	"testing"

	"github.com/rivo/uniseg"
)

// overClusterCap must agree with the full cluster count at every cap the
// endpoint checks, including multi-codepoint clusters (flags, ZWJ
// sequences) whose byte length says nothing about their cluster count.
func TestOverClusterCap(t *testing.T) {
	cases := []string{
		"",
		"a",
		strings.Repeat("a", 128),
		strings.Repeat("a", 129),
		strings.Repeat("\U0001F1E9\U0001F1EA", 129), // flags: 2 code points, 1 cluster each
		strings.Repeat("e\u0301", 129),              // combining marks
		strings.Repeat("\U0001F468\u200D\U0001F469\u200D\U0001F467", 129),
	}
	for _, s := range cases {
		for _, cap := range []int{0, 1, 64, 128} {
			want := uniseg.GraphemeClusterCount(s) > cap
			if got := overClusterCap(s, cap); got != want {
				t.Errorf("overClusterCap(len=%d bytes, cap=%d) = %v, want %v", len(s), cap, got, want)
			}
		}
	}
}
