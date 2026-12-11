package remote

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/gpu"
	"github.com/maci0/toktop/internal/logcfg"
	"github.com/maci0/toktop/internal/sysmon"
)

// Stats samples host vitals from a remote every few seconds and merges them
// into snapshots, tagged with the host so the UI can show origin. Load and
// memory come from /proc and stay empty on non-Linux remotes; CPU model, OS
// name, kernel and uptime have Darwin fallbacks.
type Stats struct {
	Client *Client

	mu   sync.Mutex
	last core.SysSample
	at   time.Time
	// loadsValid records whether the latest dump carried usable load
	// readings. Remotes without /proc/loadavg (macOS, hardened kernels)
	// still poll successfully, and merging their absent loads would zero
	// the local readout every frame.
	loadsValid bool
	// now stamps sample freshness and ages it in Merge. nil means time.Now.
	// A stepped clock keeps the staleness window on the caller's timeline
	// instead of the wall clock's, so a replayed run merges exactly what a
	// live one would.
	now func() time.Time
	// pace paces Run, guarded by the same lock for the same reason: a run
	// that stamps its samples on an injected timeline has to step its polls
	// off that timeline too. nil means core.WallPacer.
	pace core.Pacer
	// err is the last poll failure, kept while it stays the reason the remote
	// is not answering. A dropped connection would otherwise look like a host
	// with no load, no memory and no GPU.
	err string
	// failedPolls counts consecutive failures, so the audit log records the
	// outage once when it starts and once when it ends instead of one line per
	// poll. A run lasting days would otherwise write a line every few seconds.
	failedPolls int
	// failedSince is when the current run of failures started, so the recovery
	// line can say how long the host was dark.
	failedSince time.Time
	// running is a Run is live: see errRunInProgress. Guarded by mu.
	running bool
}

// SetNow overrides the clock used to stamp and age remote samples. Safe to
// call while polling is under way: instant is read by the poll goroutine under
// s.mu, so the write is taken under the same lock. Call before Run to keep the
// samples it stamps on one timeline.
func (s *Stats) SetNow(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = fn
}

// instant reads s.now, falling back to the wall clock for a Stats built as a
// literal (tests, and any caller that never called SetNow). Callers hold s.mu.
func (s *Stats) instant() time.Time {
	if s.now == nil {
		return time.Now()
	}
	return s.now()
}

// sectionMark prefixes every section marker in the vitals dump. Chosen to be
// unlikely to appear in any of the read files.
const sectionMark = "%toktop%"

// The section names, which the script writes after sectionMark and the
// parser looks up by.
//
// The dump is a protocol between a shell script and a parser, and naming the
// sections is what holds the two together. An earlier version cut the dump on
// bare markers and read it by position, so the script and parseVitals agreed
// only by being edited together: inserting one section in the script shifted
// every field after it into the neighbour's slot, and the parser read a
// kernel release as a CPU model with nothing to say so. The names make the
// order irrelevant, a section that arrives twice harmless, and a script edit
// local. TestScriptSectionsCoverParser pins the two sides together, so a
// section the parser stopped reading fails the build rather than the poll.
const (
	secLoadavg = "loadavg"
	secMeminfo = "meminfo"
	secUptime  = "uptime"
	secCPU     = "cpu"
	secOS      = "os"
	secKernel  = "kernel"
	secGPU     = "gpu"
)

// stalenessWindow is how long a remote sample still counts as fresh. Past it
// the overlay is dropped rather than merged: a remote that stopped answering
// must not freeze its last known vitals on screen indefinitely.
const stalenessWindow = 20 * time.Second

// vitalsScript dumps load, memory, uptime, CPU model, OS name, kernel and GPU
// telemetry (NVIDIA via nvidia-smi, AMD via rocm-smi; whichever is present) in
// one round trip, each block introduced by a named sectionMark line. Load and
// memory come from /proc and degrade to empty on non-Linux remotes; CPU model,
// OS name, kernel and uptime have Darwin fallbacks. Darwin uptime is
// kern.boottime vs date(1): the remote is a shell one-liner, so
// CLOCK_MONOTONIC is not available the way the local Darwin sampler uses it.
func vitalsScript() string {
	return `
echo ` + sectionMark + secLoadavg + `
cat /proc/loadavg 2>/dev/null
echo ` + sectionMark + secMeminfo + `
cat /proc/meminfo 2>/dev/null
echo ` + sectionMark + secUptime + `
cut -d' ' -f1 /proc/uptime 2>/dev/null
if command -v sysctl >/dev/null 2>&1; then
  boot=$(sysctl -n kern.boottime 2>/dev/null)
  sec=${boot#*sec = }
  sec=${sec%%,*}
  case $sec in
    ''|*[!0-9]*) ;;
    *) echo $(($(date +%s) - sec));;
  esac
fi
echo ` + sectionMark + secCPU + `
cpu=$(sed -n 's/^model name[[:space:]]*:[[:space:]]*//p' /proc/cpuinfo 2>/dev/null | sed -n 1p)
[ -n "$cpu" ] || cpu=$(sysctl -n machdep.cpu.brand_string 2>/dev/null)
echo "$cpu"
echo ` + sectionMark + secOS + `
os=""
# Read PRETTY_NAME as data, never source the file: this script runs in the
# peer's login shell as its account, so a sourced os-release is shell code
# that account (or whoever wrote the image) executes on every poll, with
# $(...) expansions running even when the value is never used. sed extracts
# the one field; the parser unquotes it like the local reader.
if [ -r /etc/os-release ]; then
  os=$(sed -n 's/^PRETTY_NAME=//p' /etc/os-release 2>/dev/null | sed -n 1p)
fi
if [ -z "$os" ] && command -v sw_vers >/dev/null 2>&1; then
  os="macOS $(sw_vers -productVersion 2>/dev/null)"
fi
echo "$os"
echo ` + sectionMark + secKernel + `
uname -r 2>/dev/null
echo ` + sectionMark + secGPU + `
if command -v nvidia-smi >/dev/null 2>&1; then
  nvidia-smi ` + gpu.NvidiaQuery + ` ` + gpu.NvidiaFormat + ` 2>/dev/null
elif command -v rocm-smi >/dev/null 2>&1; then
  rocm-smi ` + strings.Join(gpu.RocmArgs(), " ") + ` 2>/dev/null
fi
true`
}

// DefaultPollEvery is the sampling period Run uses when the caller passes a
// non-positive one, and what callers pass when they want that period. A zero
// or negative period would otherwise make time.NewTicker panic.
const DefaultPollEvery = 5 * time.Second

// errRunInProgress is what a second concurrent Run is refused with. A Stats
// is built for one run: its freshness stamp belongs to that one.
var errRunInProgress = errors.New("remote: stats already running")

// Run polls until ctx is done or the connection it samples dies: past a drop
// every poll fails, so continuing would only burn a round trip apiece on a
// corpse for the rest of the process.
//
// A second Run while the first is live is refused with errRunInProgress and
// polls nothing. Two loops over one Stats run the remote's vitals script
// twice as often and race the one freshness stamp, so Merge ages a sample
// against whichever loop refreshed it last and the outage latch counts one
// failure line per loop. This is the claim internal/collector's Run takes,
// for the same reason and over the same kind of state.
//
// The claim is released when the loop returns, so a restart after a finished
// run is unaffected: what is refused is a second live loop, not a second run.
func (s *Stats) Run(ctx context.Context, every time.Duration) error {
	if !s.claimRun() {
		return errRunInProgress
	}
	defer s.releaseRun()
	if every <= 0 {
		every = DefaultPollEvery
	}
	t := s.pacer().New(every)
	defer t.Stop()
	s.poll(ctx)
	var lost <-chan struct{}
	if s.Client != nil {
		lost = s.Client.Done()
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-lost:
			// The loop ends here for good: past a drop every poll fails,
			// so continuing would only burn a round trip on a corpse.
			// If polls were already failing, say the polling itself
			// ended, so the outage line pair closes instead of leaving
			// "poll failed" as the last word with no end to it. A drop
			// with no outstanding failure is the ssh-loss line's job.
			s.mu.Lock()
			failed := s.failedPolls
			s.mu.Unlock()
			if failed > 0 && s.Client != nil {
				audit().Warn("toktop: remote vitals polling ended",
					"target", logcfg.RedactedField(s.Client.Target.LogHost(), logcfg.FieldCap),
					"failed_polls", failed)
			}
			return nil
		case <-t.C():
			s.poll(ctx)
		}
	}
}

// claimRun takes the single live-run claim, reporting false when another Run
// already holds it and having changed nothing.
func (s *Stats) claimRun() bool {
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
func (s *Stats) releaseRun() {
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
}

// SetPacer replaces what paces Run. Production leaves it on core.WallPacer.
// A simulated run passes a core.VirtualPacer and fires it, so the polls a
// remote answers are a function of the driver's steps: with the ticker
// hardwired, a run that stamped its samples on an injected clock still
// measured them on real time, and the same seed merged a different number of
// remote readings each time. A nil pacer restores the wall clock.
//
// Call it before Run. Run reads it once, when the loop's ticker is built.
func (s *Stats) SetPacer(p core.Pacer) {
	if p == nil {
		p = core.WallPacer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pace = p
}

// pacer reads the timing source under the same lock now is, so a run cannot
// stamp its samples from one timeline and pace its polls from another.
func (s *Stats) pacer() core.Pacer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pace == nil {
		return core.WallPacer
	}
	return s.pace
}

func (s *Stats) poll(ctx context.Context) {
	// Run polls on its own goroutine (attachRemote), so a panic in the
	// vitals script run or the parse takes the whole process down with
	// only a runtime trace under the alt screen. Recover and audit it
	// like core.TickWith does, and count it as a failed poll so the
	// outage latch and the frame both name the target. The loop then
	// continues: a transient parse fault must not end remote vitals for
	// the rest of the run. ErrAbortHandler is re-panicked for the
	// net/http contract, as in TickWith.
	defer func() {
		if recov := recover(); recov != nil {
			if recov == http.ErrAbortHandler {
				panic(recov)
			}
			target := ""
			if s.Client != nil {
				target = s.Client.Target.LogHost()
			}
			audit().Error("toktop: remote vitals poll panic",
				"target", logcfg.RedactedField(target, logcfg.FieldCap),
				"error", logcfg.RedactedField(fmt.Sprintf("panic: %v", recov), logcfg.FieldCap),
				"stack", logcfg.Field(core.RedactHome(string(debug.Stack())), 2048))
			// A panic from the parse under s.mu would deadlock here on
			// the same mutex, so only latch the outage when the lock is
			// free; the audit line above already recorded the failure.
			if s.mu.TryLock() {
				s.failedPolls++
				if s.failedPolls == 1 {
					s.failedSince = s.instant()
				}
				s.err = "remote vitals poll panic"
				s.mu.Unlock()
			}
		}
	}()
	if s.Client == nil {
		return
	}
	started := s.instant()
	out, err := s.Client.Run(ctx, vitalsScript())
	took := core.Age(s.instant(), started)
	// The audit lines go out with s.mu released. A write to stderr has no
	// deadline, and Merge takes s.mu on every frame, so a stalled reader on
	// fd 2 would park the whole dashboard behind a log line.
	var failedFirst bool
	var recovered bool
	var failedPolls int
	var outage time.Duration
	s.mu.Lock()
	if err != nil {
		// Keep the last good sample; the reason rides along so the UI can
		// name the target that stopped answering instead of dropping the
		// ssh readings and leaving local numbers to pass for the remote's.
		// Snippet collapses it to one sanitized line; the home fold is the
		// one the audit log already applies, so a remote whose error names a
		// path under the operator's home does not put that account name into
		// a dashboard or a report the operator is told to paste into issues.
		// The login and the peer address are dropped here rather than at the
		// audit line below, because this copy is the one the frame, the
		// --plain report and --json publish: a peer's stderr can name either
		// without naming a path, which the home fold does not reach.
		s.err = logcfg.RedactedField(s.Client.Target.RedactUser(core.RedactHome(core.Snippet([]byte(err.Error())))), logcfg.FieldCap)
		s.failedPolls++
		// The UI shows the reason on the frame it happens to be drawn on and
		// the frame is replaced a second later. The audit log gets the start of
		// the outage, the first failure only: every poll after it repeats a
		// reason the recovery line will end.
		if s.failedPolls == 1 {
			s.failedSince = s.instant()
			failedFirst = true
		}
		s.mu.Unlock()
		if failedFirst {
			// duration names how long the failed poll ran, the way the
			// engine-outage and probe-failure lines do: a refusal is
			// instant and a stalled session open burns its timeout,
			// and the reason text alone does not say which.
			audit().Warn("toktop: remote vitals poll failed",
				"target", logcfg.RedactedField(s.Client.Target.LogHost(), logcfg.FieldCap),
				"duration", took.Round(time.Millisecond),
				"error", logcfg.RedactedField(s.Client.Target.RedactUser(err.Error()), logcfg.FieldCap))
		}
		return
	}
	if s.failedPolls > 0 {
		recovered = true
		failedPolls = s.failedPolls
		outage = core.Age(s.instant(), s.failedSince).Round(time.Second)
	}
	// Parse into a temp and swap under the lock, rather than parsing in
	// place: the parse indexes peer-supplied fields, and a panic mid-parse
	// with the lock held would deadlock the recover above on the same mu
	// (and leave s.last half-mutated for Merge to publish). The outage
	// latch clears only once the swap lands, so a panicking parse is
	// counted by the recover instead of clearing the failure it follows.
	parsed := s.last
	s.mu.Unlock()
	loadsValid := parseVitals(out, &parsed)
	parsed.RemoteHost = s.Client.Target.Host
	s.mu.Lock()
	s.failedPolls = 0
	s.err = ""
	s.loadsValid = loadsValid
	s.last = parsed
	s.at = s.instant()
	s.mu.Unlock()
	if recovered {
		audit().Info("toktop: remote vitals poll recovered",
			"target", logcfg.RedactedField(s.Client.Target.LogHost(), logcfg.FieldCap),
			"failed_polls", failedPolls,
			"outage", outage)
	}
}

// Merge overlays fresh remote stats onto a local sample. Stale data (>20s)
// is not merged, but a recorded poll failure names the target and its reason,
// so the frame says which host is missing rather than passing local readings
// off as the whole picture. A target that has not failed and has no sample
// yet leaves the sample alone. Where several targets overlay one sample, only
// the one holding the failure names the sample (see the switch below).
func (s *Stats) Merge(into *core.SysSample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.instant()
	// A stamp ahead of now (a backward step, a clock behind the poller)
	// floors to zero age and would merge a dead host's last vitals as
	// fresh until the clock catches back up to the stamp.
	if s.at.IsZero() || s.at.After(now) || core.Age(now, s.at) > stalenessWindow {
		if s.err != "" {
			into.RemoteHost, into.RemoteErr = s.host(), s.err
		}
		return
	}
	if s.loadsValid {
		into.Load1, into.Load5, into.Load15 = s.last.Load1, s.last.Load5, s.last.Load15
	}
	if s.last.MemTotal > 0 {
		into.MemTotal, into.MemUsed = s.last.MemTotal, s.last.MemUsed
		into.SwapTotal, into.SwapUsed = s.last.SwapTotal, s.last.SwapUsed
	}
	if s.last.CPUModel != "" {
		into.CPUModel = s.last.CPUModel
	}
	if s.last.OsName != "" {
		into.OsName = s.last.OsName
	}
	if s.last.Kernel != "" {
		into.Kernel = s.last.Kernel
	}
	if s.last.HostUptime > 0 {
		into.HostUptime = s.last.HostUptime
	}
	if len(s.last.GPUs) > 0 {
		// Copy: s.last is rewritten on the next poll, and the merged
		// sample is published to the UI goroutine.
		into.GPUs = slices.Clone(s.last.GPUs)
		// Drivers follow the devices they were read from. parseVitals
		// rebuilds the map every poll so a vendor that went away does not
		// linger, and merging it as a union would keep the local host's
		// driver chips beside the remote's devices, or beside none at all
		// when the remote's vendors publish no driver string. A target with
		// no GPUs leaves both fields alone, so the pair stays coherent.
		into.Drivers = maps.Clone(s.last.Drivers)
	}
	// The dump carries no temperatures and no NPUs, so what the local
	// sampler left there is this machine's, not the remote's. It is
	// dropped rather than shown: the strip labels the whole row with the
	// host, and an operator reading a remote's CPU model beside their own
	// box's package temperature has been told a lie.
	into.Temps, into.NPUs = nil, nil
	// RemoteHost labels RemoteErr, so the two have to name one target.
	// --target is repeatable and each target's Merge overlays the same
	// sample, so the pair is a slot with an owner, not a field every target
	// writes: a healthy target that cleared it would take the banner off a
	// different target that is still down and leave a dead host with no
	// symptom at all. A target claims the slot while it is failing and
	// releases it on its own recovery; a healthy target that owns nothing
	// names itself, and one that does not own the slot says nothing.
	switch {
	case s.err != "":
		into.RemoteHost, into.RemoteErr = s.host(), s.err
	case into.RemoteHost == s.host():
		into.RemoteErr = ""
	default:
		if into.RemoteErr == "" {
			into.RemoteHost = s.host()
		}
	}
}

// host is the target label for a sample that has gone stale: the host a
// successful poll stamped, else the target's own host, so a target that never
// answered once still names itself beside its connection error.
func (s *Stats) host() string {
	if s.last.RemoteHost != "" {
		return s.last.RemoteHost
	}
	if s.Client != nil {
		return s.Client.Target.Host
	}
	return ""
}

// parseVitals reads the vitalsScript dump: loadavg, meminfo, uptime seconds,
// CPU model, OS name, kernel release and GPU telemetry (nvidia-smi CSV or
// rocm-smi JSON), each introduced by a named sectionMark line. Sections are
// read by name rather than by position, so the order the script writes them
// in carries no meaning and a section the remote left out leaves the
// corresponding fields alone.
// It reports whether usable load readings were present; a remote whose
// loadavg is missing or all-zero leaves the local readings in place instead
// of zeroing them. The GPU section, which the script always introduces, is the
// one exception: it replaces the previous readings even when it is empty.
func parseVitals(out string, s *core.SysSample) (loadsOK bool) {
	sections := splitSections(out)

	if load := firstLine(sections[secLoadavg]); load != "" {
		if l1, l5, l15 := sysmon.ParseLoadavg(load); l1 > 0 || l5 > 0 || l15 > 0 {
			s.Load1, s.Load5, s.Load15 = l1, l5, l15
			loadsOK = true
		}
	}
	if mem := sections[secMeminfo]; strings.TrimSpace(mem) != "" {
		sysmon.ParseMeminfo([]byte(mem), s)
	}
	// firstLine never returns a blank line, so Fields is non-empty here.
	if up := firstLine(sections[secUptime]); up != "" {
		s.HostUptime = sysmon.ParseUptimeSecs(strings.Fields(up)[0])
	}
	if cpu := firstLine(sections[secCPU]); cpu != "" {
		s.CPUModel = vitalsField(cpu)
	}
	if osName := trimQuotes(firstLine(sections[secOS])); osName != "" {
		s.OsName = vitalsField(osName)
	}
	if kern := firstLine(sections[secKernel]); kern != "" {
		s.Kernel = vitalsField(kern)
	}
	// The GPU section is the one a dump can legitimately deliver empty: the
	// script emits its marker whatever the vendor CLI does, and the CLI
	// answers nothing once the driver is unloaded, the tool is uninstalled,
	// or the machine is a VM. An empty answer therefore replaces what the
	// previous poll recorded instead of leaving the card and its driver on
	// the dashboard for the rest of the run. A section that never arrived
	// (a dump cut short before the last marker) leaves the last reading
	// alone, like every other section.
	if section, ok := sections[secGPU]; ok {
		devs := parseGPUs(section)
		s.GPUs = devs
		s.Drivers = nil
		if len(devs) > 0 {
			s.Drivers = make(map[string]string, len(devs))
			for _, dev := range devs {
				if d := dev.Driver; d != "" {
					s.Drivers[dev.Vendor] = d
				}
			}
		}
	}
	return loadsOK
}

// parseGPUs accepts either the nvidia-smi CSV or the rocm-smi JSON flavor of
// the GPU section, whichever the remote produced.
func parseGPUs(section string) []core.GPUDevice {
	if devs := gpu.ParseNvidiaSMI([]byte(section)); len(devs) > 0 {
		return devs
	}
	return gpu.ParseRocmSMI([]byte(strings.TrimSpace(section)))
}

func firstLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}

// splitSections cuts a vitals dump into the named sections its sectionMark
// lines introduce, keyed on the name that follows the mark. Line-wise matching
// is essential: substring splitting mis-nests consecutive empty sections
// because adjacent markers share their newline.
//
// A marker with no name, and any text before the first one, is dropped: this
// dump has no positional fallback left to put an unnamed block in, and a
// block nobody named is a block no field reads. A name that appears twice
// keeps the later block, the one the script wrote last.
func splitSections(out string) map[string]string {
	secs := make(map[string]string)
	var name string
	var cur strings.Builder
	flush := func() {
		if name != "" {
			secs[name] = cur.String()
		}
		cur.Reset()
	}
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimRight(line, "\r")
		// A marker is a line of the mark alone or the mark plus one name, so
		// a data line that merely starts with the mark is still data.
		if mark, ok := strings.CutPrefix(strings.TrimSpace(line), sectionMark); ok &&
			mark != "" && !strings.ContainsAny(mark, " \t") {
			flush()
			name = mark
			continue
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
	}
	flush()
	return secs
}

// trimQuotes strips one layer of matching quotes (PRETTY_NAME style) with
// strconv.Unquote, and returns the value verbatim when it is not a Go string
// literal. The local reader of the same field, /etc/os-release's PRETTY_NAME
// (internal/sysmon/sysmon_linux.go parseOSRelease), applies exactly that rule,
// and a value that is not a Go string literal is the case where a second rule
// would show the same file two different names: stripping one quote off each
// end turns PRETTY_NAME=""" into ", where the local panel shows """.
// The two readers are separate because the remote one runs on a value a shell
// sent and the local one reads the file itself, and neither package may import
// the other.
func trimQuotes(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s
}

// vitalsField is the shape a peer-supplied host-identity string takes in this
// program: one line, terminal-sanitized, and capped at core.ModelNameMax
// grapheme clusters, the same bound the rest of the tree puts on a
// server-chosen string. The cap counts clusters, so an accented letter or an
// emoji in a model name is never cut in half.
//
// The cap is load-bearing because firstLine bounds these values by nothing but
// the line the peer sent: the values come from the peer's /proc/cpuinfo,
// /etc/os-release and uname -r, and a 5 MB PRETTY_NAME would otherwise be a
// 5 MB field in the snapshot, re-sanitized by every renderer on every frame
// and written whole into --json.
func vitalsField(s string) string {
	// Decode the peer's bytes to valid UTF-8 at this boundary, the rule
	// internal/sysmon's kernelText states for the same three fields read
	// locally: a release string, a CPU model and a kernel version are
	// written by whoever built the image, and a build tool using another
	// encoding puts a Latin-1 or Shift-JIS byte in them. core.SanitizeText,
	// which every renderer applies downstream, drops an ill-formed byte
	// outright, so "Intel\xAECore" reached the operator as "IntelCore" with
	// the letter gone and no sign anything was lost, and the same field read
	// locally on that machine rendered with U+FFFD instead. The two readers
	// of one field have to agree.
	return core.ModelName(strings.ToValidUTF8(s, "�"))
}
