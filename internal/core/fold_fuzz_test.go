package core

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzFoldPair drives FoldASCII and FoldCase over arbitrary strings. Both
// folds decide identity: FoldASCII reads /proc and sensor keys, FoldCase
// keys directories on case-insensitive volumes, so a fold that merges two
// spellings EqualFold keeps apart (or the reverse) makes a key satisfy a
// match its producer never wrote, or drops a directory outright. The table
// test pins named spellings; this throws every byte shape at the property
// the tables only sample: FoldCase renders two strings equal exactly when
// strings.EqualFold calls them equal.
func FuzzFoldPair(f *testing.F) {
	for _, seed := range []string{
		"",
		"localhost",
		"MODEL NAME",
		"Temperature",
		"Users/Foo",
		"gpu_utilization",
		"\u212aelvin", // Kelvin sign: ToLower makes it "k", FoldASCII must not
		"\u0130nput",  // U+0130: ToLower makes it "i" + U+0307, folds must not
		"\u0131",      // dotless i: its own orbit, apart from "i"
		"\u017fs",     // long s: folds with s and S
		"SS",
		"ss",
		"k",
		"K",
		"\u212a",
		"\u01c4\u01c5\u01c6", // titlecase digraph orbit
		"\u03a3\u03c3\u03c2", // sigma orbit: capital, small, final
		"\u00c9\u00e9",
		"caf\xe9", // Latin-1 byte, not valid UTF-8
		"\xff\xfe",
		"\xc3",
		"a\x80b",
		"\xed\xa0\x80", // surrogate bytes: ill-formed UTF-8
		"héllo wörld",
		"🚀 Rocket",
		strings.Repeat("AbC\xe9", 64),
	} {
		f.Add(seed, seed)
		f.Add(seed, "")
	}
	for _, pair := range [][2]string{
		{"K", "\u212a"},
		{"i", "\u0130"},
		{"ss", "\u017fS"},
		{"SS", "\u017fs"},
		{"\u03a3", "\u03c2"},
		{"k", "K"},
	} {
		f.Add(pair[0], pair[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		// FoldASCII is a byte fold: same length, ASCII A-Z lowered, every
		// other byte untouched, so a multi-byte rune (Kelvin included) and
		// an ill-formed byte pass through exactly as written.
		ascii := FoldASCII(a)
		if len(ascii) != len(a) {
			t.Fatalf("FoldASCII(%q) = %q, length changed", a, ascii)
		}
		for i := 0; i < len(a); i++ {
			want := a[i]
			if want >= 'A' && want <= 'Z' {
				want += 'a' - 'A'
			}
			if ascii[i] != want {
				t.Fatalf("FoldASCII(%q) byte %d = %#02x, want %#02x", a, i, ascii[i], want)
			}
		}
		if utf8.ValidString(a) && !utf8.ValidString(ascii) {
			t.Fatalf("FoldASCII(%q) = %q, want valid UTF-8 preserved", a, ascii)
		}
		if again := FoldASCII(ascii); again != ascii {
			t.Fatalf("FoldASCII is not idempotent: %q -> %q -> %q", a, ascii, again)
		}
		if again := FoldASCII(a); again != ascii {
			t.Fatalf("FoldASCII(%q) is not deterministic", a)
		}

		foldedA, foldedB := FoldCase(a), FoldCase(b)
		if again := FoldCase(foldedA); again != foldedA {
			t.Fatalf("FoldCase is not idempotent: %q -> %q -> %q", a, foldedA, again)
		}
		if again := FoldCase(a); again != foldedA {
			t.Fatalf("FoldCase(%q) is not deterministic", a)
		}
		if utf8.ValidString(a) && !utf8.ValidString(foldedA) {
			t.Fatalf("FoldCase(%q) = %q, want valid UTF-8 preserved", a, foldedA)
		}
		// The pair property dirKey relies on, over whatever two strings
		// the fuzzer paired up: equal folds exactly when EqualFold.
		if got, want := foldedA == foldedB, strings.EqualFold(a, b); got != want {
			t.Fatalf("FoldCase(%q)==FoldCase(%q) is %v, EqualFold says %v", a, b, got, want)
		}
	})
}
