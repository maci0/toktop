// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import "testing"

// A Unicode space at an edge is not padding on an endpoint: it stays in
// the key, so the NBSP spelling does not fold onto the bare host the dial
// would keep apart. ASCII padding still comes off.
func TestEndpointKeyKeepsUnicodeSpaceEdges(t *testing.T) {
	base := EndpointKey("http://example.com:11434/v1")
	if got := EndpointKey(" http://example.com:11434/v1"); got == base {
		t.Errorf("EndpointKey(NBSP-prefixed) = %q, want distinct from bare %q", got, base)
	}
	if got := EndpointKey(" http://example.com:11434/v1 "); got != base {
		t.Errorf("EndpointKey(ASCII-padded) = %q, want %q", got, base)
	}
}
