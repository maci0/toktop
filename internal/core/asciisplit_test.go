// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"slices"
	"testing"
)

func TestSplitASCIIWS(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"one", []string{"one"}},
		{"  one  two\tthree  ", []string{"one", "two", "three"}},
		// A Unicode space inside a word is not a separator: ps wrote ASCII
		// separators, and the text between them may carry one verbatim.
		{"/opt/My\u00a0Agents/ollama --flag", []string{"/opt/My\u00a0Agents/ollama", "--flag"}},
	}
	for _, c := range cases {
		if got := SplitASCIIWS(c.in); !slices.Equal(got, c.want) {
			t.Errorf("SplitASCIIWS(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
