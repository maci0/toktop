// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"bufio"
	"io"
	"strings"
	"testing"
)

func TestSkipUTF8BOM(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"{}", "{}"},
		{"\xef\xbb\xbf{}", "{}"},
		{"\xef\xbb\xbf", ""},
		{"\xef\xbb", "\xef\xbb"}, // short of a BOM: left for the decoder
		{"\xef\xbb\xbf\xef\xbb\xbf{}", "\xef\xbb\xbf{}"}, // one BOM only
	} {
		br := bufio.NewReader(strings.NewReader(tc.in))
		SkipUTF8BOM(br)
		rest, _ := io.ReadAll(br)
		got := rest
		if string(got) != tc.want {
			t.Errorf("SkipUTF8BOM(%q) left %q, want %q", tc.in, got, tc.want)
		}
	}
}
