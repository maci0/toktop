// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// FuzzTailClusters drives the from-the-end cap over arbitrary text. Its
// caller is the remote stderr tail (stderrTailClusters in
// internal/remote): a peer's stderr is quoted into a local error, so the
// tail must be a whole-cluster suffix, never a byte slice landing inside a
// rune or between a base letter and its mark, and a cut that strands a ZWJ
// at the head is dropped the way TruncateClusters drops one at the tail of
// a head cut. TruncateClusters is already fuzzed from the front
// (FuzzClampRawText); this is the other end, where the stranded-joiner and
// suffix invariants are mirrored rather than shared. The oracle is the
// cluster list itself: the last min(n, total) clusters, with any leading
// ZWJ the cut stranded trimmed, which is the property the doc promises
// rather than a re-implementation of the walk.
func FuzzTailClusters(f *testing.F) {
	for _, seed := range []string{
		"", "plain", "héllo ✓ 日本語 🎉", "👩‍💻", "\U0001F1E9\U0001F1EA",
		"é", "e\u0301e\u0301e\u0301", "a\u200d\U0001F600", "\U0001F600\u200db",
		"\U0001F1EC\U0001F1E7\u200d\U0001F1EC\U0001F1E7",
		"\U0001F468\u200d\U0001F469\u200d\U0001F467",
		"\x1b]52;c;YU9UQw==\x07", "\x00\x01\x7f", "a\tb\nc\r\nd",
		strings.Repeat("🎉", 100), strings.Repeat("é", 100),
		strings.Repeat("e\u0301", 100), strings.Repeat("a\u200d", 50) + "b",
		"\u200da", "\u200d\u200db", "a\u200d",
	} {
		for _, n := range []int{0, 1, 2, 8, 64, 300} {
			f.Add([]byte(seed), n)
		}
	}
	for _, seed := range [][]byte{
		{0xff, 0xfe, 0xfd}, {0xc0, 0x80}, {0xed, 0xa0, 0x80}, {0xc2}, {0xe2, 0x82},
	} {
		for _, n := range []int{0, 1, 8} {
			f.Add(seed, n)
		}
	}

	f.Fuzz(func(t *testing.T, raw []byte, n int) {
		s := string(raw)
		got := TailClusters(s, n)

		if n <= 0 {
			if got != "" {
				t.Fatalf("TailClusters(%q, %d) = %q, want empty", s, n, got)
			}
			return
		}
		if again := TailClusters(s, n); again != got {
			t.Fatalf("TailClusters(%q, %d) is not deterministic: %q then %q", s, n, got, again)
		}

		// The whole-cluster suffix oracle, over the clusters uniseg
		// segments s into itself. The kept suffix loses a leading ZWJ the
		// cut stranded, and that trim is part of the oracle, not an
		// afterthought: it is what keeps the result from starting with a
		// joiner whose partner was the dropped text.
		var clusters []string
		state := -1
		for rest := s; rest != ""; {
			var c string
			c, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
			clusters = append(clusters, c)
		}
		total := len(clusters)
		want := s
		if total > n {
			want = strings.TrimLeft(strings.Join(clusters[total-n:], ""), ZWJ)
		}
		if got != want {
			t.Fatalf("TailClusters(%q, %d) = %q, want the last %d whole clusters %q", s, n, got, min(n, total), want)
		}
		if !strings.HasSuffix(s, got) {
			t.Fatalf("TailClusters(%q, %d) = %q, not a suffix of the input", s, n, got)
		}
		// A stranded leading joiner never survives a cut that dropped text
		// before it. A string that fits whole keeps its leading joiner,
		// because nothing was cut: TrimLeft on the fast path would rewrite
		// text a caller never asked to trim.
		if total > n && strings.HasPrefix(got, ZWJ) {
			t.Fatalf("TailClusters(%q, %d) = %q starts with a stranded joiner", s, n, got)
		}
		if inValid := utf8.ValidString(s); inValid && !utf8.ValidString(got) {
			t.Fatalf("TailClusters(%q, %d) emitted invalid UTF-8: %q", s, n, got)
		}
		if c := uniseg.GraphemeClusterCount(got); c > n {
			t.Fatalf("TailClusters(%q, %d) kept %d clusters, cap %d", s, n, c, n)
		}
	})
}
