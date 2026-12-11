// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

// SplitASCIIWS splits s on runs of ASCII space and tab only, dropping the
// empty words padding produces. strings.Fields is the wrong split for a
// line a ps(1) listing wrote: it also splits on every rune Unicode calls a
// space (U+00A0, U+3000, ...), and an executable path or argument may
// legally contain one, which the split would tear at the Unicode space and
// leave a fragment no matcher reads.
func SplitASCIIWS(s string) []string {
	var out []string
	start := -1
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}
