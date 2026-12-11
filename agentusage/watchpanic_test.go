// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The watcher stack is capped like the ingest dump: a host logger need not
// be toktop's HomeHandler, so without the cap the line carries the build
// machine's home and an unbounded multiline dump.
func TestWatcherPanicStackIsCapped(t *testing.T) {
	var lines bytes.Buffer
	restore := swapAudit(slog.New(slog.NewTextHandler(&lines, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer restore()

	store := withStore(t, "claude")
	work := t.TempDir()
	w := Watch("claude", work, time.Now())
	if w == nil {
		t.Fatal("claude should be supported")
	}
	append_(t, filepath.Join(store, "session.jsonl"), claudeLine(work, 10))
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(context.Background(), time.Hour, func(Sample) { panic("boom-watch") })
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not return after the panic")
	}
	got := lines.String()
	home, err := os.UserHomeDir()
	if err == nil && filepath.IsAbs(home) && len(home) > 1 && strings.Contains(got, home) {
		t.Errorf("panic line carries the home path:\n%s", got)
	}
	at := strings.Index(got, "stack=")
	if at < 0 {
		t.Fatalf("panic line has no stack:\n%s", got)
	}
	rest := strings.TrimSpace(got[at+len("stack="):])
	if len(rest) > 0 && rest[0] == '"' {
		if v, uerr := strconv.Unquote(rest); uerr == nil {
			rest = v
		}
	}
	if n := len(rest); n > 2112 {
		t.Errorf("stack attribute is %d bytes, want the 2048-cluster cap:\n%s", n, got)
	}
}
