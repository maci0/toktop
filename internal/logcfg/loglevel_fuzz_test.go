// Copyright (C) 2026 Marcel Wysocki
// SPDX-License-Identifier: MIT

package logcfg

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

// FuzzParseLogLevel drives the TOKTOP_LOG_LEVEL parser with arbitrary
// strings. The value is whatever the operator's environment holds -- a
// shell export, a systemd unit, a container spec -- and main refuses to
// start over one it cannot name, so an accepted spelling must be one of
// the four the audit floor knows, under the ASCII fold the doc comment
// promises, and a lookalike rune whose lowercase form is ASCII (U+212A
// for "k", U+017F for "s") must not be accepted as a level the operator
// did not name: silently widening or narrowing the audit floor is the
// failure this parser exists to refuse loudly instead.
func FuzzParseLogLevel(f *testing.F) {
	for _, seed := range []string{
		"", "info", "INFO", " debug ", "warn", "warning", "error",
		"trace", "inf", "warnings", "err", "debu\u017f", "warn\u212a",
		"\u212a", "in\u017fo", "\tinfo\n", "info\x00", "info\x1b[31m",
		"INFO ", " info", "warn ing", strings.Repeat("info ", 200),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		level, err := ParseLogLevel(s)
		again, err2 := ParseLogLevel(s)
		if again != level || (err2 == nil) != (err == nil) {
			t.Fatalf("ParseLogLevel(%q) is not deterministic: (%v,%v) then (%v,%v)", s, level, err, again, err2)
		}
		if err != nil {
			if !strings.Contains(err.Error(), LevelEnv) {
				t.Fatalf("ParseLogLevel(%q) error %q does not name $%s", s, err, LevelEnv)
			}
			return
		}
		switch level {
		case slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError:
		default:
			t.Fatalf("ParseLogLevel(%q) = %v, want one of debug/info/warn/error", s, level)
		}
		// An accepted spelling names exactly one level word under the ASCII
		// fold, and that word reads back to the same level.
		switch folded := foldLogLevelWord(s); folded {
		case "", "info", "debug", "warn", "warning", "error":
			back, backErr := ParseLogLevel(LogLevelName(level))
			if backErr != nil || back != level {
				t.Fatalf("ParseLogLevel(%q) = %v, which LogLevelName reads back as %v/%v", s, level, back, backErr)
			}
		default:
			t.Fatalf("ParseLogLevel(%q) accepted as %v, but its folded word is %q", s, level, folded)
		}
		// Nothing non-ASCII survives trimming on an acceptance: the accepted
		// words are ASCII literals and the fold is ASCII, so a rune whose
		// lowercase form is ASCII reaches no branch. Whitespace runes trim
		// away before the fold (U+2000 alone reads as the empty default),
		// so only the trimmed spelling is held to ASCII.
		for _, r := range strings.TrimSpace(s) {
			if r > 127 {
				t.Fatalf("ParseLogLevel(%q) accepted a non-ASCII spelling", s)
			}
		}
	})
}

// foldLogLevelWord is ParseLogLevel's fold spelled out for the harness, so
// the expectation does not come from the helper under test.
func foldLogLevelWord(s string) string {
	return core.FoldASCII(strings.TrimSpace(s))
}
