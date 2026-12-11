// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/maci0/toktop/internal/core"
	"github.com/rivo/uniseg"
)

// FuzzSelectModel drives the engine-supplied model-id gate with arbitrary
// listings. A hostile or broken engine answers /v1/models with whatever ids
// it chooses, and the chosen id is what the probe then POSTs a billed
// generation to: an embedding/rerank id must never be selected (that spend
// buys a number that cannot exist), a selected id must already be in the
// capped one-line shape it will ride into the request body in, and the
// loaded-first ordering must hold. Pair assertion: whatever SelectModel
// returns is checked through the same skipProbeModel Run enforces, so the
// two gates cannot drift apart on a fuzzed spelling.
func FuzzSelectModel(f *testing.F) {
	for _, seed := range []struct {
		names []string
		vram  uint64
	}{
		{nil, 0},
		{nil, 1},
		{[]string{""}, 1},
		{[]string{"  "}, 1},
		{[]string{"llama3.1:8b"}, 1},
		{[]string{"embed", "llama3.1:8b"}, 1},
		{[]string{"catalog", "loaded"}, 0},
		{[]string{"catalog", "loaded"}, 1},
		{[]string{"EMBED-large", "ReRank-v2", "bge-m3", "e5-base-v2", "gte-large", "voyage-3", "all-minilm-l6-v2"}, 1},
		{[]string{"bge", "e5", "gte", "minilm"}, 1},
		{[]string{"\x00\xff llama\n\x1b[31m"}, 1},
		{[]string{strings.Repeat("é", core.ModelNameMax+1)}, 1},
		{[]string{"café", "café"}, 1},
		{[]string{"unicode\u212aembed", "İembed"}, 1},
		{[]string{"a-embed-b", "loaded"}, 1},
		{[]string{strings.Repeat("x", 4096)}, 1},
	} {
		f.Add(strings.Join(seed.names, "\x00"), seed.vram)
	}
	f.Fuzz(func(t *testing.T, joined string, vram uint64) {
		var names []string
		if joined != "" {
			names = strings.Split(joined, "\x00")
		}
		if len(names) > 64 {
			t.Skip()
		}
		// vram toggles loaded-ness deterministically: even index loads when
		// the low bit is set, so seeds reach both the loaded-first return
		// and the fallback-only paths.
		models := make([]core.ModelInfo, len(names))
		for i, n := range names {
			var sz uint64
			if vram%uint64(i+2) == 0 {
				sz = 1
			}
			models[i] = core.ModelInfo{Name: n, SizeVRAM: sz}
		}
		got := SelectModel(models)
		if again := SelectModel(models); again != got {
			t.Fatalf("SelectModel is not deterministic: %q then %q", got, again)
		}
		if got == "" {
			// Empty means every entry was blank or a non-generation
			// model; re-derive that from the inputs rather than trusting
			// the zero return.
			for _, m := range models {
				name := capModel(m.Name)
				if name != "" && !skipProbeModel(name) {
					t.Fatalf("SelectModel = \"\" but %q caps to a generation model %q", m.Name, name)
				}
			}
			return
		}
		if skipProbeModel(got) {
			t.Fatalf("SelectModel chose non-generation model %q (billed spend gate)", got)
		}
		if n := uniseg.GraphemeClusterCount(got); n > core.ModelNameMax {
			t.Fatalf("selected %q is %d clusters, cap %d", got, n, core.ModelNameMax)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("selected %q is not valid UTF-8", got)
		}
		if strings.ContainsAny(got, "\r\n") {
			t.Fatalf("selected %q is not one line", got)
		}
		// The selection must be one of the inputs, in capped form, and the
		// first loaded generation model when any loaded one exists.
		found := false
		for _, m := range models {
			if capModel(m.Name) == got {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("selected %q is not a capped input", got)
		}
		for _, m := range models {
			name := capModel(m.Name)
			if name == got {
				break
			}
			if m.SizeVRAM > 0 && name != "" && !skipProbeModel(name) {
				t.Fatalf("selected %q but earlier loaded generation model %q exists", got, name)
			}
		}
	})
}

// FuzzSkipProbeModel pins the fold itself: the gate is ASCII-only, so a
// name whose non-ASCII fold would spell a needle (U+212A KELVIN SIGN
// folding to k, U+017F folding to s, U+0130) must not be skipped on a
// spelling the engine never published, while every plain needle spelling
// must be caught in any case. Deterministic, and agreeing with Run's gate
// because it is the same function.
func FuzzSkipProbeModel(f *testing.F) {
	for _, seed := range []string{
		"embed", "EMBED", "text-embedding-3-small", "rerank", "ReRank-v2",
		"bge-m3", "bge_large", "e5-base", "gte_large", "voyage-3", "all-minilm-l6-v2",
		"bge", "e5", "gte", "minilm", "llama3.1:8b", "", "  ",
		"unicode\u212a", "\u0130embed", "emb\u212aed", "\x00embed\xff",
		"EMB\u00c9D", strings.Repeat("x", 1024) + "embed",
		"cafe\u0301-embed", "m3e-reranker",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		// Cap first, as both callers do: skipProbeModel sees the stored shape.
		capped := capModel(name)
		got := skipProbeModel(capped)
		if again := skipProbeModel(capped); again != got {
			t.Fatalf("skipProbeModel(%q) is not deterministic", capped)
		}
		// A needle spelled wholly in ASCII in the capped name must be
		// caught: that is the billed-spend case the gate exists for.
		folded := core.FoldASCII(capped)
		for _, needle := range []string{"embed", "rerank", "bge-", "bge_", "e5-", "e5_", "gte-", "gte_", "voyage", "minilm", "mpnet", "whisper"} {
			if strings.Contains(folded, needle) && !got {
				t.Fatalf("skipProbeModel(%q) = false but folded name %q contains %q", capped, folded, needle)
			}
		}
		// Bare family ids spell no separator: "bge" itself, or the token
		// before the first separator, is the whole family name.
		head := folded
		for i := 0; i < len(folded); i++ {
			if folded[i] == '-' || folded[i] == '_' {
				head = folded[:i]
				break
			}
		}
		isBare := head == "bge" || head == "e5" || head == "gte"
		if isBare && !got {
			t.Fatalf("skipProbeModel(%q) = false but bare family head %q", capped, head)
		}
		// And the converse that the ASCII fold protects: a name with no
		// ASCII needle must not be reported skipped merely because a
		// Unicode fold would manufacture one.
		hasASCII := isBare
		for _, needle := range []string{"embed", "rerank", "bge-", "bge_", "e5-", "e5_", "gte-", "gte_", "voyage", "minilm", "mpnet", "whisper"} {
			if strings.Contains(folded, needle) {
				hasASCII = true
			}
		}
		if !hasASCII && got {
			t.Fatalf("skipProbeModel(%q) = true with no ASCII needle in folded %q (Unicode-fold twin?)", capped, folded)
		}
	})
}
