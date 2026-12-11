// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package bearer

import (
	"net/url"
	"testing"
)

// originOf renders the port from its spelling, so a leading-zero port
// (":00080") and the implicit default it spells were different origins:
// an admitted "http://x" never matched a request to "http://x:00080",
// and the token stayed home. One port, one origin.
func TestOriginOfCollapsesLeadingZeroPort(t *testing.T) {
	for _, raw := range []string{"http://x:00080/", "http://x:080/"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := originOf(u); got != "http://x:80" {
			t.Errorf("originOf(%q) = %q, want http://x:80", raw, got)
		}
	}
	u, err := url.Parse("http://x:011434/")
	if err != nil {
		t.Fatal(err)
	}
	if got := originOf(u); got != "http://x:11434" {
		t.Errorf("originOf(leading-zero port) = %q, want http://x:11434", got)
	}
}
