package gpu

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
)

const runTimeout = 2500 * time.Millisecond

// pipeGrace bounds Output's wait on the command's output pipes after the
// process exits or is killed by the context deadline: a grandchild inheriting
// stdout (nested shells, CLI wrappers) would otherwise hold the read end
// open past every deadline and pin the sampler's caller indefinitely.
const pipeGrace = 500 * time.Millisecond

type toolInfo struct {
	path string
	ok   bool
	at   time.Time // when the answer was recorded
}

var tools sync.Map // tool name -> *toolInfo

// toolRetry spaces out LookPath of a missing vendor CLI. A miss cached
// forever would blank the GPU row for a session that started before the
// driver module (or its bin dir) was on PATH.
const toolRetry = 30 * time.Second

// toolHitTTL is how long a resolved path is reused. A hit kept for the
// process lifetime would leave the GPU row empty for the rest of the session
// after a driver or container reinstall moved or removed the binary: the
// cached path is executed every poll, fails, and nothing re-resolves it. The
// window is long because a tool's location changes rarely, and re-resolving
// costs one directory scan per vendor per window rather than one per frame.
const toolHitTTL = 10 * time.Minute

// toolWindow is how long the recorded answer stands: a miss is retried on the
// short retry spacing, a hit on the long one.
func toolWindow(ok bool) time.Duration {
	if ok {
		return toolHitTTL
	}
	return toolRetry
}

// lookPath is exec.LookPath, swapped in tests.
var lookPath = exec.LookPath

// clock is the instant every cache in this package ages against: the vendor
// CLI path memo, the platform lookups, and the tool outage latch. It is a var
// so SetNow can expose it, matching sysmon and provider. Left on the wall
// clock, a sampler whose frames are stamped on a seeded timeline would decide
// its own frame's contents by how long the process happened to run, which is
// the one thing a replay cannot reproduce.
var clock = core.NewClock()

// SetNow overrides the clock this package's caches age against, restoring the
// wall clock for nil. Call it before sampling starts, the way
// sysmon.SetNow asks.
func SetNow(fn func() time.Time) { clock.Set(fn) }

func instant() time.Time { return clock.Now() }

func lookup(name string) (string, bool) {
	if v, ok := tools.Load(name); ok {
		ti := v.(*toolInfo)
		// A future stamp (a backward step, a replay clock behind the
		// stamp) floors to zero age and would pin a missing-tool verdict
		// until the clock catches back up; treat it as stale and re-look.
		if now := instant(); !ti.at.After(now) && core.Age(now, ti.at) < toolWindow(ti.ok) {
			return ti.path, ti.ok
		}
	}
	p, err := lookPath(name)
	// Absolutize before caching and refuse a cwd hit (exec.ErrDot,
	// returned alongside the relative path, not instead of it): caching a
	// bare or relative name means exec re-resolves it in whatever cwd the
	// sampler runs in at exec time, so a vendor-named plant in a project
	// directory toktop was launched from would run as the operator on the
	// first poll. internal/procs refuses the same plant for its Windows
	// shell; a vendor CLI is no safer.
	if errors.Is(err, exec.ErrDot) {
		p, err = "", exec.ErrNotFound
	} else if err == nil {
		abs, aerr := filepath.Abs(p)
		if aerr != nil {
			p, err = "", aerr
		} else {
			p = abs
		}
	}
	ti := &toolInfo{path: p, ok: err == nil, at: instant()}
	tools.Store(name, ti)
	return ti.path, ti.ok
}

// run invokes a vendor CLI and reports its stdout. A failure returns
// (nil, false) and is audited once per outage, not once per poll.
//
// name is the tool this build looks up and path is what lookup resolved it to.
// The outage latch is keyed by the name and the audit line carries the path:
// a resolved path changes when a driver is reinstalled or a symlink flips, and
// keying the latch by it would make one tool look like a new one every time
// the binary moved.
//
// The audit matters because the alternative is indistinguishable from the
// truth: a driver that has been unloaded, a wedged nvidia-smi, a container
// whose GPU device vanished all blank the GPU row, and a machine with no GPU
// at all looks identical on screen. Without a line naming the tool and its
// reason, an operator debugging a missing GPU readout has nothing to read.
//
// decode judges whether the output is usable and returns why it is not. It
// runs before noteRunOK, because a tool that exits 0 with output this build
// cannot read is not a tool that came back: clearing the outage first would
// log "answering again" for a tool that is producing nothing, and the GPU row
// would stay blank for the rest of the session with no line naming the cause.
// A nil decode means the exit status is the whole signal, for a tool whose
// empty answer is a valid answer.
func run(ctx context.Context, name, path string, decode func([]byte) error, args ...string) ([]byte, bool) {
	c, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(c, path, args...)
	cmd.WaitDelay = pipeGrace
	core.GroupKill(cmd)
	defer core.KillGroup(cmd) // a wrapper CLI's children do not outlive the poll
	// Capped like every HTTP body this process reads. Output would grow an
	// internal buffer for whatever the tool printed inside runTimeout, and a
	// wedged or hostile nvidia-smi on PATH has no reason to stop: the sampler
	// runs it several times per tick, so an uncapped read is a memory
	// exhaustion the dashboard cannot defend against. Over the cap the write
	// fails, the read end closes under the tool, and the call is audited and
	// reported as a miss like any other.
	out := core.NewCappedWriter(maxToolOutput)
	cmd.Stdout = out
	// Nothing here inherits a console output capacity: the tool writes to
	// a pipe, and a Windows vendor CLI inherits the console code page
	// instead of emitting the UTF-8 its parsers expect, so an OEM accent
	// arrives as the raw byte 0xE9 and the failure line below prints a
	// replacement glyph for the reason it cannot survive. Capture goes
	// through the same UTF-8 decode the darwin sampler applies to lsof
	// output (core.DropIllFormedBytes): ill-formed bytes are dropped,
	// never replaced, so the audit line stays valid UTF-8 and terminal
	// rendering of it never splits a sequence. Stdout is clean either
	// way — decode already rejected ill-formed JSON — so the drop only
	// shows on a failed run's stderr.
	errBuf := core.NewCappedWriter(maxToolOutput)
	cmd.Stderr = &utf8DropWriter{w: errBuf}
	if err := cmd.Run(); err != nil {
		noteRunFailure(name, path, err)
		return nil, false
	}
	b := out.Bytes()
	if decode != nil {
		if err := decode(b); err != nil {
			noteRunFailure(name, path, err)
			return nil, false
		}
	}
	noteRunOK(name, path)
	return b, true
}

// utf8DropWriter forwards writes to w with ill-formed UTF-8 dropped, so a
// tool's stderr — which inherits the console code page on Windows rather
// than UTF-8 — reaches the audit line as decodable text instead of a raw
// OEM byte. A multi-byte sequence split across two Write calls is held
// back until the rest of it arrives: os/exec delivers a tool's stderr in
// whatever chunks the pipe gives it, and checking each write in isolation
// would drop the first half of every split sequence. A trailing partial
// sequence at end of stream is simply never flushed, which is the same
// outcome as dropping it: it is ill-formed either way.
type utf8DropWriter struct {
	w    io.Writer
	pend []byte
}

func (d *utf8DropWriter) Write(p []byte) (int, error) {
	buf := make([]byte, 0, len(d.pend)+len(p))
	buf = append(buf, d.pend...)
	buf = append(buf, p...)
	// Hold back a trailing proper prefix of a multi-byte sequence: it may
	// complete in the next write. Everything before it is complete or
	// ill-formed, and DropIllFormedBytes settles which.
	hold := trailingUTF8Prefix(buf)
	keep := len(buf) - hold
	d.pend = append(d.pend[:0], buf[keep:]...)
	if _, err := d.w.Write([]byte(core.DropIllFormedBytes(buf[:keep]))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// trailingUTF8Prefix returns how many bytes at the end of b form a proper
// prefix of a multi-byte UTF-8 sequence (0-3). A lead byte that starts no
// valid sequence at all is ill-formed, not a prefix, and stays in the
// checked region so DropIllFormedBytes drops it.
func trailingUTF8Prefix(b []byte) int {
	// Find the lead byte of the last rune by scanning back over at most
	// three continuation bytes.
	lead := -1
	for i := len(b) - 1; i >= 0 && len(b)-i <= 4; i-- {
		c := b[i]
		if c < 0x80 {
			return 0 // ASCII: the last rune is complete.
		}
		if c >= 0xC0 {
			lead = i
			break
		}
		// Continuation byte: keep scanning for its lead.
	}
	if lead < 0 {
		return 0 // Stray continuations only: ill-formed, not a prefix.
	}
	c := b[lead]
	need := 0
	switch {
	case c >= 0xF0 && c <= 0xF4:
		need = 4
	case c >= 0xE0 && c <= 0xEF:
		need = 3
	case c >= 0xC2 && c <= 0xDF:
		need = 2
	default:
		return 0 // Overlong lead (C0/C1) or out of range (F5+): ill-formed.
	}
	have := len(b) - lead
	if have >= need {
		return 0 // Complete (or ill-formed): the checked region settles it.
	}
	for j := lead + 1; j < len(b); j++ {
		if b[j]&0xC0 != 0x80 {
			return 0 // Not a continuation: ill-formed, not a prefix.
		}
	}
	return have
}

// xpuUsable checks that xpu-smi answered in the JSON its -j flag promises. An
// empty device list is a legitimate answer (a host with no Intel device), so
// this judges the encoding and not the emptiness: a banner, an error string,
// or a driver that changed the shape all fail here while a quiet tool passes.
func xpuUsable(b []byte) error {
	if !json.Valid(b) {
		return errors.New("output is not JSON")
	}
	return nil
}

// auditLog is the logger for the vendor-CLI lines; a test swaps it for a
// handler it can read. The func value behind audit() is read and written
// under the SwapLogger's mutex, for the reason procs documents: Sample runs
// on the collector's poller goroutine while a swap can come from another,
// and a Go func value is two words.
var auditLog = logcfg.NewSwapLogger(logcfg.Logger)

func audit() *slog.Logger { return auditLog.Logger() }

// runState tracks whether a vendor CLI is currently failing, so the audit log
// records the start of an outage once and its end once, rather than one line
// per poll. A run lasting days would otherwise write a line every interval
// for a tool that was uninstalled hours ago.
//
// An entry is never removed. The keys are the vendor CLIs this build looks
// up, so the table is bounded at a handful, and dropping an entry on recovery
// loses a failure a concurrent poll had just recorded: the next failure reads
// as a fresh outage and the log says a tool failed twice for one run of it.
// Keyed by name rather than by resolved path for that bound to hold: lookup
// re-resolves after toolHitTTL, and a driver reinstall moves the binary.
var runState sync.Map // tool name -> *toolRun

type toolRun struct {
	mu     sync.Mutex
	failed bool
	since  time.Time
}

// noteRunFailure records the start of an outage. Repeat failures of a tool
// already recorded as failing add nothing: the line for the start of the
// outage named the reason, and every later poll would only repeat it.
func noteRunFailure(name, path string, err error) {
	s, _ := runState.LoadOrStore(name, &toolRun{})
	t := s.(*toolRun)
	t.mu.Lock()
	first := !t.failed
	if first {
		t.failed, t.since = true, instant()
	}
	t.mu.Unlock()
	if !first {
		return
	}
	audit().Warn("toktop: gpu vendor tool failed",
		"tool", logcfg.Field(name, logcfg.FieldCap),
		"path", logcfg.Field(path, logcfg.FieldCap),
		// RedactedField, matching the sibling outage lines: a vendor-tool
		// error can quote a device path or peer address, and Field here
		// left this line the one spelling its error unredacted.
		"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
}

// noteRunOK clears a recorded outage and says so, so a tool that comes back is
// distinguishable on the log from one that never failed.
func noteRunOK(name, path string) {
	s, ok := runState.Load(name)
	if !ok {
		return
	}
	t := s.(*toolRun)
	t.mu.Lock()
	if !t.failed {
		t.mu.Unlock()
		return
	}
	t.failed = false
	downFor := core.Age(instant(), t.since)
	t.mu.Unlock()
	audit().Info("toktop: gpu vendor tool answering again",
		"tool", logcfg.Field(name, logcfg.FieldCap),
		"path", logcfg.Field(path, logcfg.FieldCap),
		"down_for", downFor.Round(time.Second))
}

// maxToolOutput is the most stdout one vendor CLI may contribute. A healthy
// nvidia-smi answers a fixed handful of CSV lines well under this; the room
// above that is for a fleet of cards, not for output that grows without end.
const maxToolOutput = 1 << 20
