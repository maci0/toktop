// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import "testing"

func TestEndpointKeyFoldsSpellings(t *testing.T) {
	base := EndpointKey("http://example.com:11434/v1")
	for _, spelling := range []string{
		"http://example.com:11434/v1",
		"http://example.com.:11434/v1/",
		"http://EXAMPLE.com:11434/v1",
		" http://example.com:11434/v1/ ",
	} {
		if got := EndpointKey(spelling); got != base {
			t.Errorf("EndpointKey(%q) = %q, want %q", spelling, got, base)
		}
	}
	for _, spelling := range []string{"http://example.com:80/v1", "http://example.com/v1"} {
		if got, want := EndpointKey(spelling), EndpointKey("http://example.com/v1"); got != want {
			t.Errorf("EndpointKey(%q) = %q, want default-port form %q", spelling, got, want)
		}
	}
	if got := EndpointKey("http://example.com:11435/v1"); got == base {
		t.Errorf("EndpointKey folded a distinct port into %q", base)
	}
	if got := EndpointKey("not a url/"); got != "not a url" {
		t.Errorf("EndpointKey(unparsable) = %q, want slash-trimmed composed bytes", got)
	}
}

func TestEndpointKey(t *testing.T) {
	same := [][2]string{
		{"http://127.0.0.1:11434", "http://127.0.0.1:11434"},
		{"http://EXAMPLE.com.:11434/", "http://example.com:11434"},
		{"http://example.com:80/v1/", "http://example.com/v1"},
		{"https://example.com:443/v1", "https://EXAMPLE.com/v1/"},
		{"http://caf\u00e9.example:11434", "http://cafe\u0301.example:11434"},
		{"http://CAF\u00c9.example:11434", "http://caf\u00e9.example:11434"},
		{"http://E\u0301.example:11434", "http://\u00e9.example:11434"},
		{"http://\u0391.example:11434", "http://\u03b1.example:11434"},
		{"http://\u017f.example:11434", "http://s.example:11434"},
		{"http://\u212a.example:11434", "http://k.example:11434"},
		{"http://[2001:db8::1]:11434/", "http://[2001:DB8::1]:11434"},
		{"http://example.com:080/v1", "http://example.com/v1"},
		{"https://example.com:0443/v1", "https://example.com/v1"},
		{"http://example.com:011434/v1", "http://example.com:11434/v1"},
	}
	for _, c := range same {
		if EndpointKey(c[0]) != EndpointKey(c[1]) {
			t.Errorf("EndpointKey(%q) = %q, EndpointKey(%q) = %q, want one key", c[0], EndpointKey(c[0]), c[1], EndpointKey(c[1]))
		}
	}
	if got, want := EndpointKey("http://127.0.0.1:11434"), "http://127.0.0.1:11434"; got != want {
		t.Errorf("EndpointKey = %q, want %q", got, want)
	}
	// Simple folding keeps the distinctions a full mapping erases:
	// U+0130 stays itself rather than becoming "i", and ß stays itself
	// rather than "ss", in the host as in foldHost.
	if EndpointKey("http://\u0130.example:11434") == EndpointKey("http://i.example:11434") {
		t.Error("EndpointKey folded the Turkish dotted I onto i")
	}
	if EndpointKey("http://\u00df.example:11434") == EndpointKey("http://ss.example:11434") {
		t.Error("EndpointKey folded sharp s onto ss")
	}
	// The fold stops at the host: a path is case-sensitive.
	if EndpointKey("http://localhost:11434/V1") == EndpointKey("http://localhost:11434/v1") {
		t.Error("EndpointKey folded a case-sensitive path")
	}
	// A value that is not a URL with a host keys on its composed bytes.
	if got, want := EndpointKey("cafe\u0301-mon"), "caf\u00e9-mon"; got != want {
		t.Errorf("EndpointKey(unparsable) = %q, want composed %q", got, want)
	}
}
