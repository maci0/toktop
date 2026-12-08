package logcfg

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A simulated run's audit lines carry the run's timeline, not whenever the
// process ran, so two runs of one seed diff clean whole.
func TestInjectedClockStampsRecords(t *testing.T) {
	origin := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	SetNow(func() time.Time { return origin })
	t.Cleanup(func() { SetNow(nil) })
	var buf bytes.Buffer
	h := stampHandler{Handler: slog.NewTextHandler(&buf, nil)}
	if err := h.Handle(context.Background(), slog.NewRecord(time.Now(), slog.LevelInfo, "x", 0)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "2026-01-01T12:00:00") {
		t.Fatalf("stamped line = %q, want origin %s", buf.String(), origin.Format(utcStamp))
	}
}
