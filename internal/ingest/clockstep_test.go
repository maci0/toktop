// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ingest

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// A backward wall step (NTP correction, manual date change) between a
// request's start and its audit line must not publish a negative duration:
// every audit duration is floored by core.Age, so the line reads 0s until
// real time passes the value the clock lost. The stepping clock below
// returns the start instant first and a five-minute-earlier instant after,
// so the unfloored subtraction would read -5m0s.
func TestIngestAuditDurationFlooredOnBackwardStep(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	origin := time.Date(2026, 3, 29, 2, 0, 0, 0, time.UTC)
	var calls int
	s.SetNow(func() time.Time {
		calls++
		if calls == 1 {
			return origin
		}
		return origin.Add(-5 * time.Minute)
	})
	serveIngest(t, s)
	if code := post(t, "http://"+s.Addr()+"/v1/events", `{"agent":"coder","output_tokens":1}`); code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", code)
	}
	got := buf.String()
	if !strings.Contains(got, "duration=0s") {
		t.Errorf("audit line on a backward step lacks floored duration=0s:\n%s", got)
	}
	if strings.Contains(got, "duration=-") {
		t.Errorf("audit line on a backward step carries a negative duration:\n%s", got)
	}
}
