package ui

// The agent event feed and its title.

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

func (m Model) renderFeed() string {
	w := m.w - 4
	_, _, feedIn := m.sectionHeights()
	now := m.snapNow()
	rates := m.agentRates()
	rows := agentRows(rates, now)
	statsN := 0
	if len(rows) > 0 && feedIn > 0 {
		// Half the feed, at least one row, so the stats leave room for the
		// event rows below them whenever the panel is tall enough for both.
		statsN = min(len(rows), max(feedIn/2, 1))
	}
	var lines []string
	// The title badge names the condition; this names the subsystem to fix,
	// and it is otherwise only on stderr, hidden under the alternate screen.
	// The empty feed and the agents view both print it (feedEmptyLines), and
	// a fleet frame whose feed is still producing rows printed the badge with
	// no reason anywhere on screen.
	if m.feedDown != "" {
		// SingleLine, as feedEmptyLines renders it: the reason arrives as its
		// producer's error text, and a newline left in it is a row the
		// dashboard reads as its own output.
		lines = append(lines, wrap(fgRun(cRed), clip(shorten(core.SingleLine(m.feedDown), w), w))) // styleBad run, memoized
	}
	// The stats take what the reason line left, and the event rows take what
	// is left of that: the panel's shortest split is two lines, so a feed
	// reporting a failure on a short frame shows the reason and no event row
	// at all, which is why the reason is drawn first. statsN is the number
	// actually drawn: the title counts against it, and a count it was not
	// given is a "+N more" that names rows nobody can see.
	// A dead feed reserves its remedy row here the way the agents view
	// prints it under its reason: this panel's rows otherwise fill it
	// exactly, so the reason printed with no next action anywhere — the
	// badge said down and nothing said what to do. A two-row panel keeps
	// reason plus one row instead, as before.
	remedyRows := 0
	if m.feedDown != "" && feedIn >= 3 {
		remedyRows = 1
	}
	if statsN > 0 {
		if room := feedIn - len(lines) - remedyRows; room > 0 {
			statsN = min(statsN, room)
			lines = append(lines, rows[:statsN]...)
		} else {
			statsN = 0
		}
	}
	rest := feedIn - len(lines) - remedyRows
	lines = append(lines, feedLines(m.snap.Agents, rest, w, m.simClock())...)
	if m.feedDown != "" && len(lines) < feedIn {
		lines = append(lines, dim("fix the cause named above, then q and restart toktop"))
	}
	if len(lines) == 0 {
		lines = append(lines, m.feedEmptyLines(w)...)
	}
	content := strings.Join(lines, "\n")
	return panel(m.feedTitle(w, statsN, len(rows), rates), content, w, feedIn)
}

// feedTitle is the AGENT FEED heading. A panel title is not clipped by the
// panel, and JoinVertical pads every other block out to the widest one, so
// an over-wide title here silently stretches the whole frame past the pane.
// Optional parts are therefore added only while they fit, most useful first.
func (m Model) feedTitle(w, statsN, nRows int, rates []core.AgentRate) string {
	title := "AGENT FEED"
	add := func(part string) {
		if widthOf(title)+widthOf(part) <= w {
			title += part
		}
	}
	if m.paused {
		// The badge every other view prints, glyph included: the header, the
		// compact strip, the empty card and the plain report all spell a paused
		// frame "‖ PAUSED", and this title spelled it a fourth way in
		// parentheses. Two spellings of one state is a state a reader has to
		// learn twice.
		add("  " + wrap(fgRun(cYellow), "‖ PAUSED")) // styleWarn run, memoized
	}
	if m.feedDown != "" {
		// Not "ingest down": the feed channel carries whatever took the agent
		// event stream down, and a bad engine address reaches it beside a
		// perfectly healthy ingest endpoint. The badge names the condition,
		// not the subsystem the message itself identifies. A collector
		// death is not a feed error at all: the numbers froze, so the
		// badge says so (feedBadge) rather than blaming the feed panel.
		add("  " + wrap(fgRun(cRed), feedBadge(m.feedDown))) // styleBad run, memoized
	}
	if statsN == 0 {
		if s := agentSummary(rates); s != "" {
			add("  " + s)
		}
	} else if statsN < nRows {
		add(moreMarker(title, w, nRows-statsN))
	}
	if m.feedDown == "" && m.cfg.IngestAddr != "" {
		// Sanitized like every other render of this address (renderEmpty,
		// PlainTextFrame): a control character in a panel title is a row the
		// frame reads as its own output, and the title is not width-clipped
		// by panel(), so it also stretches every row below it.
		add(dim("  ← POST http://" + core.SanitizeText(m.cfg.IngestAddr) + "/v1/events"))
	}
	return title
}

// feedEmptyLines is the empty AGENT FEED body: which knob fills this panel
// is invisible from a bare "empty", and a dead feed's reason is otherwise
// only on stderr, hidden under the alternate screen.
//
// The reason is rendered as it arrives. Every producer names its own
// subsystem (main sends "ingest stopped: …" and "agent watch failed: …"), so
// a prefix added here would name the ingest endpoint for a failure that has
// nothing to do with it, and send the operator to restart a dashboard whose
// endpoint is answering.
func (m Model) feedEmptyLines(w int) []string {
	if m.feedDown != "" {
		// SingleLine, not SanitizeText: the reason arrives as its producer's
		// error text, and a newline left in it becomes a row of the panel that
		// the dashboard reads as its own output.
		reason := clip(shorten(core.SingleLine(m.feedDown), w), w)
		return []string{wrap(fgRun(cRed), reason)} // styleBad run, memoized
	}
	// The panel title on the line above already carries the endpoint, so this
	// clause points at it rather than repeating the address.
	where := ""
	if m.cfg.IngestAddr != "" {
		where = "point your harness at the endpoint above"
	}
	// A form the column can show whole. The sentence names what to do in its
	// second clause, and clipping it there left the reader with "…are picked"
	// and no instruction, which is the one half of the sentence they needed.
	// The first form that fits wins; the longest is the fallback, clipped as
	// every panel line is when nothing fits.
	forms := feedEmptyForms(m.cfg, where)
	for _, f := range forms {
		if widthOf(f) <= w {
			return []string{dim(f)}
		}
	}
	return []string{dim(forms[0])}
}

// feedEmptyHint is the one sentence an empty agent feed carries. The dashboard
// panel and the linear report answer the same question about the same empty
// panel, and both used to spell it separately: the punctuation drifted, the
// wording drifted, and a reader who had seen both had no reason to expect the
// same advice in two shapes.
//
// It is the first of feedEmptyForms, the spelling the plain report takes: that
// report has no width to fit in.
func feedEmptyHint(cfg Config, where string) string {
	return feedEmptyForms(cfg, where)[0]
}

// feedEmptyForms is the empty agent feed's advice in every spelling a panel
// column can show, longest first. The short forms are not a rewording: they
// carry the same instruction, so a column too narrow for the sentence still
// ends on something the reader can act on rather than on half of one.
func feedEmptyForms(cfg Config, where string) []string {
	switch {
	case cfg.Agents:
		return []string{
			"no agent activity yet: agents running locally are picked up automatically",
			"no agent activity yet: local agents are picked up",
		}
	case where != "":
		return []string{
			"no agent activity yet: " + where,
			"no agent activity yet: POST to the endpoint above",
		}
	default:
		return []string{
			"no agent activity yet: run with --agents to watch coding agents on this machine",
			"no agent activity yet: run with --agents",
		}
	}
}

// feedBadge is the AGENT FEED title's failure badge for a recorded
// feedDown reason. A collector death shares the channel (its numbers
// froze; the feed may be fine), so it must not read "feed error":
// the badge names the frozen numbers instead. Every other reason
// keeps the existing badge and its tests.
func feedBadge(reason string) string {
	if strings.HasPrefix(reason, "collector stopped") {
		return "✗ numbers stopped"
	}
	return "✗ feed error"
}

// staleNote is the line every live view carries once the snapshot
// channel has closed: no new frame will arrive, so the last numbers
// stopped updating and the frame must say so instead of freezing as
// if live. The plain report spells the same words unstyled
// (renderPlain); the compact strip clips the styled line (renderMinimal).
func (m Model) staleNote() string {
	if !m.snapClosed {
		return ""
	}
	return "✗ numbers stopped; press q and restart toktop"
}

// withStale prefixes the stale line to a drawn frame that composes as
// body + footer, so the line always lands just above the footer row
// (composeFrame pads the body above it). Help is not routed through
// here: it replaces the frame, and the stale line returns with the
// dashboard when the box closes.
func (m Model) withStale(body string) string {
	if line := m.staleNote(); line != "" {
		return wrap(fgRun(cRed), shorten(line, max(m.w, 1))) + "\n" + body // styleBad run, memoized
	}
	return body
}

// kindMarks is each event kind's glyph, color and word. The word is the
// non-color, non-glyph channel: a screen reader announces the glyphs as
// punctuation or drops them, and a color-blind reader cannot separate
// them, so the plain report's kind word rides in the drawn row too
// (WCAG 1.4.1 Use of Color, 1.1.1). A kind missing from the table reads
// as dim with a middot and its own sanitized word rather than being
// dropped.
// The color, not the style: feedLine wraps through fgRun's memoized run
// (the same bytes the style's Render wrote), so a row's kind word costs a
// concatenation instead of a Style.Render. styleOK and friends remain the
// plain-profile spelling elsewhere; fgRun resolves to an empty run on a
// colorless profile exactly as their Render does.
var kindMarks = map[string]struct {
	icon  string
	word  string
	color lipgloss.Color
}{
	core.AgentKindTurn:  {"▸", core.AgentKindTurn, cGreen},
	core.AgentKindTool:  {"⚙", core.AgentKindTool, cCyan},
	core.AgentKindError: {"✗", core.AgentKindError, cRed},
	core.AgentKindNote:  {"✎", core.AgentKindNote, cYellow},
}

// feedLines renders the newest n events oldest-first, so a feed panel reads
// top down like a log tail with the newest line at the bottom. sim is the
// model's simulated-timeline flag (see displayTime): feedLine stamps in the
// timeline's own zone when it holds, the viewer's zone otherwise.
func feedLines(events []core.AgentEvent, n, w int, sim bool) []string {
	if n <= 0 || len(events) == 0 {
		return nil
	}
	out := make([]string, 0, min(n, len(events)))
	for _, ev := range events[max(len(events)-n, 0):] {
		out = append(out, clip(feedLine(ev, sim), w))
	}
	return out
}

func feedLine(ev core.AgentEvent, sim bool) string {
	mark := kindMarks[ev.Kind]
	if mark.icon == "" {
		mark = struct {
			icon  string
			word  string
			color lipgloss.Color
		}{"·", core.SingleLine(ev.Kind), cDim}
	}
	icon, word, col := mark.icon, mark.word, mark.color
	name := shorten(core.SingleLine(ev.Agent), 16)
	// ▲ output / ▼ prompt, same directions as the header rates. Output
	// first so a feed row scans like the header: out, then in.
	tok := fmt.Sprintf("▲%s ▼%s", fmtCount(ev.OutputTokens), fmtCount(ev.PromptTokens))
	if ev.ThinkingTokens > 0 {
		tok += " think " + fmtCount(ev.ThinkingTokens)
	}
	parts := []string{
		// Event timestamps come from external senders and may carry any
		// zone (or none, which decodes as UTC); render the viewer's clock
		// on a live run, and the timeline's own zone on a simulated one,
		// so a replayed feed reads the same bytes in every zone.
		dim(fmtClock(displayTime(ev.At, sim))),
		// The kind word rides after the name, styled as the glyph is:
		// glyph + color alone left the kind to color and to glyphs a
		// screen reader skips, where the plain report already spelled
		// turn/tool/error/note.
		wrap(fgRun(col), icon+" "+name+" "+word),
		dim(shorten(core.SingleLine(ev.Model), 20)),
		tok,
	}
	if ev.ViaEngine != "" {
		parts = append(parts, dim("via "+shorten(core.SingleLine(ev.ViaEngine), 18)))
	}
	if ev.Note != "" {
		parts = append(parts, wrap(fgRun(cYellow), shorten(core.SingleLine(ev.Note), 28))) // styleWarn run, memoized
	}
	return strings.Join(parts, "  ")
}
