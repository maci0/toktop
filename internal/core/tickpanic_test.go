// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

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

// The stack is capped like the ingest dump: an uncapped debug.Stack is a
// multiline dump larger than the line it rides on, with the home still in
// it. The text handler quotes the value, so the cap is read off the
// unquoted length.
func TestTickPanicStackIsCapped(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	done := TickWith(context.Background(), WallPacer, time.Hour,
		func() { panic("boom-tick") }, func() {})
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("loop did not return after the panic")
	}
	got := buf.String()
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
