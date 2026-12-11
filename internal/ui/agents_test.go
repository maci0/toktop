package ui

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

// Agent names arrive from the ingest endpoint (attacker-shaped: any local
// process able to reach the endpoint) and from agent definitions on disk.
// The agents-only view and the panel summary must pass them through the same
// terminal sanitizer feedLine uses, so an escape payload in a name can never
// reach the raw terminal.
func TestAgentSummarySanitizesNames(t *testing.T) {
	rates := []core.AgentRate{
		{Agent: "claude\x1b]52;c;QUJD\x07", TokPS: 12, Last: time.Now()},
		{Agent: "codex\x1b[2J", Tokens: 300, Last: time.Now()},
	}
	// The renderer must sanitize on its own: strip would remove the payload
	// whether or not it did, so the escape check reads the raw output.
	raw := agentSummary(rates)
	for _, b := range []byte{'\x1b', '\x07'} {
		if strings.ContainsRune(raw, rune(b)) {
			t.Errorf("agentSummary output contains control byte %#x:\n%q", b, raw)
		}
	}
	out := strip(raw)
	if !strings.Contains(out, "claude") || !strings.Contains(out, "codex") {
		t.Errorf("agentSummary lost visible names:\n%s", out)
	}
}

func TestRenderAgentsOnlySanitizesNames(t *testing.T) {
	m := New(Config{Version: "t"}, nil)
	m.snap = core.Snapshot{Agents: []core.AgentEvent{{
		At:           time.Now(),
		Agent:        "evil\x1b]0;pwned\x07agent",
		OutputTokens: 42,
	}}}
	m.w, m.h, m.ready = 100, 40, true
	m.clock = time.Now()
	raw := m.renderAgentsOnly()
	if strings.ContainsAny(raw, "\x1b\x07") {
		t.Errorf("agents-only view leaked escape bytes:\n%q", raw)
	}
	if out := strip(raw); !strings.Contains(out, "evil") {
		t.Errorf("agents-only view lost the visible name:\n%s", out)
	}
}

// The rate column must start at the same cell in every row. Padding by rune
// or byte counts (fmt width verbs, len) counts the ANSI bytes of styled
// cells and drifts whenever a name's visible width differs from either.
func TestAgentRowsAlignRateColumn(t *testing.T) {
	now := time.Now()
	ev := func(agent string, at time.Time) core.AgentEvent {
		return core.AgentEvent{At: at, Agent: agent, Kind: "turn", OutputTokens: 10}
	}
	events := []core.AgentEvent{
		ev("a", now.Add(-3*time.Second)), ev("a", now.Add(-2*time.Second)),
		ev("日本語エージェント", now.Add(-3*time.Second)), ev("日本語エージェント", now.Add(-2*time.Second)),
	}
	rows := agentRows(core.Summarize(events, now).Rates, now)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	rateCol := func(row string) int {
		before, _, ok := strings.Cut(row, "▲")
		if !ok {
			t.Fatalf("row lacks a rate cell: %q", strip(row))
		}
		return lipgloss.Width(before)
	}
	if got := rateCol(rows[0]); got != rateCol(rows[1]) {
		t.Errorf("rate columns misaligned: %d vs %d cells\n%s\n%s",
			got, rateCol(rows[1]), strip(rows[0]), strip(rows[1]))
	}
}

// feedLines renders the newest n events oldest-first, so the feed reads like
// a log tail; it must never reorder or drop within the tail.
func TestFeedLinesNewestLast(t *testing.T) {
	base := time.Now()
	var events []core.AgentEvent
	for i := range 6 {
		events = append(events, core.AgentEvent{
			// "evN", not a bare digit: every line starts with an
			// HH:MM:SS stamp, so a single-character agent name is
			// matched by the clock's own seconds field.
			At: base.Add(time.Duration(i) * time.Second), Agent: fmt.Sprintf("ev%d", i), Kind: "turn",
		})
	}
	lines := feedLines(events, 4, 80, false)
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4", len(lines))
	}
	for i, want := range []string{"ev2", "ev3", "ev4", "ev5"} {
		if got := strip(lines[i]); !strings.Contains(got, want) {
			t.Errorf("line %d = %q, want oldest-first event %s", i, got, want)
		}
	}
}

// Tokens an agent spends through a monitored engine must not raise the
// header/chart totals: the engine already reports them. Unattributed agents
// (cloud APIs, engines toktop is not watching) still add in.
func TestAggSkipsViaEngineTokens(t *testing.T) {
	now := time.Now()
	ev := func(agent string, dt time.Duration, out, prompt int64, via string) core.AgentEvent {
		return core.AgentEvent{
			At: now.Add(dt), Agent: agent, Kind: "turn",
			OutputTokens: out, PromptTokens: prompt, ViaEngine: via,
		}
	}
	s := core.Snapshot{
		Providers: []core.ProviderSnapshot{{OutTokPS: 100, InTokPS: 20}},
		Agents: []core.AgentEvent{
			ev("claude", -2*time.Second, 50, 80, "127.0.0.1:11434"),
			ev("claude", -time.Second, 50, 80, "127.0.0.1:11434"),
			ev("codex", -2*time.Second, 40, 10, ""),
			ev("codex", -time.Second, 40, 10, ""),
		},
	}
	out, in := aggBoth(s, core.Summarize(s.Agents, now))
	if out != 180 {
		t.Errorf("aggOut = %v, want 180 (engine 100 + codex 80, claude skipped)", out)
	}
	if in != 40 {
		t.Errorf("aggIn = %v, want 40 (engine 20 + codex 20, claude skipped)", in)
	}
}

// An agent that switches onto a monitored engine mid-window still
// contributes the tokens it spent before that. Last-ViaEngine-wins would
// drop the unattributed slice from the header the moment the last event
// is labelled via.
func TestAggCountsOwnTokensWhenAgentSwitchesOntoAnEngine(t *testing.T) {
	now := time.Now()
	s := core.Snapshot{
		Agents: []core.AgentEvent{
			{At: now.Add(-2 * time.Second), Agent: "claude", Kind: "turn",
				OutputTokens: 40, PromptTokens: 10},
			{At: now.Add(-time.Second), Agent: "claude", Kind: "turn",
				OutputTokens: 40, PromptTokens: 10},
			{At: now.Add(-500 * time.Millisecond), Agent: "claude", Kind: "turn",
				OutputTokens: 100, PromptTokens: 80, ViaEngine: "127.0.0.1:11434"},
		},
	}
	out, in := aggBoth(s, core.Summarize(s.Agents, now))
	if out != 80 {
		t.Errorf("aggOut = %v, want 80 (own 80 tok/s, via event skipped)", out)
	}
	if in != 20 {
		t.Errorf("aggIn = %v, want 20 (own 20 tok/s, via event skipped)", in)
	}
}

func TestAggAgentsOnlyUsesUnattributedRates(t *testing.T) {
	now := time.Now()
	s := core.Snapshot{Agents: []core.AgentEvent{
		{At: now.Add(-2 * time.Second), Agent: "claude", Kind: "turn", OutputTokens: 30, PromptTokens: 90},
		{At: now.Add(-time.Second), Agent: "claude", Kind: "turn", OutputTokens: 30, PromptTokens: 90},
	}}
	out, in := aggBoth(s, core.Summarize(s.Agents, now))
	if out != 60 {
		t.Errorf("aggOut = %v, want 60", out)
	}
	if in != 180 {
		t.Errorf("aggIn = %v, want 180", in)
	}
}

func TestAgentRowsShowPromptThinkingAndVia(t *testing.T) {
	now := time.Now()
	rates := []core.AgentRate{
		{Agent: "claude", TokPS: 12, Tokens: 2400, Prompt: 8100, Thinking: 400, Last: now},
		{Agent: "codex", Tokens: 18000, Prompt: 40000, Last: now, ViaEngine: "127.0.0.1:11434"},
	}
	rows := agentRows(rates, now)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	claude := strip(rows[0])
	for _, want := range []string{"claude", "tok/s", "▲" + localeDecimal("2.4k"), "▼" + localeDecimal("8.1k"), "400 think", "live"} {
		if !strings.Contains(claude, want) {
			t.Errorf("claude row missing %q:\n%s", want, claude)
		}
	}
	codex := strip(rows[1])
	for _, want := range []string{"codex", "via 127.0.0.1:11434", "▲" + localeDecimal("18.0k"), "▼" + localeDecimal("40.0k")} {
		if !strings.Contains(codex, want) {
			t.Errorf("codex row missing %q:\n%s", want, codex)
		}
	}
}

func TestAgentRowsSanitizeViaEngine(t *testing.T) {
	now := time.Now()
	rows := agentRows([]core.AgentRate{{
		Agent: "claude", Last: now, ViaEngine: "127.0.0.1:11434\x1b]52;c;QUJD\x07",
	}}, now)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if strings.Contains(rows[0], "\x07") || strings.Contains(rows[0], "\x1b]") {
		t.Errorf("via-engine leaked escape bytes:\n%s", rows[0])
	}
	if !strings.Contains(strip(rows[0]), "127.0.0.1:11434") {
		t.Errorf("via-engine lost the address:\n%s", strip(rows[0]))
	}
}

func TestRenderAgentsOnlyShowsDashboardChrome(t *testing.T) {
	now := time.Now()
	snap := core.Snapshot{
		Agents: []core.AgentEvent{
			{At: now.Add(-2 * time.Second), Agent: "claude", Kind: "turn",
				OutputTokens: 40, PromptTokens: 100},
			{At: now.Add(-time.Second), Agent: "claude", Kind: "turn",
				OutputTokens: 40, PromptTokens: 100},
		},
		Sys: &core.SysSample{MemTotal: 32 << 30, MemUsed: 16 << 30, Load1: 1.5},
	}
	out := strip(StaticFrame(Config{Version: "t"}, snap, 110, 36))
	for _, want := range []string{"1 agent", "tok/s", "THROUGHPUT", "output", "SYS", "AGENTS", "claude", "AGENT FEED"} {
		if !strings.Contains(out, want) {
			t.Errorf("agents-only dashboard missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "0/0 engines") {
		t.Errorf("agents-only dashboard still shows the engines-empty header:\n%s", out)
	}
}

// Agents-only used a stripped AGENT FEED that hid ingest death and the POST
// target the full dashboard already shows.
func TestAgentsOnlyFeedMirrorsIngestStatus(t *testing.T) {
	now := time.Now()
	snap := core.Snapshot{Agents: []core.AgentEvent{
		{At: now, Agent: "claude", Kind: "turn", OutputTokens: 40},
	}}
	live := New(Config{Version: "t", IngestAddr: "127.0.0.1:8420"}, nil)
	live.snap, live.w, live.h, live.ready, live.clock = snap, 110, 36, true, now
	if out := strip(live.renderAgentsOnly()); !strings.Contains(out, "POST http://127.0.0.1:8420/v1/events") {
		t.Errorf("agents-only live ingest lost the POST target:\n%s", out)
	}

	down := New(Config{Version: "t", IngestAddr: "127.0.0.1:8420"}, nil)
	down.snap, down.w, down.h, down.ready, down.clock = snap, 110, 36, true, now
	down.feedDown = "listener closed"
	out := strip(down.renderAgentsOnly())
	if strings.Contains(out, "POST http://127.0.0.1:8420") {
		t.Errorf("agents-only dead ingest still advertised:\n%s", out)
	}
	if !strings.Contains(out, "feed error") {
		t.Errorf("agents-only missing the feed-error badge after the feed died:\n%s", out)
	}
	// Retained events must not hide the reason behind the badge: the fleet
	// frame prints it above its rows, and this view printed it only into an
	// empty feed, so the moment that mattered — death after startup, with
	// events still on screen — left the badge with no cause anywhere.
	down.feedDown = "ingest stopped: listener closed"
	out = strip(down.renderAgentsOnly())
	for _, want := range []string{"ingest stopped: listener closed", "fix the cause named above"} {
		if !strings.Contains(out, want) {
			t.Errorf("agents-only dead feed with rows missing %q:\n%s", want, out)
		}
	}
	assertFitsPane(t, "agents-only degraded feed", down.renderAgentsOnly(), 110, 36)
}

func TestAgentsOnlyFrameFitsPane(t *testing.T) {
	now := time.Now()
	snap := core.Snapshot{
		Agents: []core.AgentEvent{
			{At: now.Add(-2 * time.Second), Agent: "日本語エージェント", Kind: "turn",
				OutputTokens: 40, PromptTokens: 100, Note: strings.Repeat("x", 80)},
			{At: now.Add(-time.Second), Agent: "日本語エージェント", Kind: "turn",
				OutputTokens: 40, PromptTokens: 100},
		},
		Sys: &core.SysSample{
			MemTotal: 32 << 30, MemUsed: 16 << 30,
			CPUModel: "Test CPU", OsName: "TestOS",
		},
	}
	for _, sz := range [][2]int{{62, 30}, {80, 32}, {110, 36}, {160, 44}} {
		w, h := sz[0], sz[1]
		assertFitsPane(t, fmt.Sprintf("%dx%d frame", w, h),
			StaticFrame(Config{Version: "t"}, snap, w, h), w, h)
	}
}

func TestAgentDenseHistSkipsViaEngine(t *testing.T) {
	end := time.Unix(1_700_000_010, 0)
	events := []core.AgentEvent{
		{At: end.Add(-time.Second), Agent: "claude", OutputTokens: 100, ViaEngine: "127.0.0.1:11434"},
		{At: end.Add(-time.Second), Agent: "codex", OutputTokens: 50},
	}
	got := agentDenseHist(events, true, end, 3, time.Second)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	// middle bucket is end-1s: only the unattributed 50 tokens, as 50 tok/s.
	if got[1] != 50 {
		t.Fatalf("hist = %v, want 50 tok/s from the unattributed event in the middle bucket", got)
	}
	if got[0] != 0 || got[2] != 0 {
		t.Fatalf("hist = %v, want zeros outside the event bucket", got)
	}
}

func TestNearestCadenceIndexFloorsNegatives(t *testing.T) {
	sec := time.Second
	half := 500 * time.Millisecond
	if got := nearestCadenceIndex(-half+time.Millisecond, sec); got != 0 {
		t.Errorf("just inside the first bucket = %d, want 0", got)
	}
	if got := nearestCadenceIndex(-half-time.Millisecond, sec); got != -1 {
		t.Errorf("just outside the first bucket = %d, want -1", got)
	}
	if got := nearestCadenceIndex(-sec-half, sec); got != -1 {
		t.Errorf("-1.5 cadences = %d, want -1 (tie rounds toward later)", got)
	}
	if got := nearestCadenceIndex(half, sec); got != 1 {
		t.Errorf("+0.5 cadences = %d, want 1 (tie rounds toward later)", got)
	}
	if got := nearestCadenceIndex(math.MaxInt64, sec); got != math.MaxInt {
		t.Errorf("max duration = %d, want math.MaxInt", got)
	}
	if got := nearestCadenceIndex(10*sec, 0); got != 0 {
		t.Errorf("zero cadence = %d, want 0", got)
	}
}

func TestAgentDenseHistExcludesEventsBeforeWindow(t *testing.T) {
	end := time.Unix(1_700_000_010, 0)
	// n=3, cadence=1s → start = end-2s. An event 0.6s before start is
	// outside the nearest-bucket window and must not inflate column 0.
	// Toward-zero duration division maps that offset onto index 0.
	events := []core.AgentEvent{
		{At: end.Add(-2*time.Second - 600*time.Millisecond), Agent: "codex", OutputTokens: 999},
		{At: end.Add(-time.Second), Agent: "codex", OutputTokens: 50},
	}
	got := agentDenseHist(events, true, end, 3, time.Second)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	if got[0] != 0 {
		t.Fatalf("hist = %v, event 0.6s before the window leaked into column 0", got)
	}
	if got[1] != 50 {
		t.Fatalf("hist = %v, want 50 tok/s in the middle bucket", got)
	}
}

// TestAggHistBothMatchesSingleDirection pins the pair builder to the
// single-direction aggHist it replaced in the stacked-pair and plain-peak
// callers: both grids must equal the per-direction results on a snapshot
// carrying engines and an agent feed.
func TestAggHistBothMatchesSingleDirection(t *testing.T) {
	s := perfSnap()
	outPair, inPair := aggHistBoth(s, core.HistoryLen, time.Second)
	for _, tc := range []struct {
		name string
		out  bool
		pair []float64
	}{
		{"out", true, outPair},
		{"in", false, inPair},
	} {
		want := aggHist(s, tc.out, core.HistoryLen, time.Second)
		if len(tc.pair) != len(want) {
			t.Fatalf("%s: pair len %d, want %d", tc.name, len(tc.pair), len(want))
		}
		for i := range want {
			if tc.pair[i] != want[i] {
				t.Fatalf("%s: grid[%d] = %v, want %v", tc.name, i, tc.pair[i], want[i])
			}
		}
	}
	if o, i := aggHistBoth(core.Snapshot{}, 10, time.Second); o != nil || i != nil {
		t.Fatalf("empty snapshot: pair = (%v, %v), want (nil, nil)", o, i)
	}
}

func TestAgentDenseHistRoundsHalfCadenceBeforeStartIntoColumnZero(t *testing.T) {
	end := time.Unix(1_700_000_010, 0)
	events := []core.AgentEvent{
		{At: end.Add(-2*time.Second - 400*time.Millisecond), Agent: "codex", OutputTokens: 80},
	}
	got := agentDenseHist(events, true, end, 3, time.Second)
	if got[0] != 80 {
		t.Fatalf("hist = %v, want 80 tok/s in column 0 (0.4s before start is nearer to start)", got)
	}
}

// 'a' swaps which side gets the panel estate: the engines keep the header,
// the shared throughput chart and the host strip, and the agents get the tall
// panel; pressing it again hands the panels back.
func TestAgentsFocusToggleSwapsEstate(t *testing.T) {
	now := time.Now()
	snap := core.Snapshot{
		Providers: []core.ProviderSnapshot{{Label: "ollama", Kind: core.KindOllama, OK: true,
			OutTokPS: 42, OutStamps: stamps(now.Add(-2*time.Second), 3, time.Second), OutHist: []float64{1, 2, 3}, Models: []core.ModelInfo{{Name: "llama3"}}}},
		Agents: []core.AgentEvent{
			{At: now.Add(-2 * time.Second), Agent: "claude", Kind: "turn", OutputTokens: 40},
			{At: now.Add(-time.Second), Agent: "claude", Kind: "turn", OutputTokens: 40},
		},
		Sys: &core.SysSample{MemTotal: 32 << 30, MemUsed: 16 << 30, Load1: 1.5},
	}
	m := New(Config{Version: "t", IngestAddr: "127.0.0.1:8420", Agents: true}, nil)
	m.snap, m.w, m.h, m.ready, m.clock = snap, 120, 40, true, now

	engines := strip(m.View())
	for _, want := range []string{"ENGINES", "ENGINE STATE", "AGENT FEED", "a agents"} {
		if !strings.Contains(engines, want) {
			t.Errorf("engines focus missing %q:\n%s", want, engines)
		}
	}

	pressKey(&m, "a")
	agents := strip(m.View())
	for _, want := range []string{"AGENTS", "THROUGHPUT", "SYS", "claude", "a engines"} {
		if !strings.Contains(agents, want) {
			t.Errorf("agents focus missing %q:\n%s", want, agents)
		}
	}
	for _, gone := range []string{"ENGINE STATE", "PROBES"} {
		if strings.Contains(agents, gone) {
			t.Errorf("agents focus still draws the %s panel:\n%s", gone, agents)
		}
	}

	pressKey(&m, "a")
	if back := strip(m.View()); !strings.Contains(back, "ENGINE STATE") {
		t.Errorf("second press did not restore the engines panels:\n%s", back)
	}
}

// A pane too small for the dashboard keeps the compact strip, which must not
// lead with missing engines on a run that asked for agents.
func TestMinimalAgentsViewDropsEngineComplaint(t *testing.T) {
	m := New(Config{Version: "t", Agents: true}, nil)
	m.w, m.h, m.ready = 44, 12, true
	out := strip(m.View())
	if !strings.Contains(out, "watching local agents") {
		t.Errorf("minimal --agents view lost the wait hint:\n%s", out)
	}
	if strings.Contains(out, "no inference engines detected") {
		t.Errorf("minimal --agents view still complains about engines:\n%s", out)
	}
}

// The agents focus draws the agents-only layout while engine data is present,
// at the scale the engine dashboard runs at: it must still fit the pane.
func TestAgentsFocusFrameFitsPane(t *testing.T) {
	snap := perfSnap()
	for _, sz := range [][2]int{{62, 30}, {80, 32}, {120, 40}, {200, 50}} {
		w, h := sz[0], sz[1]
		m := New(Config{Version: "t", IngestAddr: "127.0.0.1:8420", Agents: true}, nil)
		m.snap, m.w, m.h, m.ready, m.clock = snap, w, h, true, snap.At
		nm, _ := m.Update(keyMsg("a"))
		m = nm.(Model)
		assertFitsPane(t, fmt.Sprintf("%dx%d agents focus", w, h), m.View(), w, h)
	}
}

// A frame with no timeline has no present to measure an agent against.
// now.Sub(last) would then be a negative span of billions of years, every
// threshold comparison passes, and every agent reads "live" for a snapshot
// that knows nothing about when it was taken. The recency cell is dropped
// instead: silence about the present is not a claim about it. A stamp in the
// future is a sender clock running ahead, not an agent that just reported.
func TestAgentIdleRefusesAnUntimedFrame(t *testing.T) {
	real := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		now, last time.Time
		want      recency
	}{
		{"recent", real, real.Add(-time.Second), recencyLive},
		{"idle", real, real.Add(-90 * time.Second), recencyIdle},
		{"zero now", time.Time{}, real, recencyUnknown},
		{"zero last", real, time.Time{}, recencyUnknown},
		{"both zero", time.Time{}, time.Time{}, recencyUnknown},
		{"future last", real, real.Add(time.Minute), recencyIdle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if d, got := agentIdle(tc.now, tc.last); got != tc.want {
				t.Errorf("agentIdle = (%v, %v), want %v", d, got, tc.want)
			}
		})
	}
}

// The guard has to reach the rendered cells, not just the helper: --once
// --plain is the path that can be handed an unstamped snapshot, and it must
// not claim every agent is live.
func TestAgentRowsDropRecencyWithoutATimeline(t *testing.T) {
	rates := []core.AgentRate{{Agent: "claude", Tokens: 10, Last: time.Now()}}
	if row := strip(agentRows(rates, time.Time{})[0]); strings.Contains(row, "live") {
		t.Errorf("unstamped frame claimed a live agent:\n%s", row)
	}
}

// The recency cell is the rightmost column, so fixed-width columns spent on a
// rate that is 11 cells wide cut "● live" off a row on the narrowest legal
// dashboard. The columns are sized to their content; the row has to fit.
func TestAgentRowFitsTheNarrowestFeed(t *testing.T) {
	now := time.Now()
	rates := []core.AgentRate{{Agent: "claude", Tokens: 310, Prompt: 42000, Last: now}}
	w := minDashW - 4
	row := agentRows(rates, now)[0]
	if got := lipgloss.Width(row); got > w {
		t.Errorf("agent row is %d cells in a %d-cell panel:\n%s", got, w, strip(row))
	}
	if !strings.Contains(strip(row), "live") {
		t.Errorf("agent row lost its recency cell:\n%s", strip(row))
	}
}

// An engine-routed agent is named once. The row used to print a vague
// "via engine" in the rate cell and the address again beside the recency
// cell, so a reader saw the same attribution twice with different detail.
func TestAgentRowsNameEngineOnce(t *testing.T) {
	now := time.Now()
	rows := agentRows([]core.AgentRate{{
		Agent: "claude", Last: now, ViaEngine: "ollama",
	}}, now)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	got := strip(rows[0])
	if n := strings.Count(got, "via "); n != 1 {
		t.Errorf("engine named %d times, want once:\n%s", n, got)
	}
	if !strings.Contains(got, "live") {
		t.Errorf("recency cell lost to the attribution:\n%s", got)
	}
}

// The same rule on the compact strip, which the row renderer above is the
// model for. It used to append the engine after the rate, so a via-engine
// agent read "12.3k tok/s via ollama" there and "via ollama" everywhere else.
func TestAgentMiniLineNamesEngineOnce(t *testing.T) {
	got := strip(agentMiniLine(core.AgentRate{
		Agent: "claude", Tokens: 5000, TokPS: 12.3, ViaEngine: "ollama",
	}))
	if n := strings.Count(got, "via "); n != 1 {
		t.Errorf("engine named %d times, want once:\n%s", n, got)
	}
	if strings.Contains(got, "tok/s") {
		t.Errorf("line still carries the rate the engine already counts:\n%s", got)
	}
	if !strings.Contains(got, "claude via ollama") {
		t.Errorf("mini line lost the engine attribution:\n%s", got)
	}
}

// The same rule in the linear report's AGENTS block, which the TUI and the
// plain frame must agree about.
func TestPlainAgentsNameEngineOnce(t *testing.T) {
	now := time.Now()
	out := PlainTextFrame(Config{Version: "t", Agents: true}, core.Snapshot{
		At: now,
		Agents: []core.AgentEvent{{
			At: now.Add(-time.Second), Agent: "claude", Kind: core.AgentKindTurn,
			OutputTokens: 900, PromptTokens: 4000, ViaEngine: "ollama",
		}},
	})
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "via engine") {
			t.Errorf("line kept the vague duplicate attribution:\n%s", line)
		}
	}
	if !strings.Contains(out, "claude via ollama") {
		t.Errorf("AGENTS block lost the engine attribution:\n%s", out)
	}
}

func TestAgentCountLabel(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want string
	}{
		{0, "0 agents"}, {1, "1 agent"}, {2, "2 agents"}, {12, "12 agents"},
	} {
		if got := agentCountLabel(tc.n); got != tc.want {
			t.Errorf("agentCountLabel(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

// Retained events that aged out of the rate window are still in the feed
// below the AGENTS panel, so the panel cannot claim to be waiting for a
// first report beside rows that already arrived. It names the idle state
// and how it resumes; a run that never saw an event keeps "waiting".
func TestAgentsOnlyIdleNotWaiting(t *testing.T) {
	now := time.Now()
	stale := []core.AgentEvent{{At: now.Add(-time.Hour), Agent: "a1", Kind: "turn", PromptTokens: 10, OutputTokens: 5}}
	for _, w := range []int{minDashW, 90, 110} {
		m := New(Config{Version: "t", Agents: true}, nil)
		m.w, m.h, m.ready = w, 36, true
		m.snap = core.Snapshot{At: now, Agents: stale}
		out := strip(m.View())
		if !strings.Contains(out, "agents idle") || !strings.Contains(out, "turn resumes") {
			t.Errorf("w=%d stale agents panel missing idle guidance:\n%s", w, out)
		}
		if strings.Contains(out, "waiting for an agent to report tokens") {
			t.Errorf("w=%d stale agents panel still says waiting beside feed rows:\n%s", w, out)
		}
		if lipgloss.Width(out) > w {
			t.Errorf("w=%d frame exceeds pane:\n%s", w, out)
		}
	}
	m := New(Config{Version: "t", Agents: true}, nil)
	m.w, m.h, m.ready = 90, 36, true
	m.snap = core.Snapshot{At: now}
	if out := strip(m.View()); !strings.Contains(out, "waiting for an agent to report tokens") {
		t.Errorf("no-events agents panel lost its waiting line:\n%s", out)
	}
}
