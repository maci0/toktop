// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import "strings"

// parseLsofCwd pulls the working directory out of lsof -Fn output (one field
// per line; the name field carries an "n" prefix), or "" when there is none.
// Kept beside parseLsofPeers rather than in discover_darwin.go so the parse
// is pinned by tests on every platform CI runs, not only on macOS where
// cwdOf is the sole caller.
//
// A trailing '\r' is stripped with the line ending: lsof's own output ends
// '\n', but a CRLF-wrapped capture would otherwise leave the carriage return
// in Dir, and dirKey would compare ".../proj\r" against the transcript's
// ".../proj" as a different directory, so the session silently vanished.
// Mirrors the '\r' strip parseVitals and consumeZstd already apply to their
// line splits.
func parseLsofCwd(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if path, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "n"); ok && len(path) > 0 {
			return path
		}
	}
	return ""
}
