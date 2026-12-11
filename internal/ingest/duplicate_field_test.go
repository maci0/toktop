// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ingest

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// A field sent twice in one object binds twice in the struct decoder, which
// keeps the later value and drops the earlier one. The decoder matches keys
// case-insensitively when no exact key matches, so the second spelling need
// not even be the documented one: {"AGENT":"x","agent":"z"} stored z, counted
// once, and answered 202, and a retry that reordered the pair stored x under
// the same id. The 202 left a sender no way to tell which value was kept, so
// a doubled field is a 400 naming the field, before anything is recorded.
func TestIngestRefusesDoubledField(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)
	base := "http://" + s.Addr() + "/v1/events"
	cases := []struct {
		body  string
		field string
	}{
		{`{"agent":"first","agent":"second","output_tokens":1}`, "agent"},
		{`{"AGENT":"first","agent":"second","output_tokens":1}`, "agent"},
		{`{"agent":"first","AGENT":"second","output_tokens":1}`, "agent"},
		{`{"kind":"turn","KIND":"note","agent":"x","output_tokens":1}`, "kind"},
		// The Kelvin sign folds to k in the decoder's match, so it binds
		// kind beside kind itself, the spelling core.FoldASCII exists to keep
		// out of the kinds the feed renders.
		{"{\"Kind\":\"error\",\"kind\":\"note\",\"agent\":\"x\",\"output_tokens\":1}", "kind"},
		{`{"output_tokens":1,"OUTPUT_TOKENS":2,"agent":"x"}`, "output_tokens"},
		{`{"id":"turn-1","ID":"turn-2","agent":"x","output_tokens":1}`, "id"},
		{`{"span_ms":1,"SPAN_MS":2,"agent":"x","output_tokens":1}`, "span_ms"},
		{`{"ts":"2026-01-01T00:00:00Z","TS":"2026-01-01T00:00:00Z","agent":"x"}`, "ts"},
	}
	for _, tc := range cases {
		code, body := postBody(t, base, tc.body)
		if code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400 (%s)", tc.body, code, body)
			continue
		}
		want := `duplicate field "` + tc.field + `"`
		if !strings.Contains(body, want) {
			t.Errorf("%s: body %q does not name the doubled field as %q", tc.body, body, want)
		}
		// The refusal names the field, not the value it carried: a sender
		// doubling a note or an id should not get its own text echoed back
		// as the reason.
		for _, value := range []string{"first", "second", "turn-1", "turn-2"} {
			if strings.Contains(body, value) {
				t.Errorf("%s: body %q echoing the doubled value %q", tc.body, body, value)
			}
		}
	}
	if got := rec.count(); got != 0 {
		t.Errorf("refused bodies recorded %d events, want none", got)
	}
}

// A doubled field partway through a stream refuses the stream the way any
// other bad line does: what came before it stands, and the answer says so and
// how to recover.
func TestIngestDoubledFieldKeepsEarlierEvents(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)
	base := "http://" + s.Addr() + "/v1/events"
	code, body := postBody(t, base,
		`{"agent":"kept","output_tokens":1}`+"\n"+`{"agent":"a","AGENT":"b","output_tokens":2}`)
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (%s)", code, body)
	}
	if !strings.Contains(body, `duplicate field "agent"`) {
		t.Errorf("body %q does not name the doubled field", body)
	}
	if !strings.Contains(body, "1 earlier event in this stream was recorded") {
		t.Errorf("body %q does not say the earlier event was kept", body)
	}
	if got := rec.count(); got != 1 {
		t.Fatalf("events = %d, want the one before the doubled field", got)
	}
	if rec.evs[0].Agent != "kept" {
		t.Errorf("kept event agent = %q, want kept", rec.evs[0].Agent)
	}
}

// The tolerance the schema documents is untouched: one folded spelling still
// binds, an unknown field still ignores however often it repeats, and a
// repeated key inside an unknown field's value is that field's own business,
// since the value is skipped whole rather than decoded into anything.
func TestIngestFoldedAndUnknownFieldsStillPass(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)
	base := "http://" + s.Addr() + "/v1/events"
	code, body := postBody(t, base,
		`{"AGENT":"folded","OUTPUT_TOKENS":5,"extra":1,"extra":2,"meta":{"a":1,"a":2}}`)
	if code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202 (%s)", code, body)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].Agent != "folded" || rec.evs[0].OutputTokens != 5 {
		t.Errorf("event = %+v, want the folded spellings bound", rec.evs[0])
	}
}

// wireFieldNames is the set duplicateWireField counts a repeated spelling
// against. A field added to the struct without a name there binds twice
// under two spellings and counts never, so the refusal the decoder's
// case-insensitive match needs has a hole exactly at the new field.
func TestDuplicateWireFieldNamesCoverTheWire(t *testing.T) {
	wire := wireFields(t)
	for _, name := range wire {
		if !wireFieldNames[name] {
			t.Errorf("agentEventWire accepts %q, which wireFieldNames does not name; a doubled spelling of it would fold silently instead of answering 400", name)
		}
	}
	for name := range wireFieldNames {
		if !slices.Contains(wire, name) {
			t.Errorf("wireFieldNames names %q, which agentEventWire does not decode; a sender doubling it would be refused for a field nothing reads", name)
		}
	}
}
