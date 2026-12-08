// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ingest

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A pinned demo origin sits in the past in real time, and demo mode stamps
// events from it. The socket read deadline must still be dated on the wall
// clock: dated on the pinned instant it is already expired when the kernel
// timer starts, so a well-behaved sender is reaped with a 408 at its first
// read instead of being accepted.
func TestIngestPinnedClockAcceptsProgressingBody(t *testing.T) {
	rec := &memRecorder{}
	s := startIngestAt(t, rec, time.Unix(1_700_000_000, 0).UTC()) // 2023, pinned

	conn := startPost(t, s.Addr())
	defer conn.Close()
	sendChunk(t, conn, `{"agent":"drip","prompt_tokens":1}`+"\n")
	time.Sleep(50 * time.Millisecond)
	sendChunk(t, conn, `{"agent":"drip","output_tokens":2}`+"\n")
	fmt.Fprint(conn, "0\r\n\r\n")
	resp := readResponse(t, conn, 5*time.Second)
	if !strings.HasPrefix(resp, "HTTP/1.1 202") {
		t.Fatalf("progressing body on a pinned clock response = %q, want 202", resp)
	}
	awaitEvents(t, rec, 2)
}
