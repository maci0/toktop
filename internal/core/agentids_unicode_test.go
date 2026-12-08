// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"testing"
	"time"
)

// The ledger keys on the NFC form, so an id recorded decomposed (the
// spelling a macOS sender writes) is the same id composed, and an
// ill-formed id keys on the bytes the feed would store.
func TestAgentIDLedgerKeysOnNFC(t *testing.T) {
	base := time.Unix(1_700_000_000, 0).UTC()
	var l AgentIDLedger
	l.Add("cafe\u0301", base) // NFD
	if !l.Held("caf\u00e9") {
		t.Fatal("composed spelling does not Held the decomposed id")
	}
	if !l.Seen("caf\u00e9", base) {
		t.Fatal("composed spelling is not Seen as the decomposed id")
	}
	l.Add("a\xffb", base)
	if !l.Held("ab") {
		t.Fatal("ill-formed id does not key on its dropped form")
	}
	if l.Len() != 2 {
		t.Fatalf("ledger holds %d ids, want 2", l.Len())
	}
}

// A resend re-spelled in another normalization form is the same send, so
// it derives the same key; a NUL byte inside a field cannot move the
// boundary between fields and collide two distinct sends.
func TestDerivedAgentIDStableAcrossSpellings(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	nfc := AgentEvent{At: at, Agent: "caf\u00e9", Model: "m\u00e9", Kind: "turn", Note: "d\u00e9j\u00e0", OutputTokens: 7}
	nfd := AgentEvent{At: at, Agent: "cafe\u0301", Model: "me\u0301", Kind: "turn", Note: "de\u0301ja\u0300", OutputTokens: 7}
	if DerivedAgentID(nfc) != DerivedAgentID(nfd) {
		t.Fatalf("NFC and NFD resends derive different keys: %q vs %q", DerivedAgentID(nfc), DerivedAgentID(nfd))
	}
	a := AgentEvent{At: at, Agent: "a\x00b", Model: "c"}
	b := AgentEvent{At: at, Agent: "a", Model: "b\x00c"}
	// The stored forms differ (agent "ab"/model "c" against agent
	// "a"/model "bc"), so the keys must differ too.
	if DerivedAgentID(a) == DerivedAgentID(b) {
		t.Fatal("field-boundary NUL collision: distinct sends derive one key")
	}
	if len(DerivedAgentID(a)) != len("auto:")+32 {
		t.Fatalf("derived id %q is not auto:<16-byte hex>", DerivedAgentID(a))
	}
}
