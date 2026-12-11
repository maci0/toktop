// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Watcher tails one agent's transcripts from the moment it attached.
//
// There is nothing to release. A watcher holds no file handle, no goroutine
// and no channel between calls: a transcript is opened and closed inside the
// poll that read it, and Run is the only method that loops, in the goroutine
// that called it, returning when its context is done. So a consumer needs no
// Close, and a long-lived program can keep one watcher per agent for the life
// of the process.
type Watcher struct {
	// source is set for agents whose usage is not in files (opencode, crush).
	// When it is present, every field below that describes file state is unused.
	source tokenSource
	// dirs are the spellings a source matches against, for agents that record
	// the directory they were started in rather than its resolved form.
	dirs    []string
	ad      adapter
	tool    string
	dir     string
	since   time.Time
	offsets map[string]int64 // file -> bytes already accounted for
	// preexisting marks transcripts that were already on disk when the watcher
	// attached. Their earlier content belongs to a previous run; a file that
	// appears afterwards belongs entirely to this attach.
	preexisting map[string]bool
	// stamps records what a transcript looked like when it was last read, so
	// idle files are skipped without opening them. Size rides along with the
	// mtime because a coarse clock (NTFS, and Windows' lazy last-write update
	// for an open handle) can leave two writes sharing one stamp: a file that
	// only grew would then look untouched and its records would be lost.
	stamps map[string]fileStamp
	owner  map[string]bool // file -> belongs to this working directory (cached)
	// dirVerdict memoizes sameDir per cwd string. A store under ~/.claude
	// repeats the same handful of project directories on every record, and
	// each miss costs a full EvalSymlinks walk; the map turns that per-record
	// cost into a map probe. It is cleared when it outgrows dirVerdictMax,
	// so a store full of one-off cwds cannot grow it without bound. An entry
	// whose walk did not resolve is retried, not kept: see dirVerdictRetry.
	dirVerdict map[string]dirVerdict
	// defsGen is the definitions generation w.ad was derived from, and
	// fromDefs whether it was derived at all: see refreshAdapter.
	defsGen  uint64
	fromDefs bool
	// adGone records that the definition this watcher derives from was
	// withdrawn, so it has nothing to walk. The published sample is left
	// where it was: a watcher with no readable source holds its last reading
	// rather than reporting zeroes an operator would read as deleted
	// sessions. See forgetSpec.
	adGone bool
	// roots is the expanded form of ad.roots(w.dir), cached for the same
	// reason the adapter is: it is recomputed on every openTranscript.
	roots []string
	// zstdCarry holds the unterminated trailing record of a zstd transcript,
	// which the frame-boundary read in consumeZstd cannot tell from a
	// complete one. Its head is prepended to the next window's first line.
	zstdCarry map[string][]byte
	cached    []string // candidate files, refreshed on an interval
	scanned   time.Time
	// Cumulative adapters need a baseline per file: usage recorded before the
	// watcher attached belongs to a previous run.
	base      map[string]int
	baseThink map[string]int
	baseInput map[string]int
	seen      map[string]values // file -> this attach's contribution
	total     map[string]int
	// readFailed latches the transcripts whose read has already been audited,
	// so a file that keeps failing is named once rather than once per poll.
	// The entry is cleared by the first read that commits, which makes the
	// next failure a new thing to report.
	readFailed map[string]bool
	// ownsFailed latches the same for the attribution scan, which never
	// commits and so has no read to clear the latch. A file the walk still
	// reaches is retried on every poll for the life of the watcher, so without
	// this the one case that never resolves reports nothing at all.
	ownsFailed map[string]bool
	// baseFailed latches the transcripts whose baseline seed already
	// failed at attach: a seed is tried once per attach, but attach runs
	// per watcher per directory an agent works in, so the same unreadable
	// transcript otherwise takes one audit line per watcher that passes
	// over it. Same bound as the other latches (latchCap, trimmed with
	// them); a seed that commits clears the entry, so a later attach
	// that fails again is reported as the new thing it is.
	baseFailed map[string]bool

	// sourceBase is per-session counters at attach for a sessionSource
	// (crush or untimed OpenCode events). Those counters are cumulative for the
	// session's life, so without this a continued session would dump its
	// history into this attach the first time it was updated. hasSessionBase
	// is the latch: an empty map is a valid snapshot (no sessions yet), and
	// a failed attach read must not look like that or a later successful
	// poll would count the whole store as growth.
	sourceBase     map[string]map[string]sessionCounts
	hasSessionBase bool
	// sourceBaseSeen records, per store, the poll count at which each
	// session id was last named by a since-bounded read. It is the age the
	// sourceBase cap orders by: a session the store still names is recent,
	// one it stopped naming has aged out of the since window. Kept beside
	// sourceBase so the two are pruned together and neither outlives the
	// other.
	sourceBaseSeen map[string]map[string]uint64
	sourceBasePoll uint64

	// pollMu serializes reads: the ticker goroutine and a caller's final
	// synchronous Poll both walk the same offsets and counters.
	pollMu sync.Mutex

	// now is the watcher's own clock. It stamps the published sample, which
	// becomes an event id and a feed timestamp, and it ages the recency and
	// rescan windows in candidates.go. The transcript mtimes those windows are
	// compared against stay wall time in every mode. Guarded by mu, like
	// sample: SetNow and read run on different goroutines whenever a caller
	// sets the clock after starting Run.
	now func() time.Time
	// pace paces Run's poll loop, guarded by mu for the same reason as now.
	// A watcher whose samples are stamped on an injected clock but whose
	// loop waits on the wall clock reads however many transcripts happened
	// to be written in real time, so the same seed replays a different
	// ledger. Always non-nil: Watch sets core.WallPacer, SetPacer
	// normalizes nil.
	pace core.Pacer

	mu     sync.Mutex
	sample Sample
	// running is a Run is live: see errRunInProgress. Guarded by mu.
	running bool
}

// fileStamp is what a transcript looked like when it was last read.
type fileStamp struct {
	mtimeNanos int64
	size       int64
}

// Watch starts reading usage for one agent working in one directory.
//
// tool is the agent name (claude, codex, crush, …). dir is the working
// directory that attributes transcripts to this process. since bounds
// database-backed agents (opencode, crush): only usage recorded after that
// instant is counted. File transcripts are always tailed from their
// attach-time end, so since does not rewind them; pass time.Now() at attach.
//
// It returns nil when that agent keeps no readable transcript, which callers
// should treat as "no rate available" rather than an error. Err names that
// case for a caller that reports it:
//
//	if w := agentusage.Watch(tool, dir, time.Now()); w.Err() != nil {
//		// no readable usage for this agent
//	}
func Watch(tool, dir string, since time.Time) *Watcher {
	return openWatch(tool, dir, since, false)
}

// openWatch is Watch. allDirs is the dsh web case: the roots are both
// session stores in full, and a session counts whichever project it names.
func openWatch(tool, dir string, since time.Time, allDirs bool) *Watcher {
	tool = canonicalTool(tool)
	if source, ok := sourceFor(tool); ok {
		if bounded, ok := source.auxiliary.(interface{ withSince(time.Time) sessionSource }); ok {
			source.auxiliary = bounded.withSince(since)
		}
		w := &Watcher{source: source, tool: tool, dir: resolveDir(dir), dirs: dirSpellings(dir), since: since, now: time.Now, pace: core.WallPacer}
		baseline := source.session
		if baseline == nil && !since.IsZero() {
			baseline = source.auxiliary
		}
		if baseline != nil {
			// A failed snapshot must not become an empty baseline: that
			// would credit every pre-attach token the first time the store
			// becomes readable. Leave sourceBase unset and retry on poll.
			if base, ok := baseline.sessions(w.dirs, time.Time{}); ok {
				w.sourceBase = base
				w.hasSessionBase = true
			}
		}
		return w
	}
	ad, ok := adapterFor(tool)
	if !ok {
		return nil
	}
	if allDirs {
		ad.roots = dshHostRoots
		ad.sessionCwd = nil
		ad.sessionCwdFile = nil
		ad.rootOwns = false
	}
	w := &Watcher{
		ad: ad, tool: tool, dir: resolveDir(dir), since: since, now: time.Now, pace: core.WallPacer,
		offsets: map[string]int64{}, preexisting: map[string]bool{}, stamps: map[string]fileStamp{},
		zstdCarry: map[string][]byte{},
		owner:     map[string]bool{}, dirVerdict: map[string]dirVerdict{},
		base: map[string]int{}, baseThink: map[string]int{},
		baseInput: map[string]int{},
		seen:      map[string]values{}, total: map[string]int{},
		readFailed: map[string]bool{}, ownsFailed: map[string]bool{}, baseFailed: map[string]bool{},
	}
	// Record where existing files end before anything is counted. Every
	// transcript already in the store is seeded, not only the ones written in
	// the last recencyWindow: a session that went idle before the dashboard
	// started is still on disk, and leaving its end unrecorded would make the
	// next append to it be read from byte zero, crediting the whole earlier
	// session to this attach.
	//
	// The window is anchored on since, the instant the caller passed in, not a
	// second clock read here: the attach walk is then a function of its
	// arguments alone, so a caller replaying a run reproduces the same set of
	// seeded files. Callers pass the launch instant, which is what
	// time.Now() gave them at attach.
	recent := since.Add(-recencyWindow)
	for _, path := range w.attachCandidates() {
		fi, err := os.Stat(path)
		if err != nil {
			// A file that is not there any more is the normal race between
			// the listing and this stat. Any other failure leaves the file
			// unseeded, so its next append is read from byte zero and the
			// whole prior session lands on this attach; say which file.
			w.auditBaseline(path, err)
			continue
		}
		w.offsets[path] = fi.Size()
		w.preexisting[path] = true
		if ad.kind == cumulative && fi.ModTime().After(recent) {
			// Cumulative counters only make sense against what the session had
			// already spent. That value is in the bytes being skipped, so it is
			// read once here; without it the first record after attaching would
			// become the baseline and this attach would measure zero forever.
			// Only recent transcripts get it: a machine-wide store holds
			// thousands, and a session idle for minutes baselining on its
			// first post-attach record costs a few seconds of delta, not its
			// history.
			w.seedBaseline(path)
		}
	}
	// The listing above is a seeding walk, not a poll, so scanned is left
	// unstamped: the first poll re-walks and sees sessions created between
	// attach and then. From that poll on, empty and non-empty listings share
	// the same rescanEvery freshness window.
	return w
}

// Tool is the agent this watcher follows.
func (w *Watcher) Tool() string {
	if w == nil {
		return ""
	}
	return w.tool
}

// Dir is the working directory this watcher attributes usage to.
func (w *Watcher) Dir() string {
	if w == nil {
		return ""
	}
	return w.dir
}

// Err reports whether this watcher can read anything, and is the reason to
// show a caller who asked for one it cannot have.
//
// A watcher is either usable or nil: Watch never returns one that is bound to
// nothing, so Err is nil on every live watcher and matches
// [ErrUnsupportedTool] on the nil one. Like Tool and Dir it is safe to call on
// the result without a nil check:
//
//	if w := agentusage.Watch(tool, dir, time.Now()); w.Err() != nil {
//		return w.Err() // the agent is known, but keeps nothing readable here
//	}
//
// A nil watcher means the agent is unknown here, or keeps transcripts no build
// of this package can read, or has a definition naming no roots. The error says
// only that: the caller already knows which agent it asked about.
func (w *Watcher) Err() error {
	if w != nil {
		return nil
	}
	return fmt.Errorf("%w: no usage source is registered for this agent", ErrUnsupportedTool)
}

// SetNow overrides the clock that stamps published samples, and with them the
// event ids a caller derives from them. Call before Run: a simulated or frozen
// clock replays the same readings onto the same timeline, so a replayed run
// produces the same ids and the dashboard's id window drops the duplicates
// instead of counting them twice.
//
// The windows this watcher applies to itself, the recency window and the
// transcript rescan interval, follow this clock too, so a run steps them
// instead of waiting them out. What it does not move is the other side of
// every comparison: file mtimes and the session-store timestamps that since
// bounds stay wall time, because that is the clock the filesystem and the
// stores record in. Anchor the injected clock to the wall instant the run
// started and the two agree.
func (w *Watcher) SetNow(fn func() time.Time) {
	if w == nil {
		return
	}
	if fn == nil {
		fn = time.Now
	}
	w.mu.Lock()
	w.now = fn
	w.mu.Unlock()
}

// instant reads the injected stamp clock, or the wall clock for a Watcher
// built without one. The field is read under mu and the clock itself is
// invoked with no lock held: it is caller-supplied, and calling it under mu is
// a self-deadlock the moment it re-enters the watcher.
func (w *Watcher) instant() time.Time {
	w.mu.Lock()
	fn := w.now
	w.mu.Unlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

// resolveDir is the form a working directory is compared in: absolute, with
// symlinks resolved, since that is what agents record.
func resolveDir(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return abs
}

// dirSpellings lists the paths a process's working directory can be recorded under:
// the resolved one, and the one the caller passed if it differs. On macOS
// every temporary directory is reached through a symlink, and an agent records
// whichever spelling it was started with; there the list also carries the
// other Unicode normalization forms of each spelling, since the file system
// treats them as one directory while agents record either.
func dirSpellings(dir string) []string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	spellings := []string{abs}
	if resolved := resolveDir(dir); resolved != abs {
		spellings = append(spellings, resolved)
	}
	var out []string
	for _, s := range spellings {
		for _, v := range dirVariants(s) {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

// uniqueRoots drops a root that names a directory already in the list.
// dirSpellings yields several spellings of one path, and on macOS and
// Windows those spellings are the same directory: NFC beside NFD on macOS,
// slash and case variants on Windows. Walking each one counts its
// transcripts again.
//
// The comparison is sameSpelling, not spellingEqual on the raw roots:
// spellingEqual compares forms foldSpelling has already brought to one
// spelling (see pathnorm.go), so on macOS it folds case but not
// normalization, and an NFC root beside its NFD twin — exactly what
// dirSpellings + pathSlug yield for an accented project — survived as two
// roots and walked the transcripts twice.
func uniqueRoots(roots []string) []string {
	var out []string
	for _, root := range roots {
		if root == "" {
			continue
		}
		dup := false
		for _, have := range out {
			if sameSpelling(have, root) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, root)
		}
	}
	return out
}

// openTranscript opens path only if it still lives under one of this
// watcher's roots. A symlink swapped to point outside is refused, so a
// writable store cannot pull in a file from elsewhere.
//
// A store that cannot be opened (no permission, an I/O error, too many open
// files) keeps the cause its root gave it: reporting every failure as
// os.ErrNotExist makes an unreadable store look like an empty one, and the
// session is then billed its whole history the moment it becomes readable.
func (w *Watcher) openTranscript(path string) (*os.File, error) {
	refused := false
	cause := error(nil)
	for _, root := range w.rootsLocked(w.instant()) {
		if root == "" {
			continue
		}
		f, err := openUnder(root, path)
		if err == nil {
			return f, nil
		}
		if errors.Is(err, errOutsideRoot) {
			refused = true
		}
		if cause == nil && !errors.Is(err, fs.ErrNotExist) {
			cause = err
		}
	}
	if refused {
		return nil, errOutsideRoot
	}
	if cause != nil {
		return nil, cause
	}
	return nil, os.ErrNotExist
}

// rootsLocked returns this watcher's expanded roots, deriving them the first
// time. openTranscript runs once per changed transcript per poll, and
// ad.roots re-expands ~ and substitutes {dir} on every call; the roots of a
// fixed adapter and directory do not move between walks, so they are computed
// once per walk (walkCandidates drops them), and once more when refreshAdapter
// swaps the adapter. now is the walk's own instant, which an adapter caching
// what it read ages that cache on, so the listing is re-read on the timeline
// the walk runs on rather than on wall time.
//
// Caller holds pollMu.
func (w *Watcher) rootsLocked(now time.Time) []string {
	if w.roots == nil {
		w.roots = w.ad.roots(w.dir, now)
	}
	return w.roots
}

func openUnder(root, path string) (*os.File, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, err
	}
	if !filepath.IsLocal(rel) {
		return nil, errOutsideRoot
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	f, err := r.Open(rel)
	if cerr := r.Close(); cerr != nil {
		auditStoreLeak("store", path, cerr)
	}
	return f, err
}

var errOutsideRoot = errors.New("path is outside the transcript root")

// errTranscriptUnread names the one read failure that carries no error of
// its own: a decode the reader rejected without surfacing a cause. Every
// caller of snapshotValue needs it, so a path that never advances is latched
// and logged under the same name.
var errTranscriptUnread = errors.New("transcript body could not be decoded")

// auditRead records a transcript that would not open or read, so an agent
// whose store is unreadable is distinguishable from one that is idle. The
// name is latched per file: the same file fails again on every poll, and the
// offset does not move, so one line per failure is enough. A read that
// commits clears the latch, making the next failure a new thing to report.
// A file that is simply not there any more is not a failure worth a line.
func (w *Watcher) auditRead(path string, err error) {
	if err == nil {
		delete(w.readFailed, path)
		return
	}
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if w.readFailed[path] {
		return
	}
	w.readFailed[path] = true
	auditLogger().Warn("agent usage transcript read failed; its usage is not counted until it reads again",
		"path", redactStorePath(path),
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

// auditOwns records a transcript whose attribution could not be decided. An
// undecided file is retried on every poll and never advances an offset, so
// the whole session's usage goes uncounted; without a line naming it, the
// agent simply never appears on the dashboard and nothing says why. The name
// is latched per file because the retry never ends. A file that is simply not
// there any more is not a failure worth a line.
func (w *Watcher) auditOwns(path string, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if w.ownsFailed[path] {
		return
	}
	w.ownsFailed[path] = true
	auditLogger().Warn("agent usage transcript could not be attributed to a directory; its usage is not counted",
		"path", redactStorePath(path),
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

// auditBaseline records a seed that did not commit, naming the transcript
// so the operator can find the session whose totals are overstated. A file
// that vanished between the listing and this open is a normal race and is
// not audited.
func (w *Watcher) auditBaseline(path string, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if w.baseFailed[path] {
		return
	}
	w.baseFailed[path] = true
	auditLogger().Warn("agent usage baseline could not be read; totals for this session will include its whole history",
		"path", redactStorePath(path),
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

// baselineTailBytes bounds the seed read. Cumulative values only grow, so the
// last one in the file is the baseline, and the tail always holds it.
const baselineTailBytes = 256 << 10

// seedBaseline records what a pre-existing session had already spent.
// consumeAppend is used rather than a Scanner: a line past maxLineBytes
// aborts bufio.Scanner and would leave a stale (too-low) baseline from
// earlier records, so later attach-time totals look like this attach's
// growth. consumeAppend skips the oversized line and keeps reading, and
// a real I/O error leaves the baseline unset instead of committing a
// partial one.
//
// An unset baseline is not self-announcing: the next attach's totals then
// include the whole session, so every read failure below is audited. The
// caller has no other way to tell a session with no prior spend from one
// whose baseline could not be read.
func (w *Watcher) seedBaseline(path string) {
	f, err := w.openTranscript(path)
	if err != nil {
		w.auditBaseline(path, err)
		return
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			w.auditBaseline(path, cerr)
		}
	}()
	if w.ad.snapshot {
		v, ok, verr := w.snapshotValue(f)
		if !ok {
			if verr == nil {
				verr = errTranscriptUnread
			}
			w.auditBaseline(path, verr)
			return
		}
		delete(w.baseFailed, path)
		w.base[path] = v.output
		w.baseThink[path] = v.thinking
		w.baseInput[path] = v.input
		return
	}
	fi, err := f.Stat()
	if err != nil {
		w.auditBaseline(path, err)
		return
	}
	off := int64(0)
	if fi.Size() > baselineTailBytes {
		off = fi.Size() - baselineTailBytes
		if _, err := f.Seek(off, 0); err != nil {
			w.auditBaseline(path, err)
			return
		}
	}
	var (
		recs []values
		ok   bool
		rerr error
	)
	if isDshZstd(path) {
		recs, _, ok, rerr = w.consumeZstd(path, f, 0)
	} else {
		recs, _, ok, rerr = w.consumeAppend(f, off)
	}
	if !ok {
		if rerr != nil {
			w.auditBaseline(path, rerr)
		} else {
			w.auditBaseline(path, errTranscriptUnread)
		}
		return
	}
	delete(w.baseFailed, path)
	for _, v := range recs {
		w.base[path] = max(w.base[path], v.output)
		w.baseThink[path] = max(w.baseThink[path], v.thinking)
		w.baseInput[path] = max(w.baseInput[path], v.input)
	}
}

// errRunInProgress is what a second concurrent Run is refused with. A
// watcher is built for one run: the offsets, baselines and published sample
// below all belong to that one, the mirror of the same claim in
// internal/collector and internal/agentwatch.
var errRunInProgress = errors.New("agentusage: watcher already running")

// Run polls until the context is canceled, calling onChange whenever the
// observed usage changes, growth or the drop a rewritten transcript causes.
// It blocks the calling goroutine until then and starts none of its own, so a
// consumer that wants the watch alongside other work calls it from a
// goroutine of its own and cancels the context to stop it. The read the loop
// finishes with runs whether the context was canceled or a tick came first, so
// the tail of a run is not lost.
//
// onChange receives a [Sample], which holds the totals observed since the
// watcher attached as the transcripts stand right now (a rewritten transcript
// republishes lower figures), not the usage of the interval since the
// previous call. A caller that emits usage events therefore reports
// cur.Delta(prev) and keeps cur as the next baseline; printing the totals
// themselves bills the same tokens once per poll. [Sample.Delta] is that rule
// in one call, and the no-growth case is the re-baselining half: a sample
// that reports no growth is the one to measure from next time, whether the
// agent was quiet or a rewritten transcript replaced the figures.
//
// every is how often the transcripts are re-read; a non-positive value uses
// [DefaultPollInterval], which is also the value to pass for that default.
// The passes are paced by the watcher's pacer: production waits out every on
// the wall clock, and a caller replaying a run fires them itself through
// [Watcher.SetPacer].
//
// A second Run while the first is live is refused and starts nothing: one
// poll loop owns the offsets and the published sample, and a second would
// deliver the same growth to its onChange a second time. The claim is
// released when the loop returns, so a restart after a finished run is
// unaffected.
func (w *Watcher) Run(ctx context.Context, every time.Duration, onChange func(Sample)) {
	if w == nil {
		return
	}
	if !w.claimRun() {
		// A second live loop on one watcher does not poll twice and report
		// twice harmlessly: both loops serialize on pollMu over the same
		// offsets and publish into the same sample, so each loop's
		// onChange delivers the same growth the other already delivered,
		// and a caller differencing consecutive samples (agentwatch's
		// report, the documented cur.Delta(prev) pattern) bills it twice.
		// Refuse it audibly rather than silently, the way the sibling
		// loops refuse theirs, and start nothing.
		auditLogger().Error("agent watcher already running",
			"tool", w.tool,
			"error", core.Snippet([]byte(errRunInProgress.Error())))
		return
	}
	defer w.releaseRun()
	// A panic in a transcript parse or in onChange kills this goroutine; in
	// agentwatch every tracker runs Run on its own goroutine, so one bad
	// transcript takes the whole process down with only a runtime trace.
	// Recover and audit it through the host logger (SetLogger), the way the
	// walk failures above are reported, and let the loop end: done in
	// agentwatch closes, so shutdown does not park on a dead tracker.
	// ErrAbortHandler is re-panicked for the net/http contract, as in
	// core.TickWith.
	defer func() {
		if recov := recover(); recov != nil {
			if recov == http.ErrAbortHandler {
				panic(recov)
			}
			auditLogger().Error("agent watcher panic",
				"tool", w.tool,
				"error", core.Snippet([]byte(core.RedactHome(fmt.Sprintf("panic: %v", recov)))),
				// Capped like the ingest and TickWith stacks: a host
				// logger need not be toktop's HomeHandler, so without
				// this cap the line carries the build machine's home
				// and an unbounded multiline dump.
				"stack", core.ClampField(core.RedactHome(string(debug.Stack())), 2048))
		}
	}()
	if every <= 0 {
		every = DefaultPollInterval
	}
	// The ticker is registered before the first read, not after it. A driver
	// firing a virtual pacer that fires between the two would otherwise drop
	// the step, and a read loop whose first tick is lost is a step sequence
	// that replays differently from the one the driver recorded. The read
	// below is not that tick: it is the warm pass, which happens either way.
	t := w.pacer().New(every)
	defer t.Stop()
	// A first read straight away: an agent that reports early should show a
	// rate early, rather than waiting out a tick.
	w.poll(onChange)
	for {
		select {
		case <-ctx.Done():
		case <-t.C():
		}
		// The cancel branch reads once more, so the tail of a run is not lost.
		// A tick that wins the race against the cancel is decided here rather
		// than by a second copy of the same exit.
		w.poll(onChange)
		if ctx.Err() != nil {
			return
		}
	}
}

// claimRun takes the single live-run claim, reporting false when another Run
// already holds it, having changed nothing.
func (w *Watcher) claimRun() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running {
		return false
	}
	w.running = true
	return true
}

// releaseRun hands the claim back, so a run started after the previous one
// returned is not read as a second live loop. It takes mu the same way
// claimRun does, so the pair cannot interleave.
func (w *Watcher) releaseRun() {
	w.mu.Lock()
	w.running = false
	w.mu.Unlock()
}

// SetPacer replaces what paces [Watcher.Run]. Production leaves it on
// [WallPacer], so the loop still waits out the interval it was given. A
// caller replaying a run passes a [VirtualPacer] and fires it, and the
// watcher reads the transcripts once per fire rather than once per elapsed
// interval: with the loop on the wall clock the same seed read however many
// records happened to be written while it waited, and the ledger it reported
// was a function of real time. A nil pacer restores the wall clock.
//
// Call it before Run. Run reads it once, when the loop's ticker is built.
func (w *Watcher) SetPacer(p Pacer) {
	if w == nil {
		return
	}
	if p == nil {
		p = core.WallPacer
	}
	w.mu.Lock()
	w.pace = p
	w.mu.Unlock()
}

// pacer reads the timing source under the same lock now is, so a run cannot
// stamp its samples from one timeline and pace its passes from another.
func (w *Watcher) pacer() core.Pacer {
	w.mu.Lock()
	p := w.pace
	w.mu.Unlock()
	if p == nil {
		return core.WallPacer
	}
	return p
}

// readSource is one reading from a non-file source. A sessionSource is
// snapshotted at attach (or on the first successful poll if that read
// failed), so only growth since then is counted. A usageSource (opencode)
// reports this attach's usage in full each time via a timestamp filter.
//
// src is the source registered for this agent right now, which poll resolves
// each time so a withdrawn provider stops being read.
func (w *Watcher) readSource(src tokenSource) (values, bool) {
	if src.session != nil {
		v, ok := w.readSessionSource(src.session, false)
		return v, ok && v.present()
	}
	if src.usage != nil {
		var v values
		var ok bool
		auxiliary := src.auxiliary
		if combined, yes := src.usage.(snapshotUsageSource); yes && auxiliary != nil && !w.since.IsZero() {
			var snapshot map[string]map[string]sessionCounts
			v, snapshot, ok = combined.readSnapshot(w.dirs, w.since)
			auxiliary = fixedSessionSource(snapshot)
		} else {
			v, ok = src.usage.read(w.dirs, w.since)
		}
		if !ok {
			return values{}, false
		}
		if auxiliary != nil && !w.since.IsZero() {
			extra, ok := w.readSessionSource(auxiliary, true)
			if !ok {
				return values{}, false
			}
			v.output = satAdd(v.output, extra.output)
			v.input = satAdd(v.input, extra.input)
			v.thinking = satAdd(v.thinking, extra.thinking)
			v.total = floorTotal(max(v.total, extra.total), v.output)
		}
		return v, true
	}
	return values{}, false
}

// readSessionSource counts growth against the attach snapshot. If that
// snapshot has not landed yet, this call is the retry: a success becomes
// the baseline and reports nothing, so pre-attach tokens are never the
// first "growth".
//
// A store the baseline never saw is snapshotted the same way and contributes
// nothing on the call that adopts it. A sessionSource resolves its database by
// walking the working directory, so the set of stores is not fixed at attach:
// a project that runs the agent for the first time while the dashboard is up
// gains one, and a reinstall can move a session store to a path the walk
// resolves differently. Such a store holds sessions that predate this attach,
// and reading its counters as a delta against a missing (zero) baseline
// credits all of them at once, which is the history dump the baseline exists
// to prevent. Adopting the store on sight keeps that promise for the store as
// well as for the watcher: the first reading of a new store establishes what
// it had already spent, and only what it spends afterwards is counted.
//
// The store is keyed independently of the session ids within it. A
// session absent from a known baseline has no earlier counted usage, so its
// first counter is growth; an unseen store is adopted before counting it.
func (w *Watcher) readSessionSource(ss sessionSource, rebase bool) (values, bool) {
	if !w.hasSessionBase {
		base, ok := ss.sessions(w.dirs, time.Time{})
		if !ok {
			return values{}, false
		}
		w.sourceBase = base
		w.hasSessionBase = true
		return values{}, true // attach baseline: nothing yet is this attach's
	}
	cur, ok := ss.sessions(w.dirs, w.since)
	if !ok {
		return values{}, false
	}
	// Bound the baseline. It is adopted unbounded at attach and then only
	// ever grows (a rebase writes a row, an adoption adds a store), so a
	// long-lived dashboard retained one entry per session the store ever
	// held. Pruning against cur alone is wrong: the since-bounded read
	// omits sessions that predate w.since, whose baselines are what keep a
	// later update from counting pre-attach tokens. So a session is aged by
	// polls since it was last NAMED, and only released past the cap, least
	// recently named first, mirroring trimOwned in candidates.go. A session
	// in cur refreshes its age every poll and is never the one released
	// while an unnamed one remains. Stores absent from cur keep their rows
	// whole: an absent store proved nothing about its sessions.
	w.sourceBasePoll++
	if w.sourceBaseSeen == nil {
		w.sourceBaseSeen = map[string]map[string]uint64{}
	}
	for path, sess := range cur {
		seen := w.sourceBaseSeen[path]
		if seen == nil {
			seen = map[string]uint64{}
			w.sourceBaseSeen[path] = seen
		}
		for id := range sess {
			seen[id] = w.sourceBasePoll
		}
	}
	w.pruneSourceBase()
	var outN, inN, thinkN, contextN int64
	for path, sess := range cur {
		base, known := w.sourceBase[path]
		if !known {
			// Unbounded rather than since-bounded: what this store had spent
			// is the baseline, and the since filter would leave out everything
			// it wrote before w.since, which is exactly what must be adopted.
			// A read that fails leaves the store unadopted, so the next poll
			// tries again rather than counting it against a baseline that
			// never landed.
			adopted, aok := ss.sessions(w.dirs, time.Time{})
			if !aok {
				return values{}, false
			}
			if w.sourceBase == nil {
				w.sourceBase = map[string]map[string]sessionCounts{}
			}
			for p, s := range adopted {
				w.sourceBase[p] = s
			}
			continue // the baseline was read after this candidate snapshot
		}
		for id, tokens := range sess {
			b := base[id]
			if b.sequence > 0 && tokens.sequence > b.sequence {
				b.output, b.input, b.thinking = 0, 0, 0
			}
			if tokens.context != b.context || tokens.content != b.content {
				contextN = max(contextN, tokens.context)
			}
			if rebase && (tokens.output < b.output || tokens.input < b.input || tokens.thinking < b.thinking) {
				b.output = min(b.output, tokens.output)
				b.input = min(b.input, tokens.input)
				b.thinking = min(b.thinking, tokens.thinking)
				if base == nil {
					base = map[string]sessionCounts{}
					w.sourceBase[path] = base
				}
				base[id] = b
			}
			if d := tokens.output - b.output; d > 0 {
				outN = satAdd64(outN, d)
			}
			if d := tokens.input - b.input; d > 0 {
				inN = satAdd64(inN, d)
			}
			if d := tokens.thinking - b.thinking; d > 0 {
				thinkN = satAdd64(thinkN, d)
			}
		}
	}
	v := values{output: counter64(outN), input: counter64(inN), thinking: counter64(thinkN), total: counter64(contextN)}
	return v, true
}

// sourceBaseCap bounds sourceBase the way stateCap bounds the per-file
// bookkeeping in candidates.go: same value, same least-recently-active
// first release. A session the since-bounded read still names refreshes its
// age every poll, so releasing the stalest unnamed rows first keeps every
// baseline a live session can still grow against, and spends the cap on
// the sessions least likely to be heard from again. Releasing a row costs
// that session's pre-attach history if it grows again after release, which
// is trimOwned's price for a released transcript.
const sourceBaseCap = stateCap

// pruneSourceBase releases the stalest session baselines past sourceBaseCap
// per store. A store cur did not name has no seen entry this poll, so its
// rows age together and are released only past the cap, oldest first: an
// absent store is not proof its sessions are gone.
func (w *Watcher) pruneSourceBase() {
	for path, base := range w.sourceBase {
		if len(base) <= sourceBaseCap {
			continue
		}
		seen := w.sourceBaseSeen[path]
		type stale struct {
			id string
			at uint64
		}
		cut := make([]stale, 0, len(base))
		for id := range base {
			cut = append(cut, stale{id: id, at: seen[id]})
		}
		slices.SortFunc(cut, func(a, b stale) int { return cmp.Compare(a.at, b.at) })
		for _, s := range cut[:len(cut)-sourceBaseCap] {
			delete(base, s.id)
			delete(seen, s.id)
		}
	}
	// The seen rows need their own cap pass: a session that started after
	// attach is named by every read but never gets a baseline row, so
	// gating the seen trim on the baseline still overrunning left one seen
	// row per such session for the watcher's life. Seen is only an age
	// order for the baseline cap, so releasing its stalest rows past the
	// same cap loses nothing a baseline row still needs beyond that bound.
	for _, seen := range w.sourceBaseSeen {
		if len(seen) <= sourceBaseCap {
			continue
		}
		type stale struct {
			id string
			at uint64
		}
		cut := make([]stale, 0, len(seen))
		for id, at := range seen {
			cut = append(cut, stale{id: id, at: at})
		}
		slices.SortFunc(cut, func(a, b stale) int { return cmp.Compare(a.at, b.at) })
		for _, s := range cut[:len(cut)-sourceBaseCap] {
			delete(seen, s.id)
		}
	}
	// A store whose seen rows all aged out keeps no key either, or the
	// outer map grows one entry per store ever named. An empty baseline
	// map keeps its key instead: its presence is the adopted latch.
	for path := range w.sourceBaseSeen {
		if len(w.sourceBaseSeen[path]) == 0 {
			delete(w.sourceBaseSeen, path)
		}
	}
}

// Poll reads whatever the transcripts have gained since the last read and
// returns the total. Callers use it for a final synchronous read once the
// agent has exited, since the last records land after the process is gone.
func (w *Watcher) Poll() Sample {
	if w == nil {
		return Sample{}
	}
	// Force a fresh walk: this is the caller's last chance to see a session
	// file created seconds ago, and a run short enough to finish inside
	// rescanEvery would otherwise report nothing at all. The stamp is cleared
	// inside read, under the same pollMu the walk runs under, so a ticker poll
	// landing between the two cannot re-stamp scanned and make this read
	// reuse its listing. The cost is one walk per final read, not one per
	// periodic poll: Run's ticker goes through poll, which still reuses the
	// cached listing.
	w.pollForce(nil, true)
	return w.Sample()
}

// Sample returns the usage observed so far.
func (w *Watcher) Sample() Sample {
	if w == nil {
		return Sample{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sample
}

func (w *Watcher) poll(onChange func(Sample)) { w.pollForce(onChange, false) }

func (w *Watcher) pollForce(onChange func(Sample), force bool) {
	s, changed := w.read(force)
	// Callback after read has released pollMu: onChange may Poll (final read,
	// tests), and holding the lock across it deadlocks that path.
	if changed && onChange != nil {
		onChange(s)
	}
}

// read takes one reading and publishes it, reporting the new sample only when
// the observed counts differ from the published ones. Both mutexes are
// released by defer, so a panic
// raised while parsing an agent's transcript cannot leave a watcher holding
// pollMu for the rest of the dashboard's life with no goroutine left to
// unlock it.
//
// force clears the listing's freshness stamp before the walk, so this read
// re-lists its roots rather than reusing a listing another poll stamped while
// this call was between the two.
func (w *Watcher) read(force bool) (Sample, bool) {
	w.pollMu.Lock()
	defer w.pollMu.Unlock()
	if force {
		w.scanned = time.Time{}
	}
	var out, thinking, total, input int
	var span time.Duration
	if w.source.present() {
		// The provider is resolved per poll rather than trusted from attach:
		// EnableOpenCodeDB(false) withdraws it, and a watcher that kept the
		// binding it was built with would go on reading the operator's
		// database after the opt-out. A withdrawn provider reports nothing,
		// so the sample stays where it was instead of jumping.
		src, ok := sourceFor(w.tool)
		if !ok {
			return Sample{}, false
		}
		v, ok := w.readSource(src)
		if !ok {
			return Sample{}, false
		}
		out, thinking, total, input = v.output, v.thinking, v.total, v.input
	} else {
		// A definition can be reloaded under a running watcher, so its adapter
		// is re-derived each poll; the same reason the source is re-resolved.
		w.refreshAdapter()
		for _, path := range w.candidates() {
			w.readNew(path)
		}
		for _, v := range w.seen {
			out = satAdd(out, v.output)
			thinking = satAdd(thinking, v.thinking)
			input = satAdd(input, v.input)
			span = core.SatAddSpan(span, v.span)
		}
		for _, v := range w.total {
			total = max(total, v)
		}
	}
	// Stamped before mu is taken: reading the clock needs mu, and calling it
	// under mu would deadlock against this watcher's own accessor.
	at := w.instant()
	w.mu.Lock()
	defer w.mu.Unlock()
	// Counts are what the transcripts say right now, not a running total that
	// only ever rises: a transcript rewritten to a shorter length is re-read
	// from its start, and the figures it replaces are ones it no longer
	// records. Publishing the drop is what keeps a rewrite from being billed
	// twice; callers that differencing see a smaller sample and re-baseline.
	changed := out != w.sample.Output || total != w.sample.Total ||
		thinking != w.sample.Thinking || input != w.sample.Input || span != w.sample.Span
	if changed {
		w.sample = Sample{Output: out, Thinking: thinking, Total: total, Input: input, Span: span, At: at}
	}
	return w.sample, changed
}
