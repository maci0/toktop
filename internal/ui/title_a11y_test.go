package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// The stopped state is the one the title did not carry: a frozen frame
// arriving on a closed channel kept saying the plain app name, so a screen
// reader refocusing the window heard a live-sounding name for numbers that
// had stopped. The segment rides last, after paused.
func TestWindowTitleNamesStoppedNumbers(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.snapClosed = true
	if got := m.windowTitle(); got != "toktop (numbers stopped)" {
		t.Errorf("stopped title = %q, want it to name the frozen frame", got)
	}
	m.paused = true
	if got := m.windowTitle(); got != "toktop (paused) (numbers stopped)" {
		t.Errorf("paused+stopped title = %q, want paused kept and stopped last", got)
	}
	m.paused = false
	m.cfg.Demo = true
	if got := m.windowTitle(); got != "toktop (demo) (numbers stopped)" {
		t.Errorf("demo+stopped title = %q, want demo kept", got)
	}
}

// The plain report has no PROBES title badge, so a p press there used to be
// silent until the result landed: the redrawn report was byte-identical
// apart from the probe result itself. The pending probe is therefore a
// title segment in plain mode only, and the redrawn report carries the
// same line the drawn badge spells.
func TestPlainProbeIsAnnouncedInTitleAndReport(t *testing.T) {
	m := New(Config{Version: "t", Plain: true, Prober: func() {}}, nil)
	m.w, m.h, m.ready, m.clock = 110, 36, true, time.Now()
	nm, _ := m.Update(snapMsg(core.Snapshot{
		Providers: []core.ProviderSnapshot{{Label: "engine", OK: true}},
	}))
	m = nm.(Model)

	nm, cmd := m.Update(keyMsg("p"))
	m = nm.(Model)
	if m.probeReq.IsZero() {
		t.Fatal("p did not mark a probe pending in the plain view")
	}
	if got := m.windowTitle(); got != "toktop (probing)" {
		t.Errorf("plain title while probing = %q, want the probing segment", got)
	}
	if cmd == nil {
		t.Fatal("p in the plain view returned no dispatch")
	}
	if out := strip(m.View()); !strings.Contains(out, "probing") {
		t.Errorf("plain view while probing carries no probing line:\n%s", out)
	}

	// The result landing clears both: the segment goes, and probing leaves
	// the report (the measured row replaces it in the PROBES section).
	landed := core.Snapshot{
		Providers: []core.ProviderSnapshot{{Label: "engine", OK: true}},
		Probes:    []core.ProbeSample{{Model: "m", OK: true, TokPS: 12, TTFTms: 40, At: m.clock.Add(time.Second)}},
	}
	nm, _ = m.Update(snapMsg(landed))
	m = nm.(Model)
	if !m.probeReq.IsZero() {
		t.Fatal("landed probe did not clear the pending marker")
	}
	if got := m.windowTitle(); got != "toktop" {
		t.Errorf("plain title after landing = %q, want the segment gone", got)
	}
	if out := strip(m.View()); strings.Contains(out, "probing…") {
		t.Errorf("plain view after landing still says probing:\n%s", out)
	}

	// Drawn mode never carries the segment: the PROBES title badge is the
	// announcement there, and a title segment would only churn titles.
	d := New(Config{Version: "t", Prober: func() {}}, nil)
	d.w, d.h, d.ready, d.clock = 110, 36, true, time.Now()
	nm, _ = d.Update(snapMsg(core.Snapshot{
		Providers: []core.ProviderSnapshot{{Label: "engine", OK: true}},
	}))
	d = nm.(Model)
	pressKey(&d, "p")
	if got := d.windowTitle(); got != "toktop" {
		t.Errorf("drawn title while probing = %q, want no probing segment", got)
	}
}
