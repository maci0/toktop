// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/maci0/toktop/internal/core"
	"github.com/rivo/uniseg"
)

// FuzzRefusalMessage drives the refusal gate (refusalMessage over an
// openaiChunk decoded from an engine frame) and the SSE error extractor
// (sseErrorMessage) with arbitrary frame bytes. Both run on engine-
// controlled text inside an otherwise successful 200 stream: a refusal
// read as content reports a decode rate for text no model produced, and
// either message, uncapped or unsanitized, rides every later render of
// the probe sample. The pair invariant is the cross-boundary one: whatever
// the gate returns for a frame decoded twice (streaming path, then the
// whole-body path that re-reads the same engine answer) must be the same
// bounded, single-line, valid-UTF-8 text both times.
func FuzzRefusalMessage(f *testing.F) {
	for _, seed := range []string{
		`{"choices":[{"finish_reason":"content_filter","message":{"content":"hi"}}]}`,
		`{"choices":[{"finish_reason":"stop","message":{"content":"hi"}}]}`,
		`{"choices":[{"finish_reason":"refusal","delta":{"refusal":"I cannot"}}]}`,
		`{"choices":[{"message":{"refusal":"nope"},"delta":{"refusal":"shorter"}}]}`,
		`{"choices":[{"refusal":"choice level","finish_reason":"SAFETY"}]}`,
		`{"choices":[{"finish_reason":"RECITATION"}]}`,
		`{"choices":[{"finish_reason":"BLOCKLIST"},{"finish_reason":"stop"}]}`,
		`{"choices":[{"finish_reason":"content_filter","delta":{"content":"x"}}]}`,
		`{"choices":[{"finish_reason":"Content_Filter"}]}`,
		`{"choices":[{"finish_reason":" content_filter "}]}`,
		`{"choices":[]}`,
		`{}`,
		`{"error":{"message":"engine broke"}}`,
		`{"error":"plain string error"}`,
		`{"error":{"message":""}}`,
		`{"error":null}`,
		`{"error":123}`,
		`{"error":{"code":"x","message":"m"}}`,
		`{"error":{"message":"` + strings.Repeat("e", 600) + `"}}`,
		"{\"error\":{\"message\":\"boom\\u001b[31mred\\nnext\"}}",
		`{"choices":[{"finish_reason":"refusal","message":{"refusal":"` + strings.Repeat("r", 600) + `"}}]}`,
		`{"choices":[{"finish_reason":"SPII","message":{"refusal":"\u0000\u0001"}}]}`,
		``,
		`{broken`,
		"\xff\xfe{}",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var chunk openaiChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			// An undecodable frame fails the probe before either gate
			// runs, so the zero chunk must still answer "no refusal".
			if msg := refusalMessage(chunk); msg != "" {
				t.Fatalf("refusalMessage(undecodable %q) = %q, want empty", data, msg)
			}
			if msg := sseErrorMessage(chunk.Error); msg != "" {
				t.Fatalf("sseErrorMessage(undecodable %q) = %q, want empty", data, msg)
			}
			return
		}

		msg := refusalMessage(chunk)
		assertRefusalBound(t, "refusalMessage", data, msg)
		// Pair: the same frame decoded a second time (the whole-body
		// path re-decodes the engine's one-piece answer) must yield the
		// identical gate verdict, or a streaming refusal could read as
		// content on one path and as a refusal on the other.
		var again openaiChunk
		if err := json.Unmarshal(data, &again); err == nil {
			if msg2 := refusalMessage(again); msg2 != msg {
				t.Fatalf("refusalMessage(%q) = %q then %q across decodes", data, msg, msg2)
			}
			if e2 := sseErrorMessage(again.Error); e2 != sseErrorMessage(chunk.Error) {
				t.Fatalf("sseErrorMessage(%q) differs across decodes", data)
			}
		}

		emsg := sseErrorMessage(chunk.Error)
		assertRefusalBound(t, "sseErrorMessage", data, emsg)

		// Oracle for the closed finish-reason set: a chunk whose only
		// refusal signal is a finish_reason outside the set, with every
		// refusal field empty, is an ordinary ending and must not be
		// read as a refusal. A reason the set names must refuse even
		// with content alongside it.
		for _, ch := range chunk.Choices {
			if ch.Message.Refusal != "" || ch.Delta.Refusal != "" || ch.Refusal != "" {
				continue
			}
			reason := ch.FinishReason
			soleBytes, err := json.Marshal(map[string]any{
				"choices": []map[string]any{{"finish_reason": reason}},
			})
			if err != nil {
				t.Fatal(err)
			}
			var sole openaiChunk
			if err := json.Unmarshal(soleBytes, &sole); err != nil {
				t.Fatal(err)
			}
			got := refusalMessage(sole)
			if refusedFinishReasons[reason] {
				if got == "" {
					t.Fatalf("finish_reason %q must refuse with no refusal text", reason)
				}
			} else if got != "" {
				t.Fatalf("finish_reason %q alone refused as %q, want ordinary ending", reason, got)
			}
		}
	})
}

func assertRefusalBound(t *testing.T, gate string, data []byte, msg string) {
	t.Helper()
	if msg == "" {
		return
	}
	if n := uniseg.GraphemeClusterCount(msg); n > core.SnippetCap {
		t.Fatalf("%s(%q) = %d clusters, over the SnippetCap bound", gate, data, n)
	}
	if !utf8.ValidString(msg) || strings.ContainsAny(msg, "\n\r\t\x00") {
		t.Fatalf("%s(%q) = %q, want single-line valid UTF-8", gate, data, msg)
	}
	if strings.Contains(msg, "\x1b") {
		t.Fatalf("%s(%q) = %q carries a terminal escape", gate, data, msg)
	}
}
