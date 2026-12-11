// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// A probe that hangs up at the token cap leaves the rest of a legal stream
// unread. The body must drain so the connection returns to the idle pool:
// without it the next probe to the same engine dials fresh and the old
// socket sits in TIME_WAIT, once per probe wave for the life of the run.
//
// Ollama's dialect gets the same pin: probeOllama carries the same drain
// as probeOpenAI, and an unpinned twin is how a budget regression there
// would pass unnoticed while the SSE dial leaked.
func TestProbeEarlyExitReusesConnection(t *testing.T) {
	var conns atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		var b strings.Builder
		for range probeTokens {
			b.WriteString("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
		}
		fmt.Fprint(w, b.String())
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("handler: response writer cannot flush")
			return
		}
		flusher.Flush()
		// The tail arrives only after the client has hung up on the token
		// cap, so the transfer is provably unfinished at that point rather
		// than unfinished by luck of packet timing: with every byte already
		// on the wire, net/http's post-close slurp (256 KiB within 50ms)
		// can hand the connection back even undrained, and the drain this
		// test pins never runs. Arriving after that window is what the
		// drain is for; the tail stays inside its budget (probeStreamMax)
		// so the drain can finish it.
		time.Sleep(100 * time.Millisecond)
		fmt.Fprint(w, "data: "+strings.Repeat("y", 100<<10)+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	for i := range 2 {
		s := Run(context.Background(), Request{Kind: core.KindVLLM, Base: srv.URL, Model: "m"})
		if !s.OK {
			t.Fatalf("probe %d failed: %+v", i, s)
		}
	}
	if got := conns.Load(); got != 1 {
		t.Errorf("server saw %d connections for 2 probes, want 1 reused", got)
	}
}

func TestOllamaProbeEarlyExitReusesConnection(t *testing.T) {
	var conns atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/x-ndjson")
		frame := `{"response":"x","done":false}` + "\n"
		var b strings.Builder
		for range probeTokens {
			b.WriteString(frame)
		}
		fmt.Fprint(w, b.String())
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("handler: response writer cannot flush")
			return
		}
		flusher.Flush()
		// Same late-tail reasoning as the SSE pin above.
		time.Sleep(100 * time.Millisecond)
		fmt.Fprint(w, `{"response":"`+strings.Repeat("y", 100<<10)+`","done":false}`+"\n")
		fmt.Fprint(w, `{"response":"","done":true,"eval_count":9}`+"\n")
	}))
	srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	for i := range 2 {
		s := Run(context.Background(), Request{Kind: core.KindOllama, Base: srv.URL, Model: "m"})
		if !s.OK {
			t.Fatalf("ollama probe %d failed: %+v", i, s)
		}
	}
	if got := conns.Load(); got != 1 {
		t.Errorf("server saw %d connections for 2 ollama probes, want 1 reused", got)
	}
}
