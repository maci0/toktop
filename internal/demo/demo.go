// Package demo simulates a small inference fleet so toktop has something to
// show without any real backends. Deterministic per seed: the seed decides
// every value, and SetOrigin pins the instant the timeline starts at, so a
// run is reproduced frame for frame.
package demo

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
)

type backend struct {
	label, kind, addr, model string
	outBase, inBase          float64
	burstEvery               int // seconds between load bursts
}

// probeStreamIncr is the PCG stream selector for the probe draw. It keeps
// ProbeAll's numbers off the frame stream, so a probe wave fired from the UI
// goroutine at an arbitrary point in a tick cannot shift what the next frame
// reports. A replay with the same seed then depends on how many waves ran,
// not on how the two goroutines interleaved.
const probeStreamIncr = 0x70726f62655f7374

// Source emits plausible Snapshots on ch once per tick.
type Source struct {
	interval time.Duration
	backends []backend
	// pace paces the run loop. Always non-nil: NewSource sets
	// core.WallPacer, SetPacer normalizes nil. It is the half of the seam
	// SetOrigin and the seeded streams do not cover: a source whose frames
	// are stamped on a pinned timeline but whose loop waits on the wall clock
	// emits a number of frames that is a function of how long the process
	// happened to take, so a driver cannot replay the run.
	pace core.Pacer
	// rng drives the frame timeline: histories, vitals, agent events and the
	// background probes genProbe drops in. Its draw count is a function of
	// the frames elapsed alone, so two sources stepped the same instants
	// agree on every charted value.
	rng *rand.Rand
	// probeRng drives ProbeAll's synthesized samples, called from the UI
	// goroutine on a keypress or the --probe ticker. Keeping it separate is
	// what makes the seed the whole run: an interleaving that is up to the
	// OS scheduler cannot move the frame stream forward.
	probeRng *rand.Rand
	seed     int64
	mu       sync.Mutex
	// running is a Run is live: see errRunInProgress. Guarded by mu.
	running bool

	start time.Time
	// originPinned reports the timeline's start instant is fixed (by
	// SetOrigin, the first frame, or the first stamp): SetOrigin after it
	// would move a timeline stamped history sits on, and Origin() reading
	// it back must not itself pin one from the wall clock.
	originPinned bool
	now          time.Time // last simulated instant; zero until the first frame
	// framedAt is the instant frame last applied at, zero until the first
	// frame. A driver or ticker firing the same instant twice must leave
	// the timeline as one frame did: a second frame appended a second
	// history point drawn from a fresh rng read and doubled counts per
	// instant. Keyed apart from now, which stepAt and stamp move ahead of
	// the frame that consumes them.
	framedAt time.Time
	// sysAt/sys cache the Sys sample built for the framed instant:
	// sysSample draws from rng, so rebuilding it for a replayed stepAt
	// would advance the stream and report fresh vitals for the same
	// instant. One sample, replaced per new frame.
	sysAt   time.Time
	sys     *core.SysSample
	hasSys  bool
	t       float64
	histOut map[string][]float64
	histIn  map[string][]float64
	// ts is the instant each history sample was produced, per label. Both
	// directions are sampled together, so one ring of stamps serves both.
	ts     map[string][]time.Time
	kv     []float64
	nextEv time.Time
	nextPr time.Time
	// probeEvery is the simulated auto-probe cadence, zero when off, and
	// nextUIProbe the simulated instant the next wave is due. The wave is
	// fired by frame, not by a wall-clock ticker, so a replay's wave count is
	// a function of the frames elapsed.
	probeEvery  time.Duration
	nextUIProbe time.Time
	// lastUIProbe is the simulated instant the last UI wave fired at.
	// ProbeAll at that instant again is the same logical wave executed
	// twice (a held 'p', a ticker landing on a manual press), and firing
	// it would synthesize a second row per backend from a fresh draw.
	lastUIProbe time.Time
	// lastFrame is the instant the last frame ran at. stepAt stamps s.now
	// before calling frame, so s.now cannot name a replay (the first frame
	// would match the origin it was just stamped from); this field, set
	// only by frame itself, is the one that can tell a second execution at
	// the same instant from the first.
	lastFrame time.Time
	// snapCache is the last snapshot built, keyed by its instant and the
	// frame t it was built at: stepAt calls snapshot on every step, and a
	// replayed step at the same instant must return the same snapshot, not
	// one redrawn from the frame stream (sysSample draws). Keying on t as
	// well as now keeps a frame that ran at this instant twice -- guarded
	// in frame -- from redrawing, while a new frame at the same instant
	// after t moved is not served the stale one. Caller holds s.mu.
	snapCache core.Snapshot
	snapAt    time.Time
	snapT     float64
	hasSnap   bool

	memPct  float64
	swapPct float64
	agents  []core.AgentEvent
	probes  []core.ProbeSample
	// agentIDs is the id ledger a replayed POST is answered from. The
	// retained feed is a poor stand-in for it: one generated event every two
	// to six intervals puts 512 of them tens of minutes into a run, so a
	// sender retrying an Idempotency-Key after its first copy has rolled out
	// of the ring finds nothing to match and counts its stream twice. The
	// live collector keeps the same ledger for the same reason, so both are
	// one core.AgentIDLedger and a change to the dedup window reaches a
	// replay answered here and there alike.
	agentIDs core.AgentIDLedger
}

// maxProbeCatchUp bounds the waves one frame fires catching up a cadence
// grid the timeline jumped past (a suspend across a weekend, a driver
// stepping an hour at once): past it the missed cadences coalesce
// arithmetically instead of firing wave by wave, so the frame's cost is
// bound however far the jump was. Ordinary frames — a cadence shorter
// than the poll interval, a driver stepping a few cadences at a time —
// never reach it.
const maxProbeCatchUp = 1000

// NewSource builds the simulated fleet: interval is the simulated tick (a
// non-positive value becomes a second) and seed fixes the whole run, so two
// sources stepped at the same instants produce the same frames.
func NewSource(interval time.Duration, seed int64) *Source {
	if interval <= 0 {
		interval = time.Second
	}
	backends := []backend{
		{label: "ollama", kind: core.KindOllama, addr: "http://127.0.0.1:11434", model: "llama3.1:8b-instruct-q4_K_M",
			outBase: 38, inBase: 120, burstEvery: 17},
		{label: "vllm-a100", kind: core.KindVLLM, addr: "http://127.0.0.1:8000", model: "Qwen/Qwen2.5-32B-Instruct-AWQ",
			outBase: 210, inBase: 900, burstEvery: 11},
		{label: "sglang-h200", kind: core.KindSGLang, addr: "http://127.0.0.1:30000", model: "deepseek-ai/DeepSeek-R1-Distill-Llama-70B-FP8",
			outBase: 340, inBase: 1500, burstEvery: 13},
		{label: "trt-llm", kind: core.KindTRTLLM, addr: "http://127.0.0.1:8001", model: "meta-llama/Llama-3.3-70B-Instruct-engine",
			outBase: 260, inBase: 1100, burstEvery: 19},
		{label: "mlx-studio", kind: core.KindMLX, addr: "http://127.0.0.1:1234", model: "mlx-community/Qwen2.5-Coder-14B-4bit",
			outBase: 46, inBase: 180, burstEvery: 23},
	}
	return &Source{
		interval: interval,
		pace:     core.WallPacer,
		rng:      rand.New(rand.NewPCG(uint64(seed), 0)),
		probeRng: rand.New(rand.NewPCG(uint64(seed), probeStreamIncr)),
		seed:     seed,
		backends: backends,
		histOut:  map[string][]float64{},
		histIn:   map[string][]float64{},
		ts:       map[string][]time.Time{},
		// One KV slot per backend, indexed by backend position in frame.
		kv:      make([]float64, len(backends)),
		memPct:  52,
		swapPct: 14,
	}
}

// Seed reports the seed this source draws from. Every simulated value comes
// from it, on one of two streams: the frame stream, whose values depend on
// the seed and the frames elapsed, and the probe stream behind ProbeAll,
// whose values depend on the seed and the waves run. Neither depends on
// wall-clock timing or on goroutine interleaving, so the seed is the whole
// run: the dashboard shows it, and a run is reproduced by starting toktop
// with the same --seed.
func (s *Source) Seed() int64 { return s.seed }

// Origin is the instant the timeline started at: the pinned origin when one
// was set, else the wall-clock instant the first frame or Now pinned. Reading
// it never pins one: before any of those it reports zero. It is
// the second replay input beside Seed: a report that names the seed but not
// the origin its stamps were laid out from cannot be reproduced from the
// report alone, so a caller rendering one reads it back from here. Zero
// before the first frame has pinned anything.
func (s *Source) Origin() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.originPinned {
		return time.Time{}
	}
	if !s.start.IsZero() {
		return s.start
	}
	return s.now
}

var agentNames = []string{"coder-agent", "ops-agent", "research-agent", "swarm-07"}
var evKinds = []string{core.AgentKindTurn, core.AgentKindTool, core.AgentKindTool, core.AgentKindNote, core.AgentKindError}
var notes = []string{
	"planning patch series",
	"shell(git status)",
	"summarizing diff",
	"retry after 429",
	"writing tests",
	"browser(search docs)",
	"final answer composed",
}

// errRunInProgress is what a second concurrent Run is refused with. A
// source is built for one run: its seeded timeline belongs to that one.
var errRunInProgress = errors.New("demo: already running")

// Run blocks until ctx is done. The ticker paces the passes; each
// frame's simulated instant starts at the first clock read (shared with
// ProbeAll/RecordAgent/Now) and then advances by interval, so ticker jitter,
// coalesced ticks, and a probe that wins the race with the first frame
// cannot pull timestamps off the seeded trajectory.
//
// A second Run while the first is live is refused with errRunInProgress and
// starts nothing. Two loops over one source advance the one seeded timeline
// twice as fast: each frame is drawn from the shared rng streams, so the
// replay a seed exists to reproduce becomes a function of how the two
// goroutines interleaved, and every instant carries two frames' history.
// This is the claim internal/collector's and internal/agentwatch's Run take,
// for the same reason and over the same kind of state.
//
// The claim is released when the loop returns, so a restart after a finished
// run is unaffected: what is refused is a second live loop, not a second run.
func (s *Source) Run(ctx context.Context, ch chan<- core.Snapshot) (err error) {
	if !s.claimRun() {
		return errRunInProgress
	}
	defer s.releaseRun()
	// Run runs on its own goroutine from main (demo mode), and main turns
	// a returned error into an audited feed failure. A panic in a step
	// would bypass that path and take the process down with only a
	// runtime trace, so recover it into the same error return instead.
	// ErrAbortHandler is re-panicked for the net/http contract, as in
	// core.TickWith.
	defer func() {
		if recov := recover(); recov != nil {
			if recov == http.ErrAbortHandler {
				panic(recov)
			}
			err = fmt.Errorf("demo: panic: %v", recov)
		}
	}()
	tick := s.pacer().New(s.interval)
	defer tick.Stop()
	now := s.Now()
	for {
		snap := s.stepAt(now)
		select { // a stalled consumer must not pin the goroutine past cancel
		case ch <- snap:
		case <-ctx.Done():
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C():
			now = now.Add(s.interval)
		}
	}
}

// claimRun takes the single live-run claim, reporting false when another Run
// already holds it and having changed nothing.
func (s *Source) claimRun() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return false
	}
	s.running = true
	return true
}

// releaseRun hands the claim back, so a run started after the previous one
// returned is not read as a second live loop.
func (s *Source) releaseRun() {
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
}

// SetPacer replaces what paces the run loop. Production leaves it on
// core.WallPacer. A simulated run passes a core.VirtualPacer and drives it:
// the pass that usually waits out a wall-clock interval fires when the driver
// says so, so the frame count and every frame's instant are a function of the
// seed and the steps, not of how long the process ran. A nil pacer restores
// the wall clock.
//
// Call it before Run. It is read once, when the loop's ticker is built.
func (s *Source) SetPacer(p core.Pacer) {
	if p == nil {
		p = core.WallPacer
	}
	s.mu.Lock()
	s.pace = p
	s.mu.Unlock()
}

// pacer reads the timing source under the same lock the timeline is written
// under, so a run cannot stamp its frames from one timeline and pace them
// from another.
func (s *Source) pacer() core.Pacer {
	s.mu.Lock()
	p := s.pace
	s.mu.Unlock()
	if p == nil {
		return core.WallPacer
	}
	return p
}

// Pacer is SetPacer read back, for the loops this source's clock also
// stamps: a run that stamps an agent watcher's events from Now has to pace
// its passes from the same source, or the seed decides the events and the
// wall clock decides how many passes produced them. It reports what is in
// force, which is core.WallPacer unless a driver replaced it.
func (s *Source) Pacer() core.Pacer { return s.pacer() }

// stepAt applies one simulated frame at now and returns the snapshot. Tests
// drive this directly so two sources with the same seed can be compared
// without a wall-clock ticker.
func (s *Source) stepAt(now time.Time) core.Snapshot {
	s.mu.Lock()
	if s.start.IsZero() {
		s.start = now
		s.originPinned = true
		s.nextEv = now.Add(2 * s.interval)
		s.nextPr = now.Add(4 * s.interval)
		// Armed on the origin, not one cadence out, so the first wave lands
		// with the first frame the way the wall-clock ticker fired one
		// straight away when the dashboard came up.
		if s.probeEvery > 0 {
			s.nextUIProbe = now
		}
	}
	s.now = now
	s.mu.Unlock()
	s.frame(now)
	return s.snapshot(now)
}

// Now is the current simulated instant. The first caller pins the origin
// (one wall-clock read, or SetOrigin when the caller pins it); later calls
// and Run share that origin so probes, ingest stamps, and frames stay on one
// timeline. Tests drive time through stepAt instead.
func (s *Source) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stamp()
}

// SetOrigin pins the instant the simulated timeline starts at, for a caller
// that has to reproduce a run against a fixed axis: without it two runs of
// one seed report the same values stamped with their own launch times, so
// their frames cannot be diffed against each other. Call it before Run, or
// any other caller of Now; a source that has already produced a frame panics
// rather than moving a timeline its stamped history sits on.
func (s *Source) SetOrigin(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.originPinned || !s.start.IsZero() {
		panic("demo: SetOrigin after the timeline was pinned")
	}
	s.originPinned = true
	s.now = at
}

// stamp is the current simulated instant. The first call pins the origin
// from the wall clock; after that it never reads the clock again. Caller
// holds s.mu.
func (s *Source) stamp() time.Time {
	if s.now.IsZero() {
		s.now = time.Now()
		s.originPinned = true
	}
	return s.now
}

// frame mutates every simulated channel (rng, histories, vitals). It takes
// the same lock as the externally callable RecordAgent/ProbeAll/snapshot:
// Run drives it from one goroutine, but probes and agent events arrive from
// the UI goroutine, and rand.Rand is not safe for concurrent use. A
// duplicate frame at the instant already framed is a replay and applies
// nothing: re-executing it would draw fresh rng values and append second
// history/background rows for one instant.
func (s *Source) frame(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A second frame at the instant the last one ran is the same frame
	// executed twice (a driver stepping one instant twice, a tick landing
	// on the frame it already produced): the schedules below already point
	// past it, and re-running would only advance t and the histories a
	// second time for the same instant. The live collector holds its EMA
	// on a zero-length interval and replaces its ring slot; here the whole
	// frame is the unit, so the replay leaves every ring and counter as
	// one run did.
	if !s.lastFrame.IsZero() && now.Equal(s.lastFrame) {
		return
	}
	if !s.framedAt.IsZero() && now.Equal(s.framedAt) {
		return
	}
	s.lastFrame = now
	s.framedAt = now
	if now.After(s.nextEv) {
		s.genEvent(now)
		s.nextEv = now.Add(time.Duration(2+s.rng.IntN(5)) * s.interval)
	}
	if now.After(s.nextPr) {
		s.genProbe(now)
		s.nextPr = now.Add(time.Duration(6+s.rng.IntN(6)) * s.interval)
	}
	// Auto-probe waves ride the simulated clock, so the wave count and every
	// sample's instant are functions of the frames elapsed. A cadence shorter
	// than the poll interval catches up in a loop rather than leaving the
	// schedule behind the timeline. The catch-up is bounded: a timeline that
	// jumps past the grid by whole orders of magnitude more cadences than a
	// frame spans (a suspend, a driver stepping weeks at once) coalesces the
	// rest arithmetically — the missed boundaries are skipped in one division
	// and the grid itself is kept, so the next wave lands on the same instant
	// the unbounded loop would have reached, without firing each of them.
	for waves := 0; s.probeEvery > 0 && !now.Before(s.nextUIProbe); waves++ {
		s.probeAllLocked(now)
		s.nextUIProbe = s.nextUIProbe.Add(s.probeEvery)
		if waves+1 >= maxProbeCatchUp {
			if missed := now.Sub(s.nextUIProbe) / s.probeEvery; missed > 0 {
				s.nextUIProbe = s.nextUIProbe.Add(missed * s.probeEvery)
			}
		}
	}
	s.t += s.interval.Seconds()
	for i, b := range s.backends {
		wave := math.Sin(s.t/9+float64(i)*1.7)*0.25 + 1
		burst := 0.0
		if int(s.t)%b.burstEvery < 3 {
			burst = b.outBase * 1.6
		}
		jitter := 1 + s.rng.NormFloat64()*0.06
		out := core.ClampFloat((b.outBase*wave+burst)*jitter, 0, 4000)
		in := core.ClampFloat((b.inBase*wave+burst*4)*jitter, 0, 20000)
		// the stamp ring slides alongside the value rings, so every sample
		// keeps the simulated instant it was produced at; ringAt keeps a
		// frame replayed at one instant to one slot in both.
		var stamps []time.Time
		s.histOut[b.label], stamps = ringAt(s.histOut[b.label], s.ts[b.label], out, now)
		s.histIn[b.label], _ = ringAt(s.histIn[b.label], stamps, in, now)
		s.ts[b.label] = stamps

		target := 45 + 40*math.Sin(s.t/14+float64(i)) + s.rng.NormFloat64()*3
		s.kv[i] += (core.ClampFloat(target, 3, 99) - s.kv[i]) * 0.15
	}

	memTarget := 50 + 18*math.Sin(s.t/19) + s.rng.NormFloat64()*2
	s.memPct += (core.ClampFloat(memTarget, 20, 95) - s.memPct) * 0.12
	swapTarget := 10 + 8*math.Sin(s.t/31+1) + s.rng.NormFloat64()
	s.swapPct += (core.ClampFloat(swapTarget, 0, 60) - s.swapPct) * 0.08
}

// sysSample builds host vitals consistent with the simulated fleet.
func (s *Source) sysSample() core.SysSample {
	const GiB = 1 << 30
	sys := core.SysSample{
		CPUModel:  "Simulated EPYC 9754 (demo)",
		MemTotal:  384 * GiB,
		SwapTotal: 8 * GiB,
		Load1:     core.ClampFloat(1.2+math.Abs(math.Sin(s.t/21))*4+s.rng.NormFloat64()*0.1, 0, 64),
	}
	sys.Load5 = sys.Load1 * 0.85
	sys.Load15 = sys.Load1 * 0.7
	sys.MemUsed = uint64(float64(sys.MemTotal) * s.memPct / 100)
	sys.SwapUsed = uint64(float64(sys.SwapTotal) * s.swapPct / 100)
	cpu := 58 + 16*math.Sin(s.t/23) + s.rng.NormFloat64()*2
	sys.Temps = []core.TempReading{
		{Label: "package", MilliC: int(cpu * 1000)},
		{Label: "nvme0", MilliC: int((41 + 6*math.Abs(math.Sin(s.t/30))) * 1000)},
	}
	gpuBase := 62 + 20*math.Abs(math.Sin(s.t/16))
	a100 := core.GPUDevice{
		Vendor: core.VendorNvidia, Index: 0, Name: "A100-SXM4-80GB",
		MilliC: int(gpuBase * 1000), MemTotal: 80 * GiB,
		MemUsed: uint64(float64(80*GiB) * core.ClampFloat(45+30*math.Sin(s.t/12), 5, 99) / 100),
		UtilPct: core.ClampFloat(55+40*math.Sin(s.t/9), 0, 100),
		PowerW:  280 + 120*math.Abs(math.Sin(s.t/14)),
	}
	h200 := a100
	h200.Index, h200.Name, h200.MemTotal = 1, "H200-SXM-141GB", 141*GiB
	h200.MemUsed = uint64(float64(h200.MemTotal) * core.ClampFloat(50+28*math.Sin(s.t/10+2), 5, 99) / 100)
	mi210 := core.GPUDevice{
		Vendor: core.VendorAMD, Index: 0, Name: "MI210",
		MilliC: int((gpuBase + 6) * 1000), MemTotal: 64 * GiB,
		MemUsed: uint64(float64(64*GiB) * core.ClampFloat(35+25*math.Sin(s.t/15+1), 5, 99) / 100),
		UtilPct: core.ClampFloat(40+45*math.Sin(s.t/11+3), 0, 100),
		PowerW:  190 + 90*math.Abs(math.Sin(s.t/17)),
	}
	sys.GPUs = []core.GPUDevice{a100, h200, mi210}
	return sys
}

// genEvent synthesizes one agent event; caller holds s.mu.
func (s *Source) genEvent(now time.Time) {
	b := s.backends[s.rng.IntN(len(s.backends))]
	ev := core.AgentEvent{
		At:           now,
		Agent:        agentNames[s.rng.IntN(len(agentNames))],
		Model:        b.model,
		Kind:         evKinds[s.rng.IntN(len(evKinds))],
		PromptTokens: int64(400 + s.rng.IntN(9000)),
		OutputTokens: int64(30 + s.rng.IntN(1200)),
	}
	if ev.Kind == core.AgentKindNote || ev.Kind == core.AgentKindError {
		ev.Note = notes[s.rng.IntN(len(notes))]
	}
	s.agents = core.AppendSorted(s.agents, ev, core.AgentHistoryLen, core.AgentCmp, nil)
}

// RecordAgent lets external scripts push events into the demo feed too. It
// reports whether the event was retained, like a live collector: false for an
// id the ledger still holds from the last core.AgentIDHorizon, and for an event
// that sorts behind the retained window, which the feed would trim on arrival.
// The check is the ledger's rather than a scan of the feed, so a POST replayed
// after its first copy has rolled out of the ring is still answered as the
// duplicate it is.
func (s *Source) RecordAgent(ev core.AgentEvent) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.stamp()
	// No id of its own: derive the dedup key from the send itself, the
	// live collector's rule, so a resent POST counts once here too. The
	// derivation runs on the event as it arrived, zero stamp and all:
	// the arrival stamp below differs per attempt, so deriving after it
	// would mint a fresh key per retry and the replay counted twice.
	id := ""
	if ev.ID != "" {
		id = norm.NFC.String(ev.ID)
	} else {
		id = core.DerivedAgentID(ev)
	}
	if s.agentIDs.Seen(id, now) {
		return false
	}
	if ev.At.IsZero() {
		ev.At = now
	}
	agents, kept := core.AppendRetained(s.agents, ev, core.AgentHistoryLen, core.AgentCmp)
	if !kept {
		return false
	}
	s.agents = agents
	if id != "" {
		s.agentIDs.Add(id, now)
	}
	return true
}

func (s *Source) addProbe(p core.ProbeSample) {
	s.probes = core.AppendSorted(s.probes, p, core.ProbeHistoryLen, core.ProbeCmp, nil)
}

// ProbeEvery arms the simulated auto-probe cadence: a wave is fired at every
// d of simulated time, from the frame that crosses the boundary. It is what
// --probe drives in demo mode; without it the cadence would sit on a
// wall-clock ticker and two runs of one seed would disagree on how many waves
// ran and on the instant each one is stamped, so the run would not replay.
// A non-positive d turns auto-probe off. Call it before Run.
func (s *Source) ProbeEvery(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.start.IsZero() {
		panic("demo: ProbeEvery after the first frame")
	}
	s.probeEvery = max(d, 0)
	s.nextUIProbe = time.Time{}
}

// ProbeAll satisfies the UI prober interface by synthesizing samples now.
// It draws from probeRng, not the frame stream: a wave the operator fires
// half a tick early must not move every value the next frame reports.
func (s *Source) ProbeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.stamp()
	// One wave per simulated instant: a second ProbeAll at the instant
	// the last one fired is a replay of that wave, not a new measurement,
	// so it synthesizes nothing. Advancing the timeline first makes the
	// next call a new wave. The cadence catch-up in frame does not come
	// through here: its waves at one frame instant are distinct readings
	// by construction and stay.
	if at.Equal(s.lastUIProbe) {
		return
	}
	s.lastUIProbe = at
	s.probeAllLocked(at)
}

// probeAllLocked synthesizes one wave of samples stamped at and stamps
// lastUIProbe with that instant, so every wave producer (the cadence in
// frame and ProbeAll) registers the instant it occupies. A UI wave at an
// instant a cadence wave already fired is then a replay and synthesizes
// nothing; the cadence catch-up calls this directly, so its distinct
// waves at one instant are unaffected. Caller holds s.mu.
func (s *Source) probeAllLocked(at time.Time) {
	s.lastUIProbe = at
	for i := range s.backends {
		s.addProbe(synthProbe(s.probeRng, s.backends[i], at, 60, 180, 0.3, 1))
	}
}

// synthProbe fabricates one plausible probe result; spans size the random
// ttft/duration draws. The caller names the stream so a background probe
// stays on the frame timeline and a UI-triggered one does not.
func synthProbe(rng *rand.Rand, b backend, at time.Time, ttftLo, ttftSpan, durLo, durSpan float64) core.ProbeSample {
	ttft := ttftLo + rng.Float64()*ttftSpan
	dur := durLo + rng.Float64()*durSpan
	n := int(dur * (b.outBase / (1 + rng.Float64())))
	return core.ProbeSample{
		At: at, Addr: b.addr, Model: b.model, OK: true,
		TTFTms: ttft,
		TokPS:  float64(n) / dur,
		Tokens: n,
	}
}

// genProbe drops in one background probe; caller holds s.mu.
func (s *Source) genProbe(now time.Time) {
	b := s.backends[s.rng.IntN(len(s.backends))]
	s.addProbe(synthProbe(s.rng, b, now, 80, 140, 0.4, 1.2))
}

func (s *Source) snapshot(now time.Time) core.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasSnap && s.snapAt.Equal(now) && s.snapT == s.t {
		return cloneSnapshot(s.snapCache)
	}
	// A replayed step at the framed instant reuses the Sys sample already
	// built for it, not a fresh draw: sysSample reads rng, so rebuilding
	// would move the stream and change the values one instant reports.
	if !(s.hasSys && now.Equal(s.sysAt)) {
		sampled := s.sysSample()
		s.sys = &sampled
		s.sysAt = now
		s.hasSys = true
	}
	// Uptime is core.Age, like the real collector's snapshot stamp: a SetOrigin
	// past the first frame's stamp, or a stepped clock, would otherwise
	// serialize a negative uptime straight into --json.
	snap := core.Snapshot{
		At:     now,
		Uptime: core.Age(now, s.start),
		Sys:    s.sys,
		Agents: slices.Clone(s.agents),
		Probes: slices.Clone(s.probes),
	}
	for i, b := range s.backends {
		ps := core.ProviderSnapshot{
			Label:    b.label,
			Kind:     b.kind,
			Addr:     b.addr,
			OK:       true,
			Models:   []core.ModelInfo{{Name: b.model}},
			OutTokPS: tail(s.histOut[b.label]),
			InTokPS:  tail(s.histIn[b.label]),
			KVPct:    core.ClampFloat(s.kv[i], 0, 100),
			HasKV:    true,
			TTFTms:   90 + 70*math.Abs(math.Sin(s.t/10+float64(i))),

			Running:   1 + i%3 + int(core.ClampFloat(math.Sin(s.t/7+float64(i))*1.5+1.5, 0, 4)),
			Waiting:   int(core.ClampFloat(math.Sin(s.t/13+float64(i*2))*3+3, 0, 24)),
			OutHist:   slices.Clone(s.histOut[b.label]),
			InHist:    slices.Clone(s.histIn[b.label]),
			OutStamps: slices.Clone(s.ts[b.label]),
			InStamps:  slices.Clone(s.ts[b.label]),
		}
		snap.Providers = append(snap.Providers, ps)
	}
	s.snapCache, s.snapAt, s.snapT, s.hasSnap = cloneSnapshot(snap), now, s.t, true
	return snap
}

// cloneSnapshot detaches a snapshot's slices and Sys so a cached copy cannot
// be mutated through a returned one (and vice versa).
func cloneSnapshot(snap core.Snapshot) core.Snapshot {
	out := snap
	if snap.Sys != nil {
		sys := *snap.Sys
		sys.Temps = slices.Clone(sys.Temps)
		sys.GPUs = slices.Clone(sys.GPUs)
		sys.Drivers = maps.Clone(sys.Drivers)
		sys.NPUs = slices.Clone(sys.NPUs)
		out.Sys = &sys
	}
	out.Agents = slices.Clone(snap.Agents)
	out.Probes = slices.Clone(snap.Probes)
	out.Providers = slices.Clone(snap.Providers)
	for i := range out.Providers {
		out.Providers[i].Models = slices.Clone(snap.Providers[i].Models)
		out.Providers[i].OutHist = slices.Clone(snap.Providers[i].OutHist)
		out.Providers[i].InHist = slices.Clone(snap.Providers[i].InHist)
		out.Providers[i].OutStamps = slices.Clone(snap.Providers[i].OutStamps)
		out.Providers[i].InStamps = slices.Clone(snap.Providers[i].InStamps)
	}
	return out
}

func tail(h []float64) float64 {
	if len(h) == 0 {
		return 0
	}
	return h[len(h)-1]
}

// ringAt is ring for a history carrying its instant: a second frame at the
// instant the newest sample already carries replaces that sample instead of
// appending a second point for it, the way the live collector's timedRing
// does. Values and stamps slide together, so the pair is written together:
// the newest stamp names the slot, and a duplicate instant overwrites the
// value in it rather than pushing a twin (which would also evict the
// oldest sample at the cap).
func ringAt[T any](h []T, ts []time.Time, v T, now time.Time) ([]T, []time.Time) {
	if n := len(ts); n > 0 && len(h) == n && ts[n-1].Equal(now) {
		h[n-1] = v
		return h, ts
	}
	return ring(h, v), ring(ts, now)
}

func ring[T any](h []T, v T) []T {
	if len(h) >= core.HistoryLen {
		h = h[1:]
	}
	return append(h, v)
}
