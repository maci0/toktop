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

	"github.com/maci0/toktop/internal/core"
)

// A probe that hangs up at the token cap leaves the rest of a legal stream
// unread. The body must drain so the connection returns to the idle pool:
// without it the next probe to the same engine dials fresh and the old
// socket sits in TIME_WAIT, once per probe wave for the life of the run.
func TestProbeEarlyExitReusesConnection(t *testing.T) {
	var conns atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		var b strings.Builder
		for range probeTokens {
			b.WriteString("data: {\"choices\":[{\"delta\":{\"content\":\"x\"}}]}\n\n")
		}
		// Unread tail inside the stream bound, past net/http's own
		// post-EOF drain limit, so a bare Close cannot reuse the conn.
		fmt.Fprint(w, b.String())
		fmt.Fprint(w, "data: "+strings.Repeat("y", 200<<10)+"\n\n")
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
