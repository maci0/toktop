package ui

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

// maxSummaryAgents is how many agents fit on the panel-title summary line
// before the rest collapse into a count.
const maxSummaryAgents = 3

// Frame widths below which each AGENTS title hint is dropped, because adding
// it would stretch the title past the pane. The local hint names the session
// logs and is the longer of the two, so it needs the wider frame.
const (
	localHintMinW  = 78
	ingestHintMinW = 56
)

// agentLiveWindow is how recently an agent must have reported for its recency
// cell to read "live" rather than an idle span. Below it the idle string would
// render as "idle 0s", which reads as stalled rather than current.
const agentLiveWindow = 3 * time.Second

// agentIdle is how long ago an agent last reported, and how that recency
// should read: recencyLive inside agentLiveWindow, recencyIdle past it, and
// recencyUnknown when the frame cannot say.
//
// A zero on either side is unknown: a snapshot with no At, which --once can
// receive from a caller that did not stamp one, measures every agent against
// a span of billions of years, negative, and every threshold comparison passes,
// so the whole feed would read live for a frame that knows nothing about the
// present. A last stamped in the future is a sender whose clock runs ahead, not
// an agent that just reported, so it is idle at zero rather than live.
func agentIdle(now, last time.Time) (time.Duration, recency) {
	if now.IsZero() || last.IsZero() {
		return 0, recencyUnknown
	}
	d := now.Sub(last)
	switch {
	case d < 0:
		return 0, recencyIdle
	case d < agentLiveWindow:
		return d, recencyLive
	default:
		return d, recencyIdle
	}
}

// How an agent's recency cell reads. The three states are distinct because
// "recent" and "not recent" are claims about a timeline, and having no timeline
// is a third thing that must not be reported as either.
type recency uint8

const (
	recencyUnknown recency = iota
	recencyLive
	recencyIdle
)

// agentCountLabel spells an agent count, so the header, the compact strip and
// the linear report cannot disagree about "1 agent" against "1 agents".
// The count itself goes through fmtInt: under an Arabic-Indic numeric
// locale "2 agents" beside Arabic-digit rates would mix scripts in one row.
func agentCountLabel(n int) string {
	if n == 1 {
		return fmtInt(1) + " agent"
	}
	return fmtInt(int64(n)) + " agents"
}

// agentSummary renders the rates as one line, for a panel title.
func agentSummary(rates []core.AgentRate) string {
	if len(rates) == 0 {
		return ""
	}
	parts := make([]string, 0, len(rates))
	for i, r := range rates {
		if i == maxSummaryAgents {
			parts = append(parts, dim("+"+fmtInt(int64(len(rates)-maxSummaryAgents))+" more"))
			break
		}
		// Agent names arrive from the ingest endpoint and agent definitions
		// on disk; they pass the terminal sanitizer like every other
		// untrusted field (feedLine does the same at render time).
		name := core.SingleLine(r.Agent)
		cell := wrap(valueFgRun(cText), name)
		switch {
		case r.ViaEngine != "":
			cell += " " + dim("via "+shorten(core.SingleLine(r.ViaEngine), 16))
		case r.TokPS > 0:
			cell += " " + wrap(fgRun(cGreen), fmtRate(r.TokPS)) + dim(" tok/s") // styleOK run, memoized
		default:
			// Measured tokens, but not yet a rate: say so rather than showing 0.
			cell += " " + dim(fmtCount(r.Tokens)+" tok")
		}
		parts = append(parts, cell)
	}
	return strings.Join(parts, dim("  ·  "))
}

// Column floors for the agent table: the narrowest a column is worth keeping so
// a short row still reads as a table. The columns grow to whatever the rows
// actually hold, so the recency cell at the right is not the one a narrow pane
// pays for: fixed widths spent 22 cells on a rate that is 11 wide, and the row
// was cut before the "● live" the reader is scanning for.
const (
	agentNameMin   = 10
	agentRateMin   = 12
	agentTokensMin = 8
)

// agentNameMax caps the name column. The columns are sized to their widest
// cell, so one long session name spends its whole length there and padBlock
// cuts the recency cell off the right edge, which is the reading the column
// floors above exist to protect. The cap is the same one feedLine already
// shortens an event's agent name to, so a name is never spelled at two
// lengths in the two tables that carry it.
const agentNameMax = 16

// agentRows lays out one row per agent: name, rate, tokens, recency. Cells
// are padded by visible cells (padTo/padStart), never %-Ns width verbs:
// styled cells carry ANSI bytes whose rune counts would skew the columns.
func agentRows(rates []core.AgentRate, now time.Time) []string {
	names := make([]string, len(rates))
	rateCells := make([]string, len(rates))
	tokCells := make([]string, len(rates))
	sinceCells := make([]string, len(rates))
	nameW, rateW, tokW := agentNameMin, agentRateMin, agentTokensMin
	for i, r := range rates {
		names[i] = shorten(core.SingleLine(r.Agent), agentNameMax)
		// Engine-routed tokens are already counted by the engine, so the row
		// names the engine where the rate would go and does not also print it
		// again beside the recency cell. agentSummary, agentMiniLine, feedLine
		// and the plain report all name it once; this row used to print a vague
		// "via engine" here and the address over there.
		rate := dim("no rate yet")
		switch {
		case r.ViaEngine != "":
			rate = dim("via " + shorten(core.SingleLine(r.ViaEngine), 18))
		case r.TokPS > 0:
			rate = wrap(valueFgRun(heatColor(core.Clamp01(r.TokPS/60))),
				"▲ "+fmtRate(r.TokPS)+" tok/s")
		}
		tok := dim("▲" + fmtCount(r.Tokens))
		if r.Prompt > 0 {
			tok += dim(" ▼" + fmtCount(r.Prompt))
		}
		if r.Thinking > 0 {
			tok += dim(" " + fmtCount(r.Thinking) + " think")
		}
		var since string
		switch d, how := agentIdle(now, r.Last); how {
		case recencyLive:
			since = wrap(fgRun(cGreen), "● live") // styleOK run, memoized
		case recencyIdle:
			since = dim("idle " + fmtDur(d))
		default:
			// The empty cell a snapshot with no usable instant used to leave
			// reads as a missing value, and it is a third state: agentIdle
			// separates "not recent" from "no timeline to judge against", so
			// the row has to as well.
			since = dim("time unknown")
		}
		rateCells[i], tokCells[i], sinceCells[i] = rate, tok, since
		nameW = max(nameW, widthOf(names[i]))
		rateW = max(rateW, widthOf(rate))
		tokW = max(tokW, widthOf(tok))
	}
	out := make([]string, 0, len(rates))
	for i := range rates {
		out = append(out, "  "+padTo(wrap(valueFgRun(cText), names[i]), nameW)+
			"  "+padTo(rateCells[i], rateW)+"  "+padStart(tokCells[i], tokW)+"  "+sinceCells[i])
	}
	return out
}

// agentMiniLine is the compact-strip counterpart of one agentRows cell.
func agentMiniLine(r core.AgentRate) string {
	// Same order as agentSummary, agentRows, feedLine and the plain report:
	// an engine-routed agent is named where the rate would go, never in
	// addition to it. The engine's own row already counts those tokens.
	name := core.SingleLine(r.Agent)
	line := wrap(valueFgRun(cText), name) + " "
	switch {
	case r.ViaEngine != "":
		line += dim("via " + shorten(core.SingleLine(r.ViaEngine), 16))
	case r.TokPS > 0:
		line += fmtRate(r.TokPS) + " tok/s"
	default:
		line += dim(fmtCount(r.Tokens) + " tok")
	}
	return line
}

// renderAgentsOnly is the agents view: a machine with agents but no engines
// gets it automatically, and `a` reaches it with engines present. The same
// dashboard chrome (header, throughput, host strip) with the agents
// themselves in place of the backend panels. It is a real dashboard, not a
// placeholder, because for someone driving claude or codex all day this is
// the whole picture.
func (m Model) renderAgentsOnly() string {
	w := m.w - 4
	now := m.snapNow()
	rates := m.agentRates()
	_, midIn, feedIn := m.sectionHeights()

	rows := agentRows(rates, now)
	if len(rows) == 0 {
		// "Waiting" is only true when nothing has ever reported. Retained
		// events that have aged out of the rate window are visible in the
		// feed below this panel, so the same frame cannot claim to be
		// waiting for a first report beside rows that already arrived:
		// name the idle state and the way it resumes.
		if len(m.snap.Agents) > 0 {
			line := "  agents idle — no report in the rate window; a new turn resumes"
			if widthOf(line) > w {
				line = "  agents idle — a new turn resumes"
			}
			rows = append(rows, dim(line))
		} else {
			rows = append(rows, dim("  waiting for an agent to report tokens…"))
		}
	}

	// Optional parts join only while they fit: an over-wide title stretches
	// the whole frame past the pane (same rule as feedTitle).
	title := "AGENTS"
	add := func(part string) {
		if widthOf(title)+widthOf(part) <= w {
			title += part
		}
	}
	// Where the tokens come from, and only where that is true: the same view
	// is fed by the local session-log watch under --agents and by harness
	// events POSTed to the ingest endpoint without it, and the session-log
	// claim was wrong for the second. Each hint names the frame width below
	// which it would push the title past the pane, since the hint is longer
	// than the other by design.
	if m.cfg.Agents {
		if hint := dim("  local, read from their own session logs"); m.w >= localHintMinW {
			add(hint)
		}
	} else if m.cfg.IngestAddr != "" {
		if hint := dim("  from the ingest endpoint"); m.w >= ingestHintMinW {
			add(hint)
		}
	}
	// This view has no PROBES panel, so the title is where a probe lands: the
	// badge alone left p with no outcome anywhere on screen.
	if r := m.probeReadout(); r != "" {
		add("  " + r)
	}
	// The rows the row budget could not take, worded as the mid-row titles
	// word theirs: the same overflow marker from moreMarker, so one pane does
	// not spell the same count two ways.
	if hidden := len(rows) - midIn; hidden > 0 && midIn > 0 {
		add(moreMarker(title, w, hidden))
	}

	// The degraded-feed reason comes first, the way renderFeed puts it on a
	// fleet frame that still has rows: this view used to print it only into
	// an empty feed, so a dead stream behind retained events left the title
	// badge naming a failure whose cause — otherwise only on stderr, hidden
	// under the alternate screen — was nowhere on screen.
	var feed []string
	if m.feedDown != "" {
		feed = append(feed, m.feedEmptyLines(w)...)
	}
	// Reserve the remedy row on a panel tall enough to keep an event beside
	// it: the events otherwise fill the panel exactly and the remedy that
	// was printed "in the slack" never appeared. Same reserve renderFeed
	// keeps for the same reason.
	remedyRows := 0
	if m.feedDown != "" && feedIn >= 3 {
		remedyRows = 1
	}
	feed = append(feed, feedLines(m.snap.Agents, max(feedIn-len(feed)-remedyRows, 0), w, m.simClock())...)
	if m.feedDown != "" && len(feed) < feedIn {
		// The way out: this view has no setup card to carry it. It names no
		// subsystem: the remedy differs by cause, and the reason above
		// names the cause.
		feed = append(feed, dim("fix the cause named above, then q and restart toktop"))
	}
	if len(feed) == 0 {
		feed = append(feed, m.feedEmptyLines(w)...)
	}

	body := lipgloss.JoinVertical(lipgloss.Left,
		m.renderHeader(),
		"",
		m.renderCharts(),
		m.renderSystem(),
		panel(title, strings.Join(rows, "\n"), w, midIn),
		panel(m.feedTitle(w, 0, 0, nil), strings.Join(feed, "\n"), w, feedIn),
	)
	return composeFrame(m.withStale(body), m.renderFooter(), m.w, m.h)
}

// agentDenseHist buckets unattributed agent tokens onto a uniform cadence
// grid ending at `end`: each column is tok/s for that interval. Events marked
// ViaEngine are skipped; the engine's own history already carries them.
func agentDenseHist(events []core.AgentEvent, out bool, end time.Time, n int, cadence time.Duration) []float64 {
	if n <= 0 || cadence <= 0 || end.IsZero() {
		return nil
	}
	// The grid is allocated by its first in-window event, not up front:
	// timedSeries builds one per direction per frame and discards it whole
	// when no agent token lands in the window (an engine-only run with a
	// retained-but-stale feed), so the common empty answer costs a scan
	// and no allocation. Callers range the result, so nil and an all-zero
	// grid are the same answer there; agentDenseHist's contract test pins
	// the values, not the backing.
	start, ok := windowStart(end, n, cadence)
	if !ok {
		return nil
	}
	var grid []float64
	sec := cadence.Seconds()
	for _, ev := range events {
		if ev.ViaEngine != "" {
			continue
		}
		tok := ev.OutputTokens
		if !out {
			tok = ev.PromptTokens
		}
		if tok <= 0 {
			continue
		}
		idx := nearestCadenceIndex(ev.At.Sub(start), cadence)
		if idx < 0 || idx >= n {
			continue
		}
		if grid == nil {
			grid = make([]float64, n)
		}
		grid[idx] += float64(tok) / sec
	}
	return grid
}

// nearestCadenceIndex is the cadence-spaced slot nearest to offset d from the
// series origin. Go divides durations toward zero, so a negative remainder
// would otherwise land on the next slot up: an event 0.6s before the window
// start at 1s cadence would sit in column 0 instead of being out of range.
func nearestCadenceIndex(d, cadence time.Duration) int {
	if cadence <= 0 {
		return 0
	}
	half := cadence / 2
	if d > math.MaxInt64-half {
		return math.MaxInt
	}
	shifted := d + half
	q := shifted / cadence
	if shifted%cadence < 0 {
		q--
	}
	// q is a Duration, so the guard above already kept it inside the int range
	// a 64-bit int holds. Every release platform is 64-bit (see PLATFORMS in
	// the Makefile); a 32-bit build would need its own clamp here.
	return int(q)
}

// cadenceSpan is the range of cadence-spaced columns a sample at offset d from
// the series origin reaches: the first and the last column whose centre lies
// within half a cadence of it. Centres are a full cadence apart and the reach
// is half one either side, so the range spans at most two columns, and a
// sample exactly on a boundary is counted by both of them, as a scan of every
// column would have counted it.
//
// An offset no column can reach yields an empty range (first > last).
func cadenceSpan(d, cadence time.Duration) (first, last int) {
	if cadence <= 0 {
		return 0, -1
	}
	half := cadence / 2
	if d > math.MaxInt64-half || d < math.MinInt64+half {
		return math.MaxInt, math.MinInt
	}
	return int(ceilDivDuration(d-half, cadence)), int(floorDivDuration(d+half, cadence))
}

// ceilDivDuration divides rounding toward positive infinity. Go's integer
// division rounds toward zero, which is the floor of a positive quotient and
// the ceiling of a negative one, so only the positive side needs a nudge.
func ceilDivDuration(a, b time.Duration) time.Duration {
	q := a / b
	if a%b > 0 {
		q++
	}
	return q
}

// floorDivDuration divides rounding toward negative infinity. Go's integer
// division rounds toward zero, which would land a negative offset on the
// column above the one it belongs to.
func floorDivDuration(a, b time.Duration) time.Duration {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

// agentDenseHistBoth buckets both directions in one feed walk, so the
// stacked pair does not scan the retained feed twice. Either grid is
// allocated by its first in-window event, as in agentDenseHist; a grid with
// no in-window event stays nil, which callers treat as all-zero.
func agentDenseHistBoth(events []core.AgentEvent, end time.Time, n int, cadence time.Duration) (outGrid, inGrid []float64) {
	if n <= 0 || cadence <= 0 || end.IsZero() {
		return nil, nil
	}
	start, ok := windowStart(end, n, cadence)
	if !ok {
		return nil, nil
	}
	var outG, inG []float64
	sec := cadence.Seconds()
	for _, ev := range events {
		if ev.ViaEngine != "" {
			continue
		}
		if ev.OutputTokens <= 0 && ev.PromptTokens <= 0 {
			continue
		}
		idx := nearestCadenceIndex(ev.At.Sub(start), cadence)
		if idx < 0 || idx >= n {
			continue
		}
		if ev.OutputTokens > 0 {
			if outG == nil {
				outG = make([]float64, n)
			}
			outG[idx] += float64(ev.OutputTokens) / sec
		}
		if ev.PromptTokens > 0 {
			if inG == nil {
				inG = make([]float64, n)
			}
			inG[idx] += float64(ev.PromptTokens) / sec
		}
	}
	return outG, inG
}

func agentHistEnd(events []core.AgentEvent) time.Time {
	var end time.Time
	for _, ev := range events {
		if ev.ViaEngine != "" {
			continue
		}
		if ev.At.After(end) {
			end = ev.At
		}
	}
	return end
}
