// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"testing"
	"time"
)

// A BOM-prefixed first record keeps its elapsed_ms: parseGeneric strips the
// BOM for the counters, so the second decode for the span must strip it too,
// the way grok's and gemini's adapters do, or the span silently reads 0.
func TestParseMicroagentKeepsSpanWithBOM(t *testing.T) {
	line := append([]byte{0xef, 0xbb, 0xbf}, []byte(microagentRecord("/home/dev/proj", 19, 16, 998, 1017, 1448))...)
	v, _, ok := parseMicroagent(line)
	if !ok {
		t.Fatal("a BOM-prefixed microagent record was rejected")
	}
	if v.span != 1448*time.Millisecond {
		t.Fatalf("span = %v, want 1448ms", v.span)
	}
}
