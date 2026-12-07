// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ingest

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

// A rejected POST armed the response write deadline and left it armed, so
// the next request on the same keep-alive connection met an already-expired
// write deadline and failed before its handler ran. The success path
// cleared the bound; the reject paths only re-armed it. wrap now arms every
// answer and clears on the way out, so a 403's connection stays usable past
// the bound it was answered under.
func TestRejectedPostLeavesKeepAliveUsablePastWriteBound(t *testing.T) {
	s, err := newServer("127.0.0.1:0", &memRecorder{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s.responseWriteTimeout = 100 * time.Millisecond
	serveIngest(t, s)

	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)
	roundTrip := func(req string) string {
		t.Helper()
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(conn, req); err != nil {
			t.Fatal(err)
		}
		var head strings.Builder
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("reading answer head: %v (so far %q)", err, head.String())
			}
			head.WriteString(line)
			if line == "\r\n" {
				break
			}
		}
		cl := 0
		for _, l := range strings.Split(head.String(), "\r\n") {
			if strings.HasPrefix(strings.ToLower(l), "content-length:") {
				fmt.Sscanf(strings.TrimSpace(l[len("content-length:"):]), "%d", &cl)
			}
		}
		if cl > 0 {
			buf := make([]byte, cl)
			if _, err := io.ReadFull(br, buf); err != nil {
				t.Fatal(err)
			}
			head.Write(buf)
		}
		return head.String()
	}

	body := `{"agent":"x"}`
	first := roundTrip("POST /v1/events HTTP/1.1\r\nHost: localhost\r\nOrigin: http://example.invalid\r\n" +
		fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body))
	if !strings.HasPrefix(first, "HTTP/1.1 403") {
		t.Fatalf("rejected POST answer = %q, want 403", first)
	}
	time.Sleep(300 * time.Millisecond)
	second := roundTrip("GET /healthz HTTP/1.1\r\nHost: localhost\r\n\r\n")
	if !strings.HasPrefix(second, "HTTP/1.1 200") || !strings.HasSuffix(second, healthOK) {
		t.Fatalf("request past the write bound on the same connection = %q, want 200 %q", second, healthOK)
	}
}
