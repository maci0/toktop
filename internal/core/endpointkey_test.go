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
