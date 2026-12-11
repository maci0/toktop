// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzSplitASCIIWS drives the ASCII-only split behind the ps and /proc
// scans (procs_darwin, the remote proc scan). Its one job is to not tear a
// field at a Unicode space: a path or argument holding U+00A0 or U+3000 is
// one field here even though strings.Fields would cut it, and the fragment
// left behind is what a matcher then reads as a different process. The
// oracle is a strings.FieldsFunc over ' '/'\t' alone, which is the
// definition the byte loop implements, plus the no-tear property a caller
// actually relies on: no field carries ' ' or '\t', joining the fields with
// one space loses nothing but the separator runs, and no Unicode space
// alone can produce a split. Raw bytes arrive as a string the way
// procText hands them over, ill-formed included, so the joining identity
// is checked on the raw string rather than on any cleaned form.
func FuzzSplitASCIIWS(f *testing.F) {
	for _, seed := range []string{
		"",
		"   ",
		"\t \t",
		"one",
		"  one  two\tthree  ",
		"/opt/My\u00a0Agents/ollama --flag",
		"/opt/My\u3000Agents/ollama\t--flag",
		"\u00a0\u3000",
		"a\vb\fc\rd\ne",
		"a\x00b c\x00d",
		"\xff\xfe pid cmd",
		"pid\xc3 cmd",
		strings.Repeat("x", 500) + " " + strings.Repeat("\u00a0", 50),
		strings.Repeat(" ", 200) + "tail",
	} {
		f.Add(seed)
	}
	f.Add(string([]byte{0xff, ' ', 0xfe, '\t', 'a'}))

	f.Fuzz(func(t *testing.T, s string) {
		got := SplitASCIIWS(s)

		want := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' })
		if !slices.Equal(got, want) {
			t.Fatalf("SplitASCIIWS(%q) = %q, want the ASCII-only split %q", s, got, want)
		}
		if again := SplitASCIIWS(s); !slices.Equal(got, again) {
			t.Fatalf("SplitASCIIWS(%q) is not deterministic: %q then %q", s, got, again)
		}

		for i, field := range got {
			if field == "" {
				t.Fatalf("SplitASCIIWS(%q) field %d is empty", s, i)
			}
			if strings.ContainsAny(field, " \t") {
				t.Fatalf("SplitASCIIWS(%q) field %d = %q still carries a separator", s, i, field)
			}
		}
		// Joining the fields with single spaces is the input with its
		// separator runs collapsed: only ' ' and '\t' may differ. A field
		// torn at a Unicode space would still pass the oracle above only
		// if the oracle tore the same way, so pair it with this check on
		// the raw bytes: everything that is not a separator survives.
		joined := strings.Join(got, " ")
		strip := func(x string) string {
			return strings.Map(func(r rune) rune {
				if r == ' ' || r == '\t' {
					return -1
				}
				return r
			}, x)
		}
		if !utf8.ValidString(s) {
			// Map over an ill-formed string yields U+FFFD per bad byte on
			// both sides, so the comparison still holds; keep it simple
			// and exact instead: non-separator bytes are bytes.
			nonSep := func(x string) string {
				var b strings.Builder
				for i := 0; i < len(x); i++ {
					if x[i] != ' ' && x[i] != '\t' {
						b.WriteByte(x[i])
					}
				}
				return b.String()
			}
			if nonSep(joined) != nonSep(s) {
				t.Fatalf("SplitASCIIWS(%q) = %q lost or invented non-separator bytes", s, got)
			}
		} else if strip(joined) != strip(s) {
			t.Fatalf("SplitASCIIWS(%q) = %q lost or invented non-separator text", s, got)
		}
		// No Unicode space is a separator: a string of them is one field,
		// and the same string beside an ASCII separator splits only there.
		for _, r := range []rune{'\u00a0', '\u2000', '\u2003', '\u202f', '\u3000'} {
			if one := SplitASCIIWS(string(r)); len(one) != 1 || one[0] != string(r) {
				t.Fatalf("SplitASCIIWS(%q) = %q, want the %U run kept whole", string(r), one, r)
			}
			if two := SplitASCIIWS("a" + string(r) + "b c"); len(two) != 2 || two[0] != "a"+string(r)+"b" {
				t.Fatalf("SplitASCIIWS tore at %U: %q", r, SplitASCIIWS("a"+string(r)+"b c"))
			}
		}
	})
}
