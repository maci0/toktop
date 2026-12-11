// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/procs"
	"github.com/maci0/toktop/internal/provider"
)

// A panic in one provider's Poll must not take the whole frame down bare:
// the poll goroutine recovers, audits one line naming the engine, and the
// sweep still delivers a snapshot with that engine down and the other
// engines answered. Without the recovery the panic escapes emit's
// goroutine, TickWith catches it at the loop level, and no frame is ever
// sent — the dashboard freezes with only a runtime trace under the screen.
func TestPollPanicIsAuditedAndFrameStillShips(t *testing.T) {
	logs := captureAudit(t)

	panicky := provider.Provider{
		Label: "panicky", Addr: "http://127.0.0.1:9999", Kind: core.KindOllama,
		Poll: func(context.Context) (*provider.Metrics, error) { panic("boom-poll") },
	}
	healthy := (&fakeProvider{label: "healthy", m: &provider.Metrics{
		OutTotal: 1, Models: []core.ModelInfo{{Name: "m"}},
	}}).asProvider()

	c := New([]provider.Provider{panicky, healthy}, time.Second)
	c.SetSysFn(func() core.SysSample { return core.SysSample{} })
	c.procFn = func() []procs.Info { return nil }

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ch := make(chan core.Snapshot, 1)
	done := make(chan struct{})
	go func() { defer close(done); _ = c.Run(ctx, ch) }()

	var snap core.Snapshot
	select {
	case snap = <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no snapshot after a panicking poll: Run stopped emitting")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}

	if got := countLines(logs, "engine poll panic"); got != 1 {
		t.Fatalf("poll panic lines = %d, want 1:\n%s", got, logs.String())
	}
	for _, want := range []string{"engine=panicky", "boom-poll", "stack="} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("poll panic line does not carry %s:\n%s", want, logs.String())
		}
	}
	// One audit line per poll: the panic is recovered per emit, so a second
	// frame would audit once more. The run above cancels inside the first
	// frame's window, so exactly one line is the bound here.

	byLabel := make(map[string]core.ProviderSnapshot, len(snap.Providers))
	for _, ps := range snap.Providers {
		byLabel[ps.Label] = ps
	}
	bad, ok := byLabel["panicky"]
	if !ok {
		t.Fatalf("snapshot missing the panicky provider: %+v", snap.Providers)
	}
	if bad.Err == "" || !strings.Contains(bad.Err, "panic") {
		t.Errorf("panicky provider error = %q, want the panic named as its failure", bad.Err)
	}
	if good, ok := byLabel["healthy"]; !ok || !good.OK {
		t.Errorf("healthy provider not answered in the same frame: %+v", byLabel["healthy"])
	}
}
