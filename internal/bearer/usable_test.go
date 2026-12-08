// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package bearer

import (
	"net/http"
	"testing"
)

// Usable is the predicate Set and the startup audit (config.go) share, so
// the two cannot disagree about whether a token is in force. It trims
// before it checks: a token read from an env var or file often carries a
// trailing newline that TrimSpace removes, and refusing that would report
// "refused" for a credential Set happily stores trimmed. An interior CR
// or LF survives the trim and must refuse, or it rides out as a second
// header. Lone CR and lone LF are each covered, not only the pair.
func TestUsableAndSetAgreeOnTrimBoundary(t *testing.T) {
	t.Cleanup(func() { Set(""); resetAllowed() })
	for _, tc := range []struct {
		token string
		want  bool
	}{
		{"sk-test", true},
		{" sk-test ", true},
		{"sk-test\n", true}, // trailing newline is trimmed away
		{"sk-test\r\n", true},
		{"\nsk-test", true},        // leading newline trimmed away
		{"\ufeffsk-test", true},     // BOM from a Windows editor is folded away
		{"\ufeff", true},            // BOM alone is empty: sends nothing
		{"a\rb", false},
		{"a\nb", false},
		{"a\r\nb", false},
		{"sk-test\r\nInjected: 1", false},
		{"", true},   // empty is usable: it simply sends nothing
		{"  ", true}, // blank after trim likewise
		{"\n", true},
	} {
		if got := Usable(tc.token); got != tc.want {
			t.Errorf("Usable(%q) = %v, want %v", tc.token, got, tc.want)
		}
		if err := Set(tc.token); (err == nil) != tc.want {
			t.Errorf("Set(%q) err = %v, want usable=%v", tc.token, err, tc.want)
		}
	}
	// A refused Set must not clobber the token already in force: if it
	// stored the CRLF payload, Apply would emit an injected header, and
	// if it cleared the token, a good credential would silently vanish.
	if err := Set("sk-good"); err != nil {
		t.Fatal(err)
	}
	if err := Set("bad\r\nInjected: 1"); err == nil {
		t.Fatal("Set with interior CRLF accepted")
	}
	if err := Allow("http://x"); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", "http://x/metrics", nil)
	Apply(req)
	if got := req.Header.Get("Authorization"); got != "Bearer sk-good" {
		t.Errorf("Authorization = %q after refused Set, want previous token kept", got)
	}
	// A trailing-newline token is stored trimmed, so the header carries
	// no CR/LF and no trailing blank.
	if err := Set("sk-good\n"); err != nil {
		t.Fatal(err)
	}
	req2, _ := http.NewRequest("GET", "http://x/metrics", nil)
	Apply(req2)
	if got := req2.Header.Get("Authorization"); got != "Bearer sk-good" {
		t.Errorf("Authorization = %q for trimmed token, want %q", got, "Bearer sk-good")
	}
	// A BOM-prefixed token is stored without the mark, so the header is
	// the credential the operator wrote, not "Bearer \ufeffsk-...".
	if err := Set("\ufeffsk-good"); err != nil {
		t.Fatal(err)
	}
	req3, _ := http.NewRequest("GET", "http://x/metrics", nil)
	Apply(req3)
	if got := req3.Header.Get("Authorization"); got != "Bearer sk-good" {
		t.Errorf("Authorization = %q for BOM token, want %q", got, "Bearer sk-good")
	}
}
