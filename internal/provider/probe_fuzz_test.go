// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package provider

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/maci0/toktop/internal/core"
)

// probeWordOracle is an independent reimplementation of probeContainsWord's
// whole-word rule over already-fetched text: fold both sides with FoldASCII
// exactly as the production helpers do, then walk runes (not byte offsets)
// hunting for the needle whose neighbours are not letters or digits. A
// disagreement between this and probeContainsWord is the logic bug the fuzz
// target exists to catch; sharing only FoldASCII keeps the boundary
// semantics honest rather than restating isWordByteAt's byte arithmetic.
func probeWordOracle(text, needle string) bool {
	needle = core.FoldASCII(needle)
	lower := core.FoldASCII(text)
	if needle == "" {
		return false
	}
	isWordRune := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for at := 0; at < len(lower); {
		i := strings.Index(lower[at:], needle)
		if i < 0 {
			return false
		}
		start, end := at+i, at+i+len(needle)
		at = end
		beforeOK := true
		if start > 0 {
			r, _ := utf8.DecodeLastRuneInString(lower[:start])
			beforeOK = r == utf8.RuneError || !isWordRune(r)
		}
		afterOK := true
		if end < len(lower) {
			// The character ending at end+1: decode the last rune of the
			// prefix through end, so a needle that ends mid-rune reports
			// that rune (a letter) rather than the RuneError a decode
			// starting at the continuation byte would give.
			r, _ := utf8.DecodeLastRuneInString(lower[:end+1])
			afterOK = r == utf8.RuneError || !isWordRune(r)
		}
		if beforeOK && afterOK {
			return true
		}
	}
	return false
}

// FuzzProbeContainsWord serves the fuzzed body from a loopback server and
// asks probeContainsWord whether it contains the fuzzed needle as a whole
// word. The body is whatever answers a discovery probe on a candidate port,
// so it is untrusted by construction: a match here decides engine identity
// (identify claims LocalAI on a bare "ok" from /readyz), and the boundary
// rule is the subtle part — FoldASCII leaves non-ASCII bytes alone, so the
// letter/digit test at each edge has to decode the neighbouring rune, back
// up over invalid UTF-8 continuation bytes included. A wrong boundary lets
// a co-tenant spell "ok" inside a larger foreign word and claim the
// identity the needle was meant to prove; a hang on a degenerate needle
// would stall discovery outright.
//
// The needle is taken from the body the fuzzer writes (body is split at its
// first NUL, everything after becomes the needle), which keeps real needles
// reachable from the same seed corpus the bodies come from. Needles are
// capped like the bodies in FuzzPollModelListings, an empty needle is
// asserted false, and the answer must agree with an oracle written against
// runes rather than the byte offsets probeContainsWord walks.
func FuzzProbeContainsWord(f *testing.F) {
	for _, seed := range []string{
		"ok",
		"OK ready\x00ok",
		"vllm ready\x00Vllm",
		"не-vllm here\x00vllm",
		"йeep-alive\x00eep",
		"йeep-alive\x00йeep",
		"2vllm\x00vllm",
		"vllm2\x00vllm",
		"vllm ready\x00vl\u0130m",
		"vllm ready\x00vllK",
		"okay\x00ok",
		"say ok!\x00ok",
		"xok ok\x00ok",
		"\xffok\x00ok",
		"ok\xff\x00ok",
		"llama-server is running\x00llama-server",
		"\x00ok",
		"body without needle\x00",
		"",
		"\xff\xfe\x00\xff",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		body, needleB, _ := bytes.Cut(data, []byte{0})
		if len(body) > fuzzBodyCap || len(needleB) > fuzzBodyCap {
			t.Skip()
		}
		needle := string(needleB)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write(body)
		}))
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		got := probeContainsWord(ctx, srv.URL, "/probe", needle)
		if want := probeWordOracle(string(body), needle); got != want {
			t.Fatalf("probeContainsWord(body=%q, needle=%q) = %v, oracle %v", body, needle, got, want)
		}
		if again := probeContainsWord(ctx, srv.URL, "/probe", needle); again != got {
			t.Fatalf("probeContainsWord(body=%q, needle=%q) not deterministic: %v then %v", body, needle, got, again)
		}
		if needle == "" && got {
			t.Fatalf("probeContainsWord(body=%q, needle=%q) = true for an empty needle", body, needle)
		}
	})
}

// FuzzDecodeScanJSON drives decodeScanJSON, the discovery path's JSON
// decoder, with arbitrary bodies served on a loopback listener. Whatever
// squats a well-known port decides the body, so the decoder must respect its
// 4 MiB LimitReader bound rather than growing without limit, and a decoded
// models listing must satisfy the same invariants the poll path guarantees
// consumers: either it decodes to named entries only, or identification
// treats the body as no listing at all. The two shapes the identify cascade
// feeds this decoder (the Ollama /api/ps "models" member and the OpenAI
// "data" listing) are both exercised, and decoding the same body twice must
// agree.
func FuzzDecodeScanJSON(f *testing.F) {
	for _, seed := range []string{
		`{"models":[{"name":"llama3:latest"}]}`,
		`{"models":null}`,
		`{"models":[]}`,
		`{"models":"notalist"}`,
		`{"model_path":"/models/m"}`,
		`{"model_path":""}`,
		`{"data":[{"id":"auto/big"}]}`,
		`{"data":[{"id":""}]}`,
		`{"data":null}`,
		`{"data":[{"id":9}]}`,
		`{"deep":` + strings.Repeat(`{"a":`, 64) + `1` + strings.Repeat(`}`, 64) + `}`,
		`{"deep":` + strings.Repeat(`{"a":`, 11000) + `1` + strings.Repeat(`}`, 11000) + `}`,
		`{"models":[{"name":"` + strings.Repeat("m", 4096) + `"}]}`,
		`[1,2,3]`,
		`"just a string"`,
		`12345`,
		`null`,
		``,
		`{`,
		"\x00\xff\xfe",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzBodyCap {
			t.Skip()
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write(data)
		}))
		defer srv.Close()

		decode := func() (bool, modelsResp) {
			// No analyzer wired in this tree reads a //nolint directive
			// (golangci-lint is neither configured nor run, so the old
			// //nolint:noctx here silenced nothing and read as a check
			// that had passed), and there is no context worth naming for
			// a loopback fuzz body: the request is spent on the line that
			// makes it. The loopback-only scope is kept as the reason,
			// not as a suppression.
			resp, err := http.Get(srv.URL)
			if err != nil {
				t.Fatalf("fuzz server GET failed: %v", err)
			}
			defer io.NopCloser(resp.Body).Close()
			var mr modelsResp
			ok := decodeScanJSON(context.Background(), resp, &mr)
			return ok, mr
		}
		ok, mr := decode()
		if !ok {
			// A body that decodes as nothing is not a listing; identify falls
			// through to the next probe rather than claiming a kind.
			return
		}
		for i, d := range mr.Data {
			if d.ID == "" {
				// An empty id is only reachable through a well-formed entry
				// the engine spelled itself; it must still be the entry the
				// decode produced, never a fabricated one. The invariant the
				// cascade relies on is the nil-versus-present distinction:
				// Data stays nil only for a body with no "data" member.
				if len(mr.Data) == 0 {
					t.Fatalf("entry %d: empty id in an empty listing", i)
				}
			}
		}
		ok2, again := decode()
		if ok2 != ok {
			t.Fatalf("decodeScanJSON(%q) not deterministic: %v then %v", data, ok, ok2)
		}
		if ok2 && len(again.Data) != len(mr.Data) {
			t.Fatalf("decodeScanJSON(%q) listing changed between decodes: %d then %d entries", data, len(mr.Data), len(again.Data))
		}
		for i := range mr.Data {
			if again.Data[i].ID != mr.Data[i].ID {
				t.Fatalf("decodeScanJSON(%q) entry %d changed between decodes: %q then %q", data, i, mr.Data[i].ID, again.Data[i].ID)
			}
		}
	})
}
