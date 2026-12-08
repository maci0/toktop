// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows

package remote

import (
	"strings"
	"testing"
)

// FuzzShellWord pins the quoting restoreCommand builds for the operator:
// the hint is pasted into a shell, so a $HOME or XDG_CONFIG_HOME naming a
// directory with a quote, a $(), backticks or a newline must arrive as one
// shell word naming exactly that path, never as extra commands. POSIX reads
// a single-quoted word literally except that it cannot contain a quote, so
// the escaping is only sound if no character outside a quoted span leaks:
// every quote in the result is either a delimiter or half of the close-and-
// reopen sequence, and removing every quoted span leaves one shell word.
func FuzzShellWord(f *testing.F) {
	for _, seed := range []string{
		"/home/a b/known_hosts.old",
		"/home/o'brien/known_hosts",
		"/home/$(touch pwned)/known_hosts",
		"/home/`id`/known_hosts",
		"/home/a\"b/known_hosts",
		"/home/a'b'c/known_hosts",
		"/home/'; rm -rf ~; echo '/known_hosts",
		"/home/a\nb/known_hosts",
		"/home/\\a/known_hosts",
		"/home/${IFS}x/known_hosts",
		"",
		"'",
		"''",
		"/home/é/known_hosts",
		"/home/\x00x/known_hosts",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, p string) {
		got := shellWord(p)
		if !strings.HasPrefix(got, "'") || !strings.HasSuffix(got, "'") {
			t.Fatalf("shellWord(%q) = %q is not one single-quoted word", p, got)
		}
		// Decode the word the way POSIX does: inside single quotes every
		// byte is literal; '\'' is a quote that ends, escapes and reopens.
		// The decoded word must be the input itself, which is the whole
		// contract - a path that decodes to something else is a different
		// file (or a command) than the one named.
		if dec, ok := decodePOSIXWord(got); !ok || dec != p {
			t.Fatalf("shellWord(%q) = %q decodes to %q (ok=%v), want the input", p, got, dec, ok)
		}
		// The command carrying both paths must be exactly "cp <word> <word>",
		// so no byte of a path can become a second command between the two
		// words.
		if cmd := restoreCommand(p, p); cmd != "cp "+got+" "+got {
			t.Fatalf("restoreCommand(%q,%q) = %q, want cp of two shellWords", p, p, cmd)
		}
	})
}

// decodePOSIXWord reads one POSIX single-quoted shell word: a literal run
// inside quotes, then close-escape-reopen segments for each embedded
// quote. It reports false when the input is not exactly one such word.
func decodePOSIXWord(w string) (string, bool) {
	if len(w) < 2 || w[0] != '\'' {
		return "", false
	}
	var b strings.Builder
	for i := 1; i < len(w); {
		c := w[i]
		if c != '\'' {
			b.WriteByte(c)
			i++
			continue
		}
		// A quote in the middle is only sound as the close-and-reopen
		// sequence '\'' carrying one literal quote.
		if i+3 < len(w) && w[i+1] == '\\' && w[i+2] == '\'' && w[i+3] == '\'' {
			b.WriteByte('\'')
			i += 4
			continue
		}
		// Otherwise it is the closing delimiter and must end the word.
		if i != len(w)-1 {
			return "", false
		}
		return b.String(), true
	}
	return "", false
}
