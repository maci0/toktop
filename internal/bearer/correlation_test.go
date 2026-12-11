// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package bearer

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// StatusError spells the request id StampCorrelation minted, so the audit
// line a failure lands on (which carries only this text) joins the engine's
// own log on the id rather than on the timestamp. An unstamped response
// spells nothing, and a nil response answers "" rather than panicking.
func TestStatusErrorSpellsTheCorrelationID(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://engine:8000/v1/models", nil)
	StampCorrelation(req)
	id := req.Header.Get("X-Request-Id")
	if id == "" {
		t.Fatal("StampCorrelation minted no id")
	}
	resp := &http.Response{
		Status:     "503 Service Unavailable",
		StatusCode: http.StatusServiceUnavailable,
		Body:       io.NopCloser(strings.NewReader("warming up")),
		Request:    req,
	}
	got := StatusError("http://engine:8000/v1/models", resp).Error()
	if want := ": http 503 Service Unavailable (request " + id + "): warming up"; !strings.Contains(got, want) {
		t.Errorf("StatusError = %q, want it to contain %q", got, want)
	}
	if got := correlationID(nil); got != "" {
		t.Errorf("correlationID(nil) = %q, want empty", got)
	}
	bare := &http.Response{Status: "500 Internal Server Error", StatusCode: 500, Body: io.NopCloser(strings.NewReader(""))}
	if got := StatusError("http://engine:8000/v1/models", bare).Error(); strings.Contains(got, "(request ") {
		t.Errorf("StatusError = %q, want no request spelling without a stamped request", got)
	}
}

// RequestID reads the stamped id off the request itself, before any
// response exists, so a transport failure can spell the same join key
// StatusError spells on the non-200 path. Unstamped or nil answers "".
func TestRequestIDReadsTheStampedRequest(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://engine:8000/v1/models", nil)
	StampCorrelation(req)
	id := req.Header.Get("X-Request-Id")
	if id == "" {
		t.Fatal("StampCorrelation minted no id")
	}
	if got := RequestID(req); got != id {
		t.Errorf("RequestID = %q, want %q", got, id)
	}
	if got := RequestSuffix(RequestID(req)); got != " (request "+id+")" {
		t.Errorf("RequestSuffix = %q, want the StatusError spelling", got)
	}
	bare, _ := http.NewRequest("GET", "http://engine:8000/v1/models", nil)
	if got := RequestID(bare); got != "" {
		t.Errorf("RequestID(unstamped) = %q, want empty", got)
	}
	if got := RequestSuffix(""); got != "" {
		t.Errorf("RequestSuffix(empty) = %q, want empty", got)
	}
	if got := RequestID(nil); got != "" {
		t.Errorf("RequestID(nil) = %q, want empty", got)
	}
}
