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

// originOf folds the host by case, not ASCII alone: an IDN host admitted
// in its lowercase U-label form ("café.example") must match a request to
// the accented-capital spelling ("CAFÉ.example"), or the token stays
// home behind a 401. Simple folding keeps U+0130 and ß distinct, so no
// label reaches an entry by a full mapping its producer never wrote.
func TestOriginOfFoldsIDNHostCase(t *testing.T) {
	same := [][2]string{
		{"http://CAFÉ.example:8000/v1", "http://café.example:8000"},
		{"http://É.example:8000", "http://é.example:8000"},
		{"http://Α.example:8000", "http://α.example:8000"},
	}
	for _, c := range same {
		a, err := url.Parse(c[0])
		if err != nil {
			t.Fatal(err)
		}
		b, err := url.Parse(c[1])
		if err != nil {
			t.Fatal(err)
		}
		if originOf(a) != originOf(b) {
			t.Errorf("originOf(%q) = %q, originOf(%q) = %q, want one origin", c[0], originOf(a), c[1], originOf(b))
		}
	}
	for _, c := range [][2]string{
		{"http://İ.example:8000", "http://i.example:8000"},
		{"http://ß.example:8000", "http://ss.example:8000"},
	} {
		a, err := url.Parse(c[0])
		if err != nil {
			t.Fatal(err)
		}
		b, err := url.Parse(c[1])
		if err != nil {
			t.Fatal(err)
		}
		if originOf(a) == originOf(b) {
			t.Errorf("originOf(%q) = %q folded onto originOf(%q)", c[0], originOf(a), c[1])
		}
	}
}
