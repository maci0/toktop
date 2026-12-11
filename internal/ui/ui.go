// Package ui renders the toktop dashboard.
package ui

import (
	"math"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

// Config wires the dashboard to its data source.
type Config struct {
	Version string
	Demo    bool
	// DemoSeed is the seed the demo source draws from, shown next to the
	// DEMO tag: a demo frame is reproducible from it, so the frame itself
	// has to say which run produced it.
	DemoSeed int64
	// DemoOrigin is the start of the simulated timeline: the pinned
	// --origin when one was given, else the instant the source started at
	// (cmd/toktop backfills it from the source clock and New seeds it from
	// Now), zero only for a Config no caller populated. Reported with the
	// seed so the two inputs a replay needs are both in the output.
	DemoOrigin time.Time
	IngestAddr string
	PollEvery  time.Duration // sampling cadence; anchors the chart timescale
	Prober     func()        // nil disables manual probing
	// Agents reports that local agent watching (--agents) is on: only then
	// may empty-feed guidance promise that running agents are picked up.
	Agents bool
	// FeedErr receives a message each time the agent event stream
	// degrades after startup: the ingest endpoint dying, or the agent watch
	// refusing to read a monitored engine's address. Every message names its
	// own subsystem, because it is rendered verbatim in the feed panel.
	// nil (or silent) means it is up: stderr is invisible under the alternate
	// screen, so without this in-band signal the UI would advertise a dead
	// endpoint forever, or silently double-count against a bad address.
	FeedErr <-chan string
	// Plain renders the live dashboard as the linear report PlainTextFrame
	// prints for --once, instead of the drawn frame (--plain without --once).
	// The drawn frame is braille charts, box-drawing panels and a side-by-side
	// mid-row: a screen reader announces the charts as floods of "braille
	// pattern dots" and reads the mid-row as interleaved column fragments, so
	// the product's primary view has no accessible form without this.
	Plain bool
	// Simulated reports that this run's stamps come from a caller-driven
	// timeline (SetNow / demo.Now), not the wall clock, so displayTime keeps
	// each stamp's own zone. It is the Config-carried half of simClock: a
	// --once or plain frame is rendered from Config alone, with no Model to
	// carry SetNow, so without it the plain feed localized a simulated stamp
	// and the same seed+origin drew different bytes in different zones.
	Simulated bool
	// Now overrides the clock for a one-shot frame (StaticFrame tick state):
	// the instant StaticFrame seeds its header clock with when the snapshot
	// carries no stamp. nil leaves it on DemoOrigin / wall time.
	Now func() time.Time
}

// Model is the bubbletea dashboard: it holds the newest snapshot, the
// viewport size and the transient state a frame cannot be rebuilt from
// (pause, help, which panel estate is in focus, a pending notice).
type Model struct {
	cfg    Config
	ch     <-chan core.Snapshot
	snap   core.Snapshot
	w, h   int
	ready  bool
	paused bool
	help   bool
	// helpScroll is the first key row the help box shows. A pane too short for
	// the whole reference scrolls it: the rows it cannot show are the flags at
	// the bottom, and clipping them left no key that could reach them.
	helpScroll int
	// helpNote is the one-press answer inside the help box ("end of the
	// list", a muted action key), drawn on the mute line. The box has no
	// footer notice slot, so without it a press at either end, or a
	// muted space/p, reads as a dropped keystroke.
	helpNote    string
	focusAgents bool // agents get the panel estate; engines keep header, charts, strip
	clock       time.Time
	// now is the clock a tick stamps itself with, nil when the dashboard runs
	// on wall time. A tick carries the instant bubbletea's timer woke at, which
	// is wall time even in a demo run, so an injected clock is what keeps the
	// header clock and the frames it draws on the same timeline. See SetNow.
	now func() time.Time
	// tickAt is the newest wall time bubbletea delivered, which keeps
	// advancing while clock is frozen by a pause. Timers that must keep
	// running read it, not clock: a notice timed against clock expires on
	// its very next tick once the frame has been paused for a while.
	tickAt          time.Time
	aggMax          float64
	aggLast         float64 // most recent aggregate output rate across engines
	chartCompressed bool
	probeReq        time.Time // manual probe awaiting its first result
	feedDown        string    // set once the agent event stream has degraded
	// snapClosed latches when the snapshot channel closes: no new frame
	// will ever arrive, so the last frame must stop reading as live.
	// Without it a dead collector leaves a frozen dashboard that only
	// the header clock (still ticking) moves on.
	snapClosed bool
	notice     string // one-shot explanation of a key that changed nothing
	noticeAt   time.Time
	// lastToggleAt stamps the last accepted toggle press (space, t, a,
	// ?/h close) on the tick clock; a repeat landing inside the window is
	// terminal auto-repeat of a held key, not a second intention, and
	// toggling twice read as the key doing nothing (WCAG 2.1.1). One stamp
	// for all toggles: a held key repeats its own spelling, so the next
	// press inside the window is that repeat.
	lastToggleAt time.Time
	// sum is the agent feed accounted once for the frame being drawn. The
	// header, charts, feed, footer and agents view each need a different
	// slice of it, and the feed holds up to AgentHistoryLen events, so
	// walking it per consumer cost five groupings and five NFC-normalized
	// maps a frame. View fills it; agentSum computes on demand for a
	// consumer called outside a frame. sumAt is the "now" it was taken at:
	// Summarize's window is relative to it, so a sum is only reusable while
	// the frame's own instant is the same one.
	sum   *core.AgentSummary
	sumAt time.Time
}

// New builds the dashboard model over a snapshot stream. ch carries the
// collector's frames; a frame that has not arrived yet is what the warm-up
// glyph stands in for, so the first render is never a frame of zeroes.
func New(cfg Config, ch <-chan core.Snapshot) Model {
	// The header clock only advances on ticks, so until the first one lands
	// (~1s in) it must show the launch time rather than a zero-value midnight.
	// A demo run launches at the pinned origin: the first frame a replay
	// draws has to read the same wall of simulated time as every frame after
	// it, not the wall clock of whichever machine is running the replay.
	// SetNow is what keeps the ticks themselves on that wall.
	var now time.Time
	switch {
	case cfg.Now != nil:
		now = cfg.Now()
	case !cfg.DemoOrigin.IsZero():
		now = cfg.DemoOrigin
	default:
		now = time.Now()
	}
	if cfg.Demo && cfg.DemoOrigin.IsZero() {
		// No origin was pinned in Config, but the run still started
		// somewhere: the instant its clock first read is the origin a
		// replay must be handed, so the model records it there for the
		// renderers that read DemoOrigin back (the JSON report).
		cfg.DemoOrigin = now
	}
	m := Model{cfg: cfg, ch: ch, chartCompressed: chartCompressedDefault, clock: now, tickAt: now}
	if cfg.Now != nil {
		m.now = cfg.Now
	}
	return m
}

// account summarizes the feed once and keeps the result with the instant it
// was taken at, so the next reader of the same frame reuses it instead of
// grouping and NFC-normalizing the feed again. A snapshot stamps its own At,
// so the instant is stable for the life of the frame; one with a zero stamp
// falls back to the UI clock, which ticks, and the sum is recomputed when it
// does.
func (m *Model) account() {
	if m.sum != nil && m.sumAt.Equal(m.snapNow()) {
		return
	}
	m.sum = nil
	m.sumAt = m.snapNow()
	if len(m.snap.Agents) == 0 {
		m.sum = new(core.AgentSummary)
		return
	}
	s := core.Summarize(m.snap.Agents, m.sumAt)
	m.sum = &s
}

// SetNow overrides the clock a tick stamps the header with. A tick message
// carries the instant bubbletea's own timer woke at, which is wall time on
// every run, so a demo or a test that pinned its timeline had its header clock
// jump off the simulated axis one second after launch while every frame it
// drew stayed on it. A nil fn restores the tick's own instant.
func (m *Model) SetNow(fn func() time.Time) { m.now = fn }

// instant is the time a tick lands on: the injected clock when one is set,
// otherwise the instant bubbletea delivered with the tick.
func (m Model) instant(tick time.Time) time.Time {
	if m.now == nil {
		return tick
	}
	return m.now()
}

// simClock reports whether this model's stamps are a simulated timeline (a
// demo run, or any run a caller drives through SetNow) rather than the
// viewer's wall clock. On a simulated timeline the display zone is the
// timeline's own, not the process zone: a replayed frame must read the same
// bytes on a machine in another zone, or the seed plus origin does not
// replay the run. A live run keeps the viewer's zone, under which feed
// stamps from senders in other zones already read. See displayTime.
func (m Model) simClock() bool {
	return m.cfg.Demo || m.cfg.Simulated || m.cfg.Now != nil || m.now != nil
}

// displayTime is the zone the header and feed stamps are rendered in: the
// stamp's own zone on a simulated timeline, the viewer's zone (Local) on a
// live one. The timeline's stamps carry the origin's zone — demo.NewSource
// stamps in the location of the origin it was handed, and a UTC origin
// formats in UTC — so the same seed and origin draw the same header on
// every machine. Local() here instead made the header the one field of a
// replayed frame that differed between two machines, and the header is the
// first field a diff names.
func displayTime(at time.Time, sim bool) time.Time {
	if sim {
		return at
	}
	return at.Local()
}

// noticeTTL is how long a "that key does nothing here" explanation stays on
// the footer line. Long enough to read: the notice answers a key that changed
// nothing on screen, so the reader has to look away from where they were
// looking and find the footer first. Short enough not to become the footer.
const noticeTTL = 6 * time.Second

// probeTimeout is how long the "probing…" marker waits for its first result
// before giving up, measured on the display clock so a paused frame holds the
// marker until it is resumed. Generous enough to cover a slow first token on a
// cold model.
const probeTimeout = 15 * time.Second

// toggleRepeatWindow is how soon after an accepted toggle a second press
// still counts as the terminal repeating a held key. Terminals start
// repeating after ~250-500ms and then every ~30-100ms; a deliberate
// double-tap to flip back is slower than the first repeat, so 400ms
// separates them. Classic-mode bubbletea reports no release event, so
// this stamp is the only repeat signal there is.
const toggleRepeatWindow = 400 * time.Millisecond

// toggleStamp records an accepted toggle on the tick clock (the display
// clock freezes while paused, and space is the toggle pause itself flips).
func (m *Model) toggleStamp() {
	m.lastToggleAt = m.tickAt
	if m.lastToggleAt.IsZero() {
		m.lastToggleAt = m.clock
	}
}

// toggleRepeat reports whether the press at hand repeats the toggle just
// accepted.
func (m Model) toggleRepeat() bool {
	if m.lastToggleAt.IsZero() {
		return false
	}
	at := m.tickAt
	if at.IsZero() {
		at = m.clock
	}
	return core.Age(at, m.lastToggleAt) < toggleRepeatWindow
}

// setNotice sets the transient footer explanation for a key press that had no
// effect. The footer hides keys with nothing to act on, but a user who
// remembers them from another run still presses them; silence reads as a
// dropped keystroke, and the reason is what they are missing. It is stamped
// on the tick clock, not the display clock, so a pause does not age it out
// before it has been read.
func (m *Model) setNotice(s string) {
	at := m.tickAt
	if at.IsZero() {
		at = m.clock
	}
	m.notice, m.noticeAt = s, at
}

// StaticFrame renders one snapshot for non-interactive output (--once).
func StaticFrame(cfg Config, s core.Snapshot, w, h int) string {
	m := New(cfg, nil)
	m.snap = s
	m.w, m.h = w, h
	m.ready = true
	m.clock = frameNow(s, time.Time{})
	// One account of the feed serves both the aggregate below and the View
	// about to be drawn, as the snapMsg path does.
	m.account()
	if agg, _ := aggBoth(s, m.agentSum()); agg > 0 {
		m.aggLast = agg
		m.aggMax = agg
	}
	return m.View()
}

type snapMsg core.Snapshot
type tickMsg time.Time

// feedDownMsg reports the agent event stream degraded after startup; the
// payload is the producer's own subsystem-prefixed message, rendered
// verbatim.
type feedDownMsg string

// feedClosedMsg reports that the feed channel itself was closed. The wait is
// not re-issued from it: a receive on a closed channel returns at once, so
// re-arming would spin a goroutine per frame for the rest of the run.
type feedClosedMsg struct{}

// snapClosedMsg reports that the snapshot channel itself closed. The wait
// is not re-issued from it: a receive on a closed channel returns at
// once, so re-arming would spin. It latches snapClosed so the frame can
// say it stopped (see staleNote in the draw paths) instead of freezing
// silently; bubbletea drops a nil message, so waitSnap must not return
// nil for this.
type snapClosedMsg struct{}

func waitSnap(ch <-chan core.Snapshot) tea.Cmd {
	return func() tea.Msg {
		snap, ok := <-ch
		if !ok {
			return snapClosedMsg{}
		}
		return snapMsg(snap)
	}
}

// waitFeedErr blocks until the feed dies; re-issued after each delivery so a
// restart-and-resignal cycle is still observed. A nil channel never fires.
//
// A closed channel yields feedClosedMsg rather than a nil tea.Msg: bubbletea
// drops a nil message, so the wait would never be re-issued and the dashboard
// would go silent about the feed for the rest of the run.
func waitFeedErr(ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		err, ok := <-ch
		if !ok {
			return feedClosedMsg{}
		}
		return feedDownMsg(err)
	}
}

func tickClock() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// windowTitle is the name the terminal gives this window: the title bar a
// window manager lists, the tab label, and the name a screen reader announces
// when focus moves onto the window.
//
// A terminal leaves that name to the shell, and a shell leaves it to whatever
// ran last: a screen-reader user moving between windows hears the name of a
// program they left, or of the shell that started this one, and nothing on
// screen says which is toktop. The frame's own text is no help there, because
// the alternative screen is repainted in place, so every focus move lands on
// the same wall of braille with no announcement that anything changed. The
// title is the one piece of the frame a screen reader reads without being
// pointed at it.
//
// The segments are the states a reader who arrives at the window cannot see:
// a demo frame's numbers are simulated, a paused frame is not moving, the
// agents view is not the engines view, the key reference is not the
// dashboard at all, and a frame whose numbers stopped is not live. They are
// appended in that order and cost nothing at rest. The stopped segment comes
// last for the same reason paused does: it is the state correction a reader
// arriving on a frozen frame needs, and it outranks the view they arrived in.
//
// The keys segment is the one that names a full-screen replacement. The help
// box covers the entire frame, and on the alternate screen covering it looks
// exactly like the dashboard repainting, so a screen reader was told nothing
// when the reference opened and nothing when it closed. Its own title line
// reads "KEYS", a bare fragment that does not say which program a reader
// arrived in, so the segment is what both names the overlay and marks the
// transition back.
func (m Model) windowTitle() string {
	title := "toktop"
	if m.cfg.Demo {
		title += " (demo)"
	}
	if m.help {
		title += " (keys)"
	}
	if m.focusAgents {
		title += " (agents)"
	}
	// Plain mode has no probing badge to answer a p press (the drawn
	// frame carries it in the PROBES title), so the pending probe is the
	// segment that says the key acted. Drawn mode never publishes it:
	// titleCmd goes out only where a state changes, and the badge already
	// says this on screen there.
	if m.cfg.Plain && !m.probeReq.IsZero() {
		title += " (probing)"
	}
	if m.paused {
		title += " (paused)"
	}
	// A dead feed is a second stopped state, listed before numbers
	// stopped: the badge names it on screen, but a screen reader hears
	// only this title on refocus, and without the segment a dead ingest
	// read as a live window whose numbers merely stopped changing.
	if m.feedDown != "" {
		title += " (feed down)"
	}
	if m.snapClosed {
		title += " (numbers stopped)"
	}
	return title
}

// titleCmd republishes windowTitle. Issued where the title's own state changes
// and nowhere else: a key that leaves the model alone leaves the terminal
// alone too, so a no-op key still returns no command.
func (m Model) titleCmd() tea.Cmd { return tea.SetWindowTitle(m.windowTitle()) }

// Init starts the header clock, the snapshot wait and, when the feed can
// degrade, the channel that reports it. Each waits in a goroutine bubbletea
// owns, so none of them blocks the first render. The window title goes out
// first, before the first frame paints a terminal that is still named after
// whatever ran in it before.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.titleCmd(), tickClock(), waitSnap(m.ch)}
	if m.cfg.FeedErr != nil {
		cmds = append(cmds, waitFeedErr(m.cfg.FeedErr))
	}
	return tea.Batch(cmds...)
}

// Update folds one message (keypress, tick, snapshot, resize) into the model.
// A snapshot taken while the frame is paused updates the probe results and
// nothing else, so pausing freezes the whole frame rather than only the
// header clock.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.ready = true
		return m, nil

	case tickMsg:
		at := m.instant(time.Time(msg))
		m.tickAt = at
		// A paused frame must be genuinely still: the header clock is the
		// only element that kept changing every second, churning the screen
		// for anyone pausing to read it with a screen reader or magnifier.
		if !m.paused {
			m.clock = at
		}
		// Engines that never answer (no known model yet, all down) would
		// leave the "probing…" marker up forever without this bail-out.
		// On the display clock, not wall time: a paused frame is meant to be
		// still, so the marker holds until the frame is resumed.
		probeExpired := false
		if !m.probeReq.IsZero() && core.Age(m.clock, m.probeReq) > probeTimeout {
			m.probeReq = time.Time{}
			probeExpired = true
			// The badge vanishing is the only sign a timed-out probe
			// gave, and it reads as the press having been dropped. Say
			// it timed out, on the footer line every inert key uses.
			// Stamped on the tick clock like setNotice, so the sweep
			// below sees a fresh stamp and cannot wipe it this tick.
			at2 := m.tickAt
			if at2.IsZero() {
				at2 = m.clock
			}
			m.notice, m.noticeAt = "p: probe timed out, no result in 15s; press p to retry", at2
		}
		// A notice is read, not watched: while paused the frame is frozen
		// on purpose, so the reader may still be reading a notice raised
		// just before the pause (WCAG 2.2.1 Timing Adjustable). Expiring
		// it on tickAt dropped it exactly when it could not be re-read.
		if !m.paused && !m.noticeAt.IsZero() && core.Age(at, m.noticeAt) >= noticeTTL {
			m.notice, m.noticeAt = "", time.Time{}
		}
		// The plain title carries the pending probe (see windowTitle), so
		// its expiry is a title change there and only there: drawn mode
		// clears the badge on screen and publishes nothing, as before.
		if probeExpired && m.cfg.Plain && !m.paused {
			return m, tea.Batch(m.titleCmd(), tickClock())
		}
		return m, tickClock()

	case feedDownMsg:
		// One failure slot, first reason wins: the channel carries every
		// subsystem (ingest, agent watch, collector), and a later line
		// must not overwrite the first cause with a consequential one, nor
		// rename a collector death a feed error in the badge. feedBadge
		// derives the badge from the stored text, so correcting the text
		// corrects every view without a second field to keep in step.
		// The first death also republishes the title (the feed-down
		// segment in windowTitle): it is the one status channel a screen
		// reader hears on refocus, and the badge alone would leave the
		// window sounding live while its feed is dead.
		if m.feedDown == "" {
			m.feedDown = string(msg)
			return m, tea.Batch(m.titleCmd(), waitFeedErr(m.cfg.FeedErr))
		}
		return m, waitFeedErr(m.cfg.FeedErr)

	case feedClosedMsg:
		// A closed channel with a reason already recorded keeps that
		// reason: "agent feed closed" would hide which subsystem died.
		// The latch republishes the title like snapClosedMsg below: the
		// feed-down segment is part of what a screen reader hears on
		// refocus, and a frame that stopped accepting events must not
		// keep the plain app name merely because no key was pressed.
		if m.feedDown == "" {
			m.feedDown = "agent feed closed"
			return m, m.titleCmd()
		}
		return m, nil

	case snapClosedMsg:
		// Latching closed changes what the title has to say (see
		// windowTitle): a reader who refocuses the window on the frozen
		// frame hears the shell's old name for it, so the stopped state
		// goes out with the latch, not only onto the next keypress.
		m.snapClosed = true
		return m, m.titleCmd()

	case snapMsg:
		in := core.Snapshot(msg)
		probeLanded := false
		// Sub, not After: probeReq is stamped on the tick clock and the
		// sample's At on the collector clock, and in production both carry
		// a monotonic reading, which After ignores. A forward NTP step
		// between the request and the landing would read the landed
		// sample as older than the request and never clear the marker;
		// Sub of two monotonic readings is the elapsed time the check
		// means. A sample stamped before the request (Sub <= 0) is a
		// pre-existing result, not this request's landing.
		if n := len(in.Probes); n > 0 && in.Probes[n-1].At.Sub(m.probeReq) > 0 {
			m.probeReq = time.Time{} // first result landed: hand over to it
			probeLanded = true
			if m.paused {
				m.snap.Probes = in.Probes
			}
		}
		if !m.paused {
			// Account the incoming frame's feed here, once: the aggregate
			// below needs it, and the View drawn for this same snapshot
			// needs it again for the header, charts, feed and agents view.
			// Summarize groups and NFC-normalizes every event in the feed,
			// so running it once per snapshot and handing View the result
			// halves that walk.
			sum := core.Summarize(in.Agents, frameNow(in, m.clock))
			agg, _ := aggBoth(in, sum)
			m.aggLast = agg
			if agg > m.aggMax {
				m.aggMax = agg
			}
			m.snap = in
			m.sum, m.sumAt = &sum, frameNow(in, m.clock)
		}
		// The plain pending-probe title segment clears with the result
		// (see the tickMsg expiry above): republish so the title stops
		// claiming a probe is in flight. Drawn mode publishes nothing.
		if probeLanded && m.cfg.Plain && !m.paused {
			return m, tea.Batch(m.titleCmd(), waitSnap(m.ch))
		}
		return m, waitSnap(m.ch)

	case tea.MouseMsg:
		// The wheel is the help list's native scroll input: every other
		// surface in a terminal scrolls with it, and a reader who wheels
		// over the box while the keys are the only live input reads the
		// press as dropped. Outside help there is no scrollable region
		// (the dashboard clips its panels to the pane), so the wheel
		// keeps the same named silence every unbound key gets there.
		ev := tea.MouseEvent(msg)
		if ev.Type != tea.MouseWheelUp && ev.Type != tea.MouseWheelDown &&
			ev.Button != tea.MouseButtonWheelUp && ev.Button != tea.MouseButtonWheelDown {
			return m, nil
		}
		down := ev.Button == tea.MouseButtonWheelDown || ev.Type == tea.MouseWheelDown
		if !m.help {
			m.notice, m.noticeAt = "", time.Time{}
			if down {
				m.setNotice("wheel down: not bound here; press ? for keys")
			} else {
				m.setNotice("wheel up: not bound here; press ? for keys")
			}
			return m, nil
		}
		// One wheel notch steps two rows: terminals fire several events
		// per notch, and one row per event reads as a laggy crawl.
		return m.updateHelpScroll(2, down)
	case tea.KeyMsg:
		key := msg.String()
		// An Alt-modified press names a different action than its plain
		// spelling ("alt+q" is not "q"): dispatching it as q would quit
		// mid-word for a user whose input method or switch device sends
		// Alt chords, and toggle repeats would flip state the press never
		// asked for (WCAG 2.1.1). Ctrl bindings below keep their spellings
		// ("ctrl+c"); every other chord falls to the unbound notice.
		if msg.Alt {
			if m.help {
				// The help box has no footer notice slot; its mute line
				// is where an unbound chord answers, or it reads as a
				// dropped keystroke inside the reference.
				m.helpNote = "muted here; " + helpKeyName(key) + " acts on the dashboard"
				return m, nil
			}
			m.setNotice(key + ": not bound here; press ? for keys")
			return m, nil
		}
		if m.help {
			// Opening help replaces the frame the notice was drawn on, so the
			// explanation would outlive its own screen and reappear on the
			// dashboard when the box closes.
			m.notice, m.noticeAt = "", time.Time{}
			return m.updateHelpKey(key)
		}
		// A notice describes the state the previous press found. The next
		// press changes that state, and a notice left standing says the
		// opposite of what is on screen: "enlarge window" beside a chart that
		// just toggled, "no engines to probe" beside a probe that ran. The
		// handlers below re-arm it when the press they take has nothing to
		// act on, so the explanation still answers the key it belongs to.
		m.notice, m.noticeAt = "", time.Time{}
		switch key {
		case "q", "Q", "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.focusAgents {
				m.focusAgents = false
				return m, m.titleCmd()
			}
			return m, tea.Quit
		case " ", "space":
			if m.toggleRepeat() {
				return m, nil
			}
			m.toggleStamp()
			m.paused = !m.paused
			return m, m.titleCmd()
		case "p", "P":
			// No engines: ProbeAll is a silent no-op and the PROBES panel
			// (where "probing…" lives) is absent. Say why rather than look dead.
			// Before the first snapshot there is nothing to probe either, but
			// "no engines" reads as a finished sweep; name the wait so the
			// press does not teach the wrong cause.
			switch {
			case !m.ready && len(m.snap.Providers) == 0 && len(m.snap.Agents) == 0:
				// No snapshot has landed yet (warm-up): "no engines to
				// probe" would teach the wrong cause for a frame that
				// has not swept at all.
				m.setNotice("p: still warming up; no snapshot to probe yet")
			case m.cfg.Prober == nil:
				m.setNotice("p: probing is not available in this run")
			case len(m.snap.Providers) == 0:
				m.setNotice("p: no engines to probe")
			case !m.probeReq.IsZero():
				// A terminal repeats a held key, and every dispatch is a real
				// generation on someone's engine. Without this the dashboard
				// queues one per repeat while the "probing…" badge on screen
				// says the press went nowhere: the key looks dropped and the
				// work still happens. The marker is the answer to the first
				// press, so the repeats are the ones that need saying.
				m.setNotice("p: already probing, wait for the result")
			default:
				// A command, not a bare goroutine: the program owns this
				// task's lifetime, so a held key (terminals repeat key
				// events) queues dispatches the program can account for
				// instead of spawning an untracked goroutine per press.
				//
				// Batched with the window title when the pending probe is
				// a new state a reader cannot see coming: on the drawn
				// frame the badge in the PROBES title carries it, but the
				// plain report has no such title to carry it, so the
				// title is the only line that says the press acted while
				// the report sits unchanged until the result lands.
				prober := m.cfg.Prober
				m.probeReq = m.clock
				dispatch := func() tea.Msg {
					prober()
					return nil // no result to fold back into the model
				}
				if m.cfg.Plain {
					return m, tea.Batch(m.titleCmd(), dispatch)
				}
				return m, dispatch
			}
			return m, nil
		case "t", "T":
			if m.cfg.Plain {
				m.setNotice("t: the text report has no chart")
				return m, nil
			}
			if !m.ready && len(m.snap.Providers) == 0 && len(m.snap.Agents) == 0 {
				m.setNotice("t: still warming up; no chart to retime yet")
				return m, nil
			}
			if len(m.snap.Providers) == 0 && len(m.snap.Agents) == 0 {
				m.setNotice("t: no throughput to plot yet")
				return m, nil
			}
			// The compact strip draws no chart, so flipping the timescale there
			// changes nothing on screen. Same rule as the hidden keys in
			// renderMinimal: say so rather than read as a dropped keystroke.
			if m.w < minDashW || m.h < minDashH {
				m.setNotice("t: enlarge window, the timescale has no chart here")
				return m, nil
			}
			if m.toggleRepeat() {
				return m, nil
			}
			m.toggleStamp()
			m.chartCompressed = !m.chartCompressed
			return m, nil
		case "a", "A":
			// Which side gets the panel estate. The other side keeps the
			// header, the shared throughput chart and the host strip, so the
			// frame never hides half the machine to show the other half.
			// Without engines the agents view is already the view.
			//
			// A focus left on agents stays undoable: the footer names the
			// engine side while engines remain, and the key keeps working
			// after they drop, so a can always get back out of a swap.
			if m.cfg.Plain {
				m.setNotice("a: the text report shows engines and agents together")
				return m, nil
			}
			if len(m.snap.Providers) == 0 && !m.focusAgents {
				// Two states share "no engines": the agents view, where the
				// press is inert because there is nothing to swap back to,
				// and the empty setup card, where the user is not on agents
				// at all and the card's own re-run advice is the answer.
				// (With --agents or retained events the card never draws:
				// draw hands those runs the agents view instead.)
				if len(m.snap.Agents) > 0 || m.cfg.Agents {
					m.setNotice("a: already on agents; no engines to swap back to")
				} else {
					m.setNotice("a: no engines or agents shown yet; see the setup steps above")
				}
				return m, nil
			}
			// The compact strip draws no panels to swap, so the focus flip
			// would change nothing on screen. Same rule as the hidden keys
			// in renderMinimal: say so rather than read as a dropped key.
			if m.w < minDashW || m.h < minDashH {
				m.setNotice("a: enlarge window, there are no panels to swap here")
				return m, nil
			}
			if m.toggleRepeat() {
				return m, nil
			}
			m.toggleStamp()
			m.focusAgents = !m.focusAgents
			return m, m.titleCmd()
		case "?", "h", "H":
			if m.toggleRepeat() {
				return m, nil
			}
			m.toggleStamp()
			m.help = !m.help
			// Reopening starts at the top: a reader who scrolled to the flags
			// and came back wants the list from its first row.
			m.helpScroll = 0
			// Opening is the other half of the same transition the dismissal
			// publishes: the reference covers the whole frame, so the title
			// says so rather than letting the repaint stand in for it.
			return m, m.titleCmd()
		default:
			// Unbound key (arrows, enter, F-keys, typos): silence reads as a
			// dropped keystroke, and the footer is already the place inert
			// p/t/a explain themselves. Name the key and the way out so the
			// next press has somewhere to go. Keys bubbletea cannot name
			// (String()=="") say so generically rather than printing "".
			if key == "" {
				m.setNotice("key not bound here; press ? for keys")
			} else {
				m.setNotice(key + ": not bound here; press ? for keys")
			}
			return m, nil
		}
	}
	return m, nil
}

// updateHelpKey folds one keypress into the open help box. Help is a
// full-screen replacement view: action keys must not act blind on the
// dashboard it covers (space silently paused mid-read, p fired real probe
// generations), so every key ends here, and only the dismiss, toggle and
// scroll keys are live.
func (m Model) updateHelpKey(key string) (Model, tea.Cmd) {
	// A held ?/h repeats inside the window the opening press stamped
	// (toggleRepeat): the repeat must not close the box that same press
	// opened, or the reference flashes away under the reader who held the
	// key a beat too long (WCAG 2.1.1). The dashboard stamps every toggle
	// it accepts; help closing here re-stamps via toggleStamp so a repeat
	// of the closing press cannot reopen it either.
	if (key == "?" || key == "h" || key == "H") && m.toggleRepeat() {
		return m, nil
	}
	switch key {
	case "q", "Q", "ctrl+c", "esc", "?", "h", "H", "enter":
		if key == "?" || key == "h" || key == "H" {
			m.toggleStamp()
		}
		m.help = false
		m.helpScroll = 0
		m.helpNote = ""
		// The box is a full-screen replacement, so leaving it is a state
		// change the title's own segments track: a screen reader that was
		// pointed at the reference has to be told the dashboard is back.
		return m, m.titleCmd()
	case "up", "ctrl+p", "left":
		// left is up's partner on a keyboard with no arrow-as-page: the
		// reference is a list read top to bottom, so the horizontal pair
		// pages it the way the vertical pair walks it (WCAG 2.1.1).
		return m.updateHelpScroll(1, false)
	case "down", "ctrl+n", "right":
		return m.updateHelpScroll(1, true)
	// Page keys move a window, not a row: on the pane that needs
	// scrolling at all, a row at a time is dozens of presses to reach
	// the flag list, and each press looks like the key was dropped.
	case "pgup":
		return m.updateHelpScroll(m.helpWindow(), false)
	case "pgdown":
		return m.updateHelpScroll(m.helpWindow(), true)
	// The ends are a jump, because the flags at the bottom of the list
	// are what a reader who had to scroll opened the box for.
	case "home":
		m.helpNote = ""
		if m.helpScroll <= 0 {
			m.helpNote = "top of the list"
		}
		m.helpScroll = 0
		return m, nil
	case "end":
		m.helpNote = ""
		if m.helpScroll >= m.helpScrollMax() {
			m.helpNote = "end of the list"
		}
		m.helpScroll = m.helpScrollMax()
		return m, nil
	default:
		// Action keys are muted here and the box says so, but a press that
		// names itself beats a mute line that has scrolled out of sight:
		// "q"/"?"/"esc" already close above, so anything reaching here
		// (space, p, t, a) had no effect.
		m.helpNote = "muted here; " + helpKeyName(key) + " acts on the dashboard"
	}
	// A scroll changes no title segment, so it publishes none: the title goes
	// out on the transitions that alter it, and on nothing else.
	return m, nil
}

// updateHelpScroll steps the help list by n rows, keeping the end-of-list
// feedback correct for every input that scrolls: the wheel, the arrows and
// the page keys all land here, so a wheel notch at the bottom answers the
// same way a down press does rather than reading as a dropped event.
func (m Model) updateHelpScroll(n int, down bool) (Model, tea.Cmd) {
	if n <= 0 {
		n = 1
	}
	if down {
		if m.helpScroll >= m.helpScrollMax() {
			m.helpNote = "end of the list"
		} else {
			m.helpNote = ""
			m.helpScroll = min(m.helpScroll+n, m.helpScrollMax())
		}
	} else {
		if m.helpScroll <= 0 {
			m.helpNote = "top of the list"
		} else {
			m.helpNote = ""
			m.helpScroll = max(m.helpScroll-n, 0)
		}
	}
	return m, nil
}

// helpKeyName spells an unbound-in-help key for the mute note. Space arrives
// as " "/"space"; everything else is the press's own name, sanitised to one
// line so pasted text cannot inject a second row into the box.
func helpKeyName(key string) string {
	if key == " " || key == "space" {
		return "space"
	}
	name := core.SingleLine(key)
	if name == "" {
		return "that key"
	}
	return name
}

// View draws one frame at the model's current size, over the palette's own
// backdrop. It is the one place every drawn path passes through, so it is
// where the frame gets its surface; the plain report is the exception and is
// left as bare text (see renderPlain).
func (m Model) View() string {
	if m.cfg.Plain {
		return m.draw()
	}
	return paintBackdrop(m.draw(), m.w)
}

// draw renders the frame's contents, with no surface of its own.
func (m Model) draw() string {
	// It fills the agent summary first, since the header, charts, feed and
	// agents view each read a different slice of it and the retained feed is
	// long enough that walking it per consumer shows up in a frame.
	// Help is a full-screen overlay: the warm-up hint advertises "?", so
	// a press before the first size must land, not set state no frame
	// draws. Render it as soon as the pane exists; renderHelp fits to
	// m.w/m.h below the minimum dashboard size.
	if m.help && m.w > 0 && m.h > 0 {
		m.account()
		return m.renderHelp()
	}
	if !m.ready {
		// The first frame has no footer yet, so say how to leave and where
		// the keys live: a reader who landed here on a slow first scrape
		// otherwise has no visible way out but guessing q. Graded like
		// minimalHint so a narrow pane still ends on a whole instruction.
		hint := ""
		if m.w > 0 {
			for _, f := range []string{" · q quit · ? help", " · q quit", ""} {
				if widthOf("top is warming up…")+widthOf(f) <= m.w {
					hint = f
					break
				}
			}
		}
		plain := "toktop is warming up…" + hint
		if m.notice != "" {
			// A warm-up press (p/t before any snapshot) answers here: the
			// frame has no footer, so without this the notice would be
			// set on a screen that cannot show it.
			plain += " · " + m.notice
		}
		if m.cfg.Plain {
			return "\n  " + plain
		}
		// Same glyph the probe panel uses for work in progress: the status
		// vocabulary stays monochrome terminal glyphs, no color emoji.
		line := wrap(fgRun(cYellow), "● "+plain) // styleWarn run, memoized
		if m.w > 0 {
			line = clip(line, m.w-3)
		}
		return "\n  " + line
	}
	// Account the agent feed once, before any consumer reads it.
	m.account()
	if m.help {
		return m.renderHelp()
	}
	if m.cfg.Plain {
		return m.renderPlain()
	}
	if m.w < minDashW || m.h < minDashH {
		return m.renderMinimal()
	}
	if len(m.snap.Providers) == 0 {
		// Agents reporting over the ingest endpoint are real activity even
		// without --agents, and a run that asked for --agents gets the agents
		// dashboard before the first event lands: the setup card complains
		// about engines nobody asked for, while the waiting panel says so
		// itself.
		if len(m.snap.Agents) > 0 || m.cfg.Agents {
			return m.renderAgentsOnly()
		}
		return m.renderEmpty()
	}
	if m.focusAgents {
		return m.renderAgentsOnly()
	}
	body := joinBlocks(
		m.renderHeader(),
		"",
		m.renderCharts(),
		m.renderSystem(),
		m.renderMidRow(),
		m.renderFeed(),
	)
	return composeFrame(m.withStale(body), m.renderFooter(), m.w, m.h)
}

// composeFrame pads body so the footer sits on the last row, then clips every
// line to the pane: bubbletea wraps an over-wide line and drags every row
// below it out of alignment. Concatenating the footer onto unpadded body
// made it ride the last content line.
func composeFrame(body, footer string, w, h int) string {
	gap := h - lipgloss.Height(body) - lipgloss.Height(footer) - 1
	if gap <= 0 {
		return clipBlock(body+"\n"+footer, w, -1)
	}
	// One concatenation instead of body+=pad then body+"\n"+footer (two
	// full-frame copies into fresh strings before clipBlock copies again).
	return clipBlock(body+strings.Repeat("\n", gap)+"\n"+footer, w, -1)
}

// clipBlock clips s to at most w visible columns and, when h >= 0, at most
// h rows. h < 0 means no row cap. Extra rows are dropped from
// the bottom so a header or title already on screen stays put.
func clipBlock(s string, w, h int) string {
	if h == 0 || w < 0 {
		return ""
	}
	// Stream lines into one buffer instead of Split + per-line clip +
	// Join: Split allocated a slice and a string per line, and Join copied
	// the whole frame into a fresh string, every frame. clip returns its
	// input unchanged when it already fits, so the common line is written
	// verbatim here.
	var out strings.Builder
	out.Grow(len(s))
	row := 0
	for ln := range strings.SplitSeq(s, "\n") {
		if h > 0 && row >= h {
			break
		}
		if row > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(clip(ln, w))
		row++
	}
	return out.String()
}

func upCount(providers []core.ProviderSnapshot) (up, total int) {
	for _, p := range providers {
		total++
		if p.OK {
			up++
		}
	}
	return up, total
}

func (m Model) lastProbe() (core.ProbeSample, bool) {
	if n := len(m.snap.Probes); n > 0 {
		return m.snap.Probes[n-1], true
	}
	return core.ProbeSample{}, false
}

// snapNow is the instant rate windows and idle spans use: the snapshot's
// own stamp when the collector filled one in, otherwise the header clock.
// The header clock itself stays on ticks so it still advances for the
// operator while a slow scrape holds At still.
func (m Model) snapNow() time.Time {
	return frameNow(m.snap, m.clock)
}

// frameNow is the instant a snapshot treats as "now": its own stamp when
// the collector filled one in, otherwise fallback (the UI clock). A zero
// fallback stays zero: wall time would slide --once/--plain agent windows
// against a clock the snapshot does not share.
func frameNow(s core.Snapshot, fallback time.Time) time.Time {
	if !s.At.IsZero() {
		return s.At
	}
	return fallback
}

// agentSum is the frame's agent summary, computed on demand for a consumer
// called outside View (a test, a direct render call).
func (m Model) agentSum() core.AgentSummary {
	if m.sum != nil {
		return *m.sum
	}
	return core.Summarize(m.snap.Agents, m.snapNow())
}

// agentRates is the frame's per-agent list, busiest first.
func (m Model) agentRates() []core.AgentRate { return m.agentSum().Rates }

// sumOwn adds up the unattributed agent rates a frame already accounted.
func sumOwn(own []core.AgentRate) (out, in float64) {
	for _, r := range own {
		out = addRate(out, r.TokPS)
		in = addRate(in, r.PromptPS)
	}
	return out, in
}

// aggBoth adds a feed summary's unattributed rates to the provider totals.
func aggBoth(s core.Snapshot, sum core.AgentSummary) (out, in float64) {
	for _, p := range s.Providers {
		out = addRate(out, p.OutTokPS)
		in = addRate(in, p.InTokPS)
	}
	aOut, aIn := sumOwn(sum.Own)
	return addRate(out, aOut), addRate(in, aIn)
}

// addRate adds one throughput reading to a running total without leaving the
// range a float64 can carry.
//
// Each reading is finite on its own: the parsers that produce them filter NaN
// and the infinities, and collector.rateOrZero drops the rest. Summing them is
// where the range is lost, though. A rate is a counter delta over an interval,
// and an interval can be short enough (a coalesced tick, a clock that stepped,
// a backend answering between two scrapes) that the quotient reaches the top
// of the float64 range; two such engines on one frame overflow the sum to
// +Inf. Nothing downstream can use that: encoding/json refuses to encode it,
// so JSONFrame returned an error and a --once --json run printed no report at
// all rather than the numbers it was asked for, and the drawn header and the
// plain report printed "+Inf tok/s" beside the engines that were measured fine.
//
// The two failures are answered differently. A sum that left the range
// saturates, sign and all: the total is past the point where any consumer of a
// tok/s figure would have told the two apart, and a finite total still renders
// and still serializes. A NaN sum is a corrupt reading rather than a large one
// and reads as no throughput, which is the same answer rateOrZero gives one
// interval's corrupt reading.
func addRate(sum, v float64) float64 {
	n := sum + v
	switch {
	case math.IsNaN(n):
		return 0
	case math.IsInf(n, 1):
		return math.MaxFloat64
	case math.IsInf(n, -1):
		return -math.MaxFloat64
	}
	return n
}

// aggIn is the header's input total: provider rates plus the feed's
// unattributed share, off the frame's own walk.
func (m Model) aggIn() float64 {
	_, in := aggBoth(m.snap, m.agentSum())
	return in
}

// uniqueAgents counts distinct agent names. The key is normalized like every
// other identity field in the UI (core.Summarize groups under NFC), so the
// same agent recorded as "café" both ways is one agent and the header agrees
// with the feed below it.
func uniqueAgents(events []core.AgentEvent) int {
	seen := map[string]bool{}
	for _, ev := range events {
		if ev.Agent != "" {
			seen[core.CanonicalAgent(ev.Agent)] = true
		}
	}
	return len(seen)
}

// aggHist sums every provider's history onto one absolute time grid of w
// columns ending at the newest sample anywhere. Every sample carries the
// instant it was taken, so engines that joined late, dropped out, or were
// scraped slowly cannot stretch or compress the visible window, and an engine
// that fell silent leaves a real gap rather than a fabricated one.
func aggHist(s core.Snapshot, out bool, w int, cadence time.Duration) []float64 {
	return aggHistOne(s, out, w, cadence)
}

// windowStart is the left edge of a w-column cadence grid ending at end: end
// minus w-1 cadences. The product is checked before it is formed: a window
// wider than a Duration can hold (a caller asking for more columns than the
// cadence admits) would wrap negative and place the grid's origin after its
// end, bucketing every sample onto the wrong columns, so it reports false
// and the caller answers with its empty grid, the same refusal
// nearestCadenceIndex and cadenceSpan give an offset no column can reach.
// Every production width (a terminal's columns, core.HistoryLen) at every
// validated cadence sits far inside the range; the check keeps the pure
// function's own contract honest for any caller.
func windowStart(end time.Time, w int, cadence time.Duration) (time.Time, bool) {
	if w <= 1 {
		return end, true
	}
	if cadence <= 0 || int64(w-1) > math.MaxInt64/int64(cadence) {
		return time.Time{}, false
	}
	return end.Add(-time.Duration(w-1) * cadence), true
}

// aggHistBoth builds both directions of the uniform aggregate in one
// pass over engines and one walk of the agent feed: engine histories are
// placed per direction as they are read, and agentDenseHistBoth splits
// the feed tokens by direction in a single scan. The stacked pair on the
// uniform timescale previously called aggHist twice, re-scanning the feed
// (agentHistEnd + agentDenseHist) and re-deriving the end instant per
// direction; both grids here share one end, matching the compressed
// path's timedSeriesPairEnd sharing.
func aggHistBoth(s core.Snapshot, w int, cadence time.Duration) (outGrid, inGrid []float64) {
	if w <= 0 || cadence <= 0 {
		return nil, nil
	}
	var end time.Time
	for i := range s.Providers {
		for _, out := range [2]bool{true, false} {
			vals, ts := historyOf(s.Providers[i], out)
			if len(vals) == 0 {
				continue
			}
			if last := lastSampleTime(ts, len(vals)); last.After(end) {
				end = last
			}
		}
	}
	if aend := agentHistEnd(s.Agents); aend.After(end) {
		end = aend
	}
	if end.IsZero() {
		return nil, nil
	}
	outGrid, inGrid = aggHistPairFromEnd(s, end, w, cadence)
	outAgent, inAgent := agentDenseHistBoth(s.Agents, end, w, cadence)
	for i, v := range outAgent {
		outGrid[i] += v
	}
	for i, v := range inAgent {
		inGrid[i] += v
	}
	return outGrid, inGrid
}

func aggHistOne(s core.Snapshot, out bool, w int, cadence time.Duration) []float64 {
	type src struct {
		vals []float64
		ts   []time.Time
	}
	var srcs []src
	var end time.Time
	for i := range s.Providers {
		vals, ts := historyOf(s.Providers[i], out)
		if len(vals) == 0 {
			continue
		}
		srcs = append(srcs, src{vals, ts})
		if last := lastSampleTime(ts, len(vals)); last.After(end) {
			end = last
		}
	}
	// Timed and uniform paths both end at the newest sample anywhere; the
	// scan is one helper so the two modes cannot disagree about "newest".
	if aend := agentHistEnd(s.Agents); aend.After(end) {
		end = aend
	}
	if end.IsZero() || w <= 0 || cadence <= 0 {
		return nil
	}
	start, ok := windowStart(end, w, cadence)
	if !ok {
		return nil
	}
	grid := make([]float64, w)
	for _, sr := range srcs {
		for k, v := range sr.vals {
			st := sampleTime(sr.ts, k)
			if st.IsZero() {
				continue
			}
			// A bucket takes every sample within half a cadence of it, so a
			// source sampled faster than the grid is summed rather than
			// overwritten, and one sampled slower lands on the bucket it
			// belongs to. A sample with no instant is not placed at all.
			//
			// The columns it reaches are derived, not scanned: at a 200
			// column chart over three engines' retention, testing every
			// column per sample was a third of the frame.
			first, last := cadenceSpan(st.Sub(start), cadence)
			for j := max(first, 0); j <= min(last, w-1); j++ {
				grid[j] += v
			}
		}
	}
	for i, v := range agentDenseHist(s.Agents, out, end, w, cadence) {
		grid[i] += v
	}
	return grid
}

// aggHistPairFromEnd aggregates both engine directions onto grids ending
// at end (already the newest instant anywhere). Agent tokens are not
// included: aggHistBoth adds agentDenseHistBoth's grids itself.
func aggHistPairFromEnd(s core.Snapshot, end time.Time, w int, cadence time.Duration) (outGrid, inGrid []float64) {
	start, ok := windowStart(end, w, cadence)
	if !ok {
		return nil, nil
	}
	outGrid = make([]float64, w)
	inGrid = make([]float64, w)
	for i := range s.Providers {
		for _, dir := range [2]bool{true, false} {
			vals, ts := historyOf(s.Providers[i], dir)
			grid := outGrid
			if !dir {
				grid = inGrid
			}
			for k, v := range vals {
				st := sampleTime(ts, k)
				if st.IsZero() {
					continue
				}
				first, last := cadenceSpan(st.Sub(start), cadence)
				for j := max(first, 0); j <= min(last, w-1); j++ {
					grid[j] += v
				}
			}
		}
	}
	return outGrid, inGrid
}

// probeSeries turns irregularly timed probe results into a step-hold series
// on a uniform grid ending at the newest probe: each bucket carries the most
// recently measured tok/s.
func probeSeries(s core.Snapshot, w int, cadence time.Duration) []float64 {
	if len(s.Probes) == 0 || w <= 0 || cadence <= 0 {
		return nil
	}
	end := s.Probes[len(s.Probes)-1].At
	start, ok := windowStart(end, w, cadence)
	if !ok {
		return nil
	}
	grid := make([]float64, w)
	last := 0.0
	seen := false
	next := 0
	for j := range grid {
		bucketEnd := start.Add(time.Duration(j+1) * cadence)
		for next < len(s.Probes) && s.Probes[next].At.Before(bucketEnd) {
			last, seen = s.Probes[next].TokPS, true // hold even pre-window probes
			next++
		}
		if seen {
			grid[j] = last
		}
	}
	return grid
}
