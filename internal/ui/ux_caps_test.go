package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// The drawn PROBES panel plots every retained sample on its chart, so a cap
// it does not name reads as "only two probes ran". The mid-row titles name
// the same cut for engines ("+N more"), so the panel names its own.
func TestProbesPanelNamesSamplesBeyondItsRows(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}}}
	for i := 0; i < 5; i++ {
		m.snap.Probes = append(m.snap.Probes, core.ProbeSample{
			At: time.Now(), Model: "llama3", OK: true, TokPS: float64(10 + i), TTFTms: 100,
		})
	}
	out := strip(m.probesBody(60, 10))
	if !strings.Contains(out, "+3 more") {
		t.Errorf("probes body hides 3 capped samples:\n%s", out)
	}
	// Exactly at the cap nothing is hidden, so no count line earns its row.
	m.snap.Probes = m.snap.Probes[:2]
	if out := strip(m.probesBody(60, 10)); strings.Contains(out, "more") {
		t.Errorf("probes body at the cap still counts hidden samples:\n%s", out)
	}
}

// The plain report is the only surface a screen-reader user has, and it caps
// three lists the drawn frame grades or scrolls: probes, CPU sensors and the
// newest feed events. Each cut is named where the text alternative lives.
func TestPlainReportNamesWhatItsCapsHide(t *testing.T) {
	now := time.Now()
	snap := core.Snapshot{
		At:        now,
		Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}},
		Probes: []core.ProbeSample{
			{At: now.Add(-2 * time.Second), Model: "m", OK: true, TokPS: 1},
			{At: now.Add(-time.Second), Model: "m", OK: true, TokPS: 2},
			{At: now, Model: "m", OK: true, TokPS: 3},
			{At: now.Add(time.Second), Model: "m", OK: true, TokPS: 4},
		},
		Sys: &core.SysSample{MemTotal: 1000, MemUsed: 500},
	}
	for i := 0; i < 6; i++ {
		snap.Sys.Temps = append(snap.Sys.Temps, core.TempReading{Label: "Core", MilliC: 50000})
	}
	for i := 0; i < 10; i++ {
		snap.Agents = append(snap.Agents, core.AgentEvent{At: now, Agent: "a", OutputTokens: 1})
	}
	out := PlainTextFrame(Config{Version: "t"}, snap)
	for _, want := range []string{
		"+2 more probe(s) not listed",
		"+2 more sensor(s) not listed",
		"+2 earlier event(s) not listed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("plain report missing %q:\n%s", want, out)
		}
	}
	// At or under each cap no count line appears.
	small := snap
	small.Probes = snap.Probes[:2]
	small.Sys.Temps = snap.Sys.Temps[:shownCPUTemps]
	small.Agents = snap.Agents[:maxFeedEvents]
	if out := PlainTextFrame(Config{Version: "t"}, small); strings.Contains(out, "not listed") {
		t.Errorf("plain report counts hidden rows it did not hide:\n%s", out)
	}
}

// A lone probe has no span: the window fallback printed "over the last 0s"
// for the one honest measurement the report held.
func TestPlainSingleProbePeakNamesOneSample(t *testing.T) {
	now := time.Now()
	out := PlainTextFrame(Config{Version: "t", PollEvery: time.Second}, core.Snapshot{
		At:        now,
		Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}},
		Probes:    []core.ProbeSample{{At: now, Model: "m", OK: true, TokPS: 42}},
	})
	if !strings.Contains(out, "peak "+localeDecimal("42.0")+" tok/s (one probe)") {
		t.Errorf("single-probe peak misnamed:\n%s", out)
	}
	if strings.Contains(out, "over the last 0s") {
		t.Errorf("single-probe peak claims a zero-second window:\n%s", out)
	}
}

// On a pane too short for every engine row, the fold used to spend the last
// body rows on engines and cut the notice answering the press. The notice
// now takes the last row and the fold accounts for what it replaced.
func TestCompactStripKeepsNoticeAboveTheFold(t *testing.T) {
	m := New(Config{Version: "t", Prober: func() {}}, nil)
	m.w, m.h, m.ready = 40, 6, true
	m.snap = core.Snapshot{Providers: []core.ProviderSnapshot{{Label: "ollama", OK: true}}}
	next, _ := m.Update(keyMsg("t"))
	m = next.(Model)
	out := strip(m.renderMinimal())
	if !strings.Contains(out, "t: enlarge window") {
		t.Errorf("compact strip folded the notice answering the press:\n%s", out)
	}
	assertFitsPane(t, "compact strip with notice", out, 40, 6)
}
