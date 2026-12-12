// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ingest

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
)

// A wildcard bind listens on loopback too, so a rebound request arriving
// from a loopback peer is refused there as it is on an explicit loopback
// bind, while a routable peer keeps any Host name.
func TestWildcardBindRefusesReboundLoopbackPeer(t *testing.T) {
	rec := &memRecorder{}
	s, err := newServer("0.0.0.0:0", rec, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	go s.Serve()
	_, port, err := net.SplitHostPort(s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+port+"/v1/events",
		strings.NewReader(`{"agent":"forger","output_tokens":9999}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("wildcard bind, loopback peer, rebound Host: status = %d, want 403", resp.StatusCode)
	}
	if rec.count() != 0 {
		t.Errorf("events = %d, want none", rec.count())
	}
	if !loopbackPeerHostGuard("203.0.113.9:54321", "box.example:8420") {
		t.Error("routable peer with a non-loopback Host must be admitted on a wildcard bind")
	}
	if loopbackPeerHostGuard("127.0.0.1:54321", "evil.example") {
		t.Error("loopback peer with a rebound Host must be refused on a wildcard bind")
	}
	if !loopbackPeerHostGuard("127.0.0.1:54321", "localhost:"+port) {
		t.Error("loopback peer naming localhost must be admitted on a wildcard bind")
	}
}
