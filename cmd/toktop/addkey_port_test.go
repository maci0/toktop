// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import "testing"

// addKey is parseAdd's identity form and must agree with the collector's
// endpointKey: a leading-zero port spells the same port, so
// "http://example.com:080" and "http://example.com" are one endpoint and
// naming both must be refused as a duplicate, not polled twice.
func TestParseAddRejectsLeadingZeroPortDuplicate(t *testing.T) {
	var adds []string
	if err := parseAdd("http://example.com/v1", &adds); err != nil {
		t.Fatal(err)
	}
	if err := parseAdd("http://example.com:080/v1", &adds); err == nil {
		t.Fatal("parseAdd(leading-zero default port) = nil error, want rejection as a duplicate")
	}
	var other []string
	if err := parseAdd("http://example.com:11434", &other); err != nil {
		t.Fatal(err)
	}
	if err := parseAdd("http://example.com:011434", &other); err == nil {
		t.Fatal("parseAdd(leading-zero port) = nil error, want rejection as a duplicate")
	}
}
