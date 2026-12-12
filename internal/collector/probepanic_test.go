// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/provider"
)

// A panic in a probe generation must not kill the process bare: the wave
// goroutine recovers, audits one line naming the engine, and leaves the
// inflight latch clear. A panicking handler only reaches the client as an
// EOF error, so the panic is driven from client-side code the goroutine
// runs: the collector clock read that ages a recovered probe run, which
// auditProbe reaches with no latch held. Wave one fails against a broken
// backend so wave two has a run to recover from.
func TestProbePanicIsAudited(t *testing.T) {
	oldGap := probeWaveGap.Load()
	probeWaveGap.Store(int64(0))
	t.Cleanup(func() { probeWaveGap.Store(oldGap) })

	backend := &probeBackend{}
	backend.broken.Store(true)
	srv := httptest.NewServer(backend)
	defer srv.Close()

	c := New([]provider.Provider{(&fakeProvider{label: "engine", addr: srv.URL}).asProvider()}, time.Second)
	c.lastModel[srv.URL] = "m"
	logs := captureAudit(t)

	armed := false
	testGID := goroutineID()
	c.SetNow(func() time.Time {
		if armed && goroutineID() != testGID {
			armed = false
			panic("boom-probe")
		}
		return time.Now()
	})
	t.Cleanup(func() { c.SetNow(nil) })

	// Join the wave goroutines themselves, not just their inflight entries:
	// the entries clear in a defer that runs before the panic-audit defer,
	// so polling them alone reads the log while the panic line is unwritten.
	clear := func() {
		done := make(chan struct{})
		go func() { c.probeWG.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("probe never cleared inflight")
		}
	}

	// The audit logger is package-global, so a probe another test left running
	// can write into this capture; count only this test's engine.
	mine := func(sub string) int {
		n := 0
		for _, l := range strings.Split(logs.String(), "\n") {
			if strings.Contains(l, sub) && strings.Contains(l, "addr="+srv.URL) {
				n++
			}
		}
		return n
	}

	c.ProbeAll()
	clear()
	if got := mine("probe failed"); got != 1 {
		t.Fatalf("setup: failure lines = %d, want 1:\n%s", got, logs.String())
	}

	backend.broken.Store(false)
	// The 503 armed the Retry-After backoff; wave two is allowed past it
	// the way the passing-wave tests wait it out, by clearing the gate.
	c.probeMu.Lock()
	delete(c.probeBackoff, srv.URL)
	c.probeMu.Unlock()
	armed = true
	c.ProbeAll()
	clear()

	if got := mine("probe panic"); got != 1 {
		t.Fatalf("probe panic lines = %d, want 1:\n%s", got, logs.String())
	}
	for _, want := range []string{"engine=engine", "model=m", "boom-probe", "stack="} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("probe panic line does not carry %s:\n%s", want, logs.String())
		}
	}
}
