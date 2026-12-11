// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Process is one running agent CLI.
type Process struct {
	// PID is the OS process identifier.
	PID int
	// Tool is the agent name (claude, codex, pi, …).
	Tool string
	// Dir is the process's working directory, which is what attributes a
	// transcript to it.
	Dir string
	// Started is when the process began, as far as the OS reports it; the
	// zero time when the platform does not report it.
	Started time.Time
	// AllDirs is set for a process that writes sessions for every project,
	// not only its own working directory. dsh web is one: the server's cwd
	// is the harness tree, and the sessions it is filling belong to the
	// projects it was asked to work in.
	AllDirs bool
}

// Watch starts reading usage for this process, using its agent name and
// working directory. A dsh process with AllDirs reads every session store,
// because that is the work the server is doing.
func (p Process) Watch(since time.Time) *Watcher {
	return openWatch(p.Tool, p.Dir, since, p.AllDirs && canonicalTool(p.Tool) == "dsh")
}

// dshHosts reports whether this command line is the dsh server. It writes
// every project's sessions; a watch of only the server's cwd sees none of
// them.
func dshHosts(argv []string) bool {
	for _, a := range argv {
		if a == "web" {
			return true
		}
	}
	return false
}

// Process discovery is implemented per GOOS: discover_linux.go walks /proc,
// discover_darwin.go asks ps(1) and lsof(8), and platforms where a process's
// working directory cannot be read without native calls (unsupported.go)
// report nothing at all. None of those shells out to a helper binary to
// enumerate processes: only ps(1) and lsof(8), and only on macOS, where
// there is no procfs to read.

// discoverFailures latches the process-table read failure the platform
// Discover impls hit, so one line per outage names it: a /proc mount that
// vanished or a ps that cannot run otherwise reads exactly like a machine
// with no agents running, on every poll, for the life of the run. The latch
// is package state rather than a Watcher's, because Discover is the exported
// listing embedders call directly too, and its failure is the same fact
// either way.
//
// The key is the error text, and the latch clears only on a read that
// lands (noteDiscoverOK), so a table that keeps failing with ever-changing
// errors mints one entry per distinct text for the life of the process.
// Bounded like walkFailures (candidates.go): the oldest latch past the cap
// is dropped, and its next failure is a new outage to report anyway.
var discoverFailures sync.Map // error text -> *discoverFailure

// maxDiscoverFailures bounds discoverFailures: a real outage is one text,
// and the cap only bites on a host failing in constantly new ways.
const maxDiscoverFailures = 256

type discoverFailure struct {
	mu    sync.Mutex
	since time.Time
	seq   uint64
}

// discoverFailureSeq numbers latch insertions so the bound can drop the
// oldest without an order slice beside the map. The number is stamped at
// construction, before LoadOrStore picks a winner, so a stored entry's seq
// never moves under a concurrent bound.
var discoverFailureSeq atomic.Uint64

// auditDiscoverFailure records a process-table read that failed, once per
// distinct error until a read succeeds again (noteDiscoverOK). Repeats of
// the same failure add nothing, the way auditWalkFailure latches.
func auditDiscoverFailure(err error) {
	key := err.Error()
	v, loaded := discoverFailures.LoadOrStore(key, &discoverFailure{seq: discoverFailureSeq.Add(1)})
	f := v.(*discoverFailure)
	f.mu.Lock()
	first := f.since.IsZero()
	if first {
		f.since = pkgClock.Now()
	}
	f.mu.Unlock()
	if loaded && !first {
		return
	}
	if first {
		boundDiscoverFailures(key)
	}
	auditLogger().Warn("agent usage: process table unreadable; no agents can be discovered until it reads again",
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

// boundDiscoverFailures drops the oldest latches until the table is within
// maxDiscoverFailures, never the latch keep, which is the failure being
// reported now. It runs on a fresh latch only: a repeat failure adds no
// entry, so it must not sweep the latch it just touched.
func boundDiscoverFailures(keep string) {
	boundSeqLatches(&discoverFailures, maxDiscoverFailures, keep, func(v any) (uint64, bool) {
		f, ok := v.(*discoverFailure)
		if !ok {
			return 0, false
		}
		return f.seq, true
	})
}

// boundSeqLatches drops the oldest entries in table until it holds at most
// max entries, never keep. seqOf reports an entry value's latch sequence and
// whether the value is of the table's latch type; each caller reads its own
// type's seq the way its latch does (boundWalkFailures under the latch mutex).
func boundSeqLatches(table *sync.Map, max int, keep string, seqOf func(v any) (uint64, bool)) {
	type entry struct {
		key string
		seq uint64
	}
	var entries []entry
	table.Range(func(k, v any) bool {
		key, ok := k.(string)
		if !ok {
			return true
		}
		if seq, ok := seqOf(v); ok {
			entries = append(entries, entry{key: key, seq: seq})
		}
		return true
	})
	if len(entries) <= max {
		return
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.seq, b.seq) })
	for _, e := range entries[:len(entries)-max] {
		if e.key == keep {
			continue
		}
		table.Delete(e.key)
	}
}

// noteDiscoverOK closes a latched discovery outage, naming how long the
// table was unreadable the way the other latches in this tree do. A read
// that succeeds with nothing latched stays silent.
func noteDiscoverOK() {
	var downFor time.Duration
	found := false
	discoverFailures.Range(func(k, v any) bool {
		f := v.(*discoverFailure)
		f.mu.Lock()
		if age := core.Age(pkgClock.Now(), f.since); age > downFor {
			downFor = age
		}
		f.mu.Unlock()
		discoverFailures.Delete(k)
		found = true
		return true
	})
	if !found {
		return
	}
	attrs := []any{}
	if d := downFor.Round(time.Second); d > 0 {
		attrs = append(attrs, "down_for", d)
	}
	auditLogger().Info("agent usage: process table readable again; agent discovery resumed", attrs...)
}

// sortByPID orders a discovery result by process id, which is the order
// [Discover] documents on every platform. Each reader hands its matches back
// in whatever order its source produced them: /proc entries sort as strings
// (1, 10, 100, 11, 2), and ps orders by its own defaults, which are not pid.
// One sort here is what makes the guarantee a single one.
func sortByPID(procs []Process) {
	slices.SortFunc(procs, func(a, b Process) int { return cmp.Compare(a.PID, b.PID) })
}

// knownNames is the set of agent names a discovered process is matched
// against, keyed the way agentName looks them up: canonical (NFC, trimmed).
// Building it in one place keeps every platform's discovery walking the same
// convention as the registry it reads from.
func knownNames() map[string]bool {
	known := make(map[string]bool, len(knownAgents))
	for _, a := range Agents() {
		known[canonicalTool(a)] = true
	}
	return known
}

// splitASCIISpace splits on the ASCII space ps used to join a command into one
// line, dropping the empty words the padding produces. strings.Fields would
// split on every rune Unicode calls a space, and an argument may legally hold
// one: a macOS agent launched from "/Users/me/My Agents/claude-code" arrives
// as three words, the first two of which are the only ones agentName reads,
// so a Unicode space in that path would hide the agent entirely.
func splitASCIISpace(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' })
}

// agentName names the known agent a process is running, or "" when it is not
// one.
//
// The executable name alone is not enough: agents ship as node and bun scripts,
// so the process is called "node" and the agent name is in the command line.
// Both the kernel's short name (comm / ucomm) and the first two command-line
// words are checked, and only whole path components count, so a shell that
// merely mentions an agent in a later argument is not mistaken for one.
//
// Candidates are canonicalized the way definitions are, so the process name
// and the registered name are compared in one form. A binary named with a
// decomposed accent ("cafe" + U+0301, what a macOS file system stores) is
// otherwise missed by an agent registered precomposed in agents.json, and
// the running agent never shows up. The canonical spelling is returned, since
// that is the key SpecFor and sourceFor look up.
func agentName(comm string, argv []string, known map[string]bool) string {
	if t := resolveAgent(canonicalTool(comm), known); t != "" {
		return t
	}
	for i, a := range argv {
		if i > 1 || a == "" {
			break
		}
		if t := resolveAgent(canonicalTool(filepath.Base(a)), known); t != "" {
			return t
		}
	}
	return ""
}

// resolveAgent maps a process title onto the agent whose transcripts we read.
// Kimi Code's binary and argv0 are kimi-code; the adapter and the store are
// registered as kimi. kimi-code is not its own tool.
func resolveAgent(name string, known map[string]bool) string {
	if name == "kimi-code" {
		name = "kimi"
	}
	if known[name] {
		return name
	}
	return ""
}
