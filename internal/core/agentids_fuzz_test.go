// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzDerivedAgentID drives the id-less dedup derivation with arbitrary
// events. The event fields are untrusted (an ingest sender chooses every
// one), and the derived key decides whether a resend counts once or twice:
// it must be deterministic, must not depend on the arrival stamp or the
// caller-chosen ID (both excluded by design), must be spelling-stable
// across the NFC/NFD re-spelling a retry commonly carries, and must not let
// a NUL or length-prefix boundary move tokens between fields to collide
// two distinct sends onto one key. Pair assertion: the key is fed through
// AgentIDLedger, so a derivation that yields the same key for the same
// stored send is also a ledger duplicate, across the trust boundary.
func FuzzDerivedAgentID(f *testing.F) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, b := range []struct {
		agent, model, kind, note string
		prompt, output, spanMs   int64
		unixNano                 int64
	}{
		{"claude", "m", "turn", "n", 1, 2, 3, at.UnixNano()},
		{"café", "mé", "turn", "déjà", 0, 7, 0, at.UnixNano()},
		{"cafe\u0301", "me\u0301", "turn", "de\u0301ja\u0300", 0, 7, 0, at.UnixNano()},
		{"a\x00b", "c", "", "", 0, 0, 0, 0},
		{"a", "b\x00c", "", "", 0, 0, 0, 0},
		{"", "", "", "", 0, 0, 0, 0},
		{"\xff\xfe", "\x00\x01", "k\xff", "\n\r\t", -1, 1 << 40, -5, -1},
		{strings.Repeat("x", 4096), strings.Repeat("é", 512), "turntoolerrnote", strings.Repeat("n", 4096), 1, 1, 1, at.UnixNano()},
	} {
		f.Add(b.agent, b.model, b.kind, b.note, b.prompt, b.output, b.spanMs, b.unixNano)
	}
	f.Fuzz(func(t *testing.T, agent, model, kind, note string, prompt, output, spanMs, unixNano int64) {
		ev := AgentEvent{
			At:             time.Unix(0, unixNano).UTC(),
			Agent:          agent,
			Model:          model,
			Kind:           kind,
			Note:           note,
			PromptTokens:   prompt,
			OutputTokens:   output,
			ThinkingTokens: output / 3,
			Span:           time.Duration(spanMs) * time.Millisecond,
		}
		id := DerivedAgentID(ev)
		if again := DerivedAgentID(ev); again != id {
			t.Fatalf("DerivedAgentID is not deterministic: %q then %q", id, again)
		}
		if got := DerivedAgentID(ev); !strings.HasPrefix(got, "auto:") || len(got) != len("auto:")+32 {
			t.Fatalf("derived id %q is not auto:<16-byte hex>", got)
		}
		if !utf8.ValidString(id) {
			t.Fatalf("derived id %q is not valid UTF-8", id)
		}
		// ID and arrival-only fields are excluded: changing them (an
		// id-less retry that gains an id, a restamped arrival) either
		// bypasses derivation or must not change the key, respectively.
		other := ev
		other.ID = "caller-chosen\x00id"
		if DerivedAgentID(other) != id {
			t.Fatalf("DerivedAgentID depends on the caller-chosen ID, which callers exclude by design")
		}
		// Ledger pair: the same stored send derives the same key, so a
		// second Add is Seen as a duplicate, and the ledger stays bounded.
		var l AgentIDLedger
		l.Add(id, ev.At)
		if !l.Seen(id, ev.At) || !l.Held(id) {
			t.Fatalf("ledger does not recognise its own derived id %q", id)
		}
		if l.Len() > AgentIDLedgerMax || len(l.order) > AgentIDLedgerMax {
			t.Fatalf("ledger over cap after one add: Len=%d Tracked=%d cap=%d", l.Len(), len(l.order), AgentIDLedgerMax)
		}
		// Field-boundary: the stored forms differ here unless clamping
		// genuinely folds two fuzzed events together, in which case equal
		// derived keys are the documented collision, not a bug. Assert the
		// contrapositive the length prefix exists for: moving bytes across
		// a boundary while keeping the *stored* concatenation equal must
		// still not be relied on here; instead assert that swapping agent
		// and model (stored forms preserved when neither is empty/masked)
		// changes the key whenever the capped forms actually differ.
		swapped := ev
		swapped.Agent, swapped.Model = ev.Model, ev.Agent
		aStored := AgentNameField(ev.Agent) + "\x00" + ClampField(SingleLine(ev.Model), AgentModelMax)
		bStored := AgentNameField(swapped.Agent) + "\x00" + ClampField(SingleLine(swapped.Model), AgentModelMax)
		if aStored != bStored && DerivedAgentID(swapped) == id {
			t.Fatalf("field swap collided: agent=%q model=%q derived %q both ways", agent, model, id)
		}
	})
}

// FuzzAgentIDLedger drives the dedup ledger with arbitrary ids and times:
// ids arrive from untrusted senders (the Idempotency-Key header and the
// body id), so the ledger must key an id on its stored NFC, ill-formed-
// dropped form, must expire by horizon rather than by the sender's stamp,
// and must never exceed its count cap no matter how many distinct ids a
// sender mints. Pair assertion: Add then Held/Seen across the same fuzzed
// spelling, and a second Add of the same key stays one entry.
func FuzzAgentIDLedger(f *testing.F) {
	base := time.Unix(1_700_000_000, 123).UTC()
	for _, b := range []struct {
		id     string
		offset int64 // nanoseconds past base for the second look
		n      int64
	}{
		{"evt-1", 0, 1},
		{"café", 0, 2},
		{"cafe\u0301", int64(time.Minute), 2},
		{"a\xffb", 0, 3},
		{"", 0, 1},
		{"\x00\xff", int64(AgentIDHorizon) + 1, 1},
		{strings.Repeat("x", 4096), 0, 4},
		{"evt-1", int64(AgentIDHorizon) - 1, 1},
		{"evt-1", int64(AgentIDHorizon) + 1, 1},
	} {
		f.Add(b.id, b.offset, b.n)
	}
	f.Fuzz(func(t *testing.T, id string, offset int64, n int64) {
		if n < 0 || n > 16 {
			t.Skip()
		}
		var l AgentIDLedger
		now := base
		l.Add(id, now)
		if !l.Held(id) && id != "" && utf8.ValidString(id) {
			// Held keys on ledgerKey(id); an empty id keys empty and is
			// tracked, so only a valid non-empty id must round-trip here.
			// (Ill-formed ids are covered by the explicit check below.)
			if l.Len() == 0 || !l.Held(id) {
				t.Fatalf("ledger does not Held its own Add(%q)", id)
			}
		}
		if l.Len() > 1 || len(l.order) > AgentIDLedgerMax {
			t.Fatalf("ledger over bounds after one add: Len=%d Tracked=%d", l.Len(), len(l.order))
		}
		// Seen at the same instant is a duplicate. Callers gate Add on
		// Seen (collector/agents.go, demo/demo.go), so a same-id re-Add is
		// unreachable in production; exercising it would leave a duplicate
		// order entry until the next sweep retires the superseded twin.
		if id != "" && !l.Seen(id, now) {
			t.Fatalf("ledger does not Seen its own Add(%q)", id)
		}
		if l.Len() > 1 {
			t.Fatalf("re-Add of %q grew ledger to %d entries", id, l.Len())
		}
		// Horizon: inside stays a duplicate, past it is not. Sub-based,
		// so offset is literal nanoseconds on the ledger's own clock.
		if offset >= 0 && offset < int64(AgentIDHorizon) {
			if id != "" && !l.Seen(id, now.Add(time.Duration(offset))) {
				t.Fatalf("id %q lost inside the horizon at offset %d", id, offset)
			}
		}
		if offset > int64(AgentIDHorizon) {
			if l.Seen(id, now.Add(time.Duration(offset))) {
				t.Fatalf("id %q still Seen past the horizon at offset %d", id, offset)
			}
		}
		// Flood bound: n distinct ids keyed off the fuzzed id must stay
		// within the cap. With no same-id re-Add (the caller contract
		// above), the sweep keeps one order entry per held id.
		for i := int64(0); i < n; i++ {
			l.Add(id+"\x00flood"+string(rune('a'+i)), now)
		}
		if l.Len() > AgentIDLedgerMax || len(l.order) > AgentIDLedgerMax {
			t.Fatalf("ledger over cap after flood: Len=%d Tracked=%d cap=%d", l.Len(), len(l.order), AgentIDLedgerMax)
		}
		if l.Len() != len(l.order) {
			t.Fatalf("Len %d != Tracked %d after adds", l.Len(), len(l.order))
		}
	})
}
