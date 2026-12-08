// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"sync"
	"time"
)

// usageSource reads usage for one working directory from somewhere other than
// an appendable transcript file. opencode keeps sessions in SQLite rather than
// JSONL, so it registers as a source instead of a file adapter.
//
// The contract is the same as everywhere else here: report what the agent
// recorded for this directory since this moment, or report nothing.
//
// dirs holds the spellings the process's directory can appear under, resolved
// and unresolved, because an agent records whichever it was started with and
// on macOS every temporary path is a symlink to another.
type usageSource interface {
	read(dirs []string, since time.Time) (values, bool)
}

// sessionCounts is one session's cumulative counters, snapshotted at attach
// so a continued session contributes only growth after that.
type sessionCounts struct {
	output   int64
	input    int64
	thinking int64
	context  int64
	sequence int64
	content  [32]byte
}

// sessionSource reports per-session cumulative counters. Watch snapshots
// them at attach so a continued session contributes only what it adds,
// matching the file adapters. A snapshot that fails is retried on the next
// poll rather than treated as "no sessions". The outer key is the database
// path, so two projects cannot collide on a session id.
//
// A zero since returns every session (the attach baseline). A non-zero
// since may restrict the read to sessions updated since then when the store
// supplies timestamps; untouched sessions contribute a zero delta.
type sessionSource interface {
	sessions(dirs []string, since time.Time) (map[string]map[string]sessionCounts, bool)
}

type snapshotUsageSource interface {
	readSnapshot(dirs []string, since time.Time) (values, map[string]map[string]sessionCounts, bool)
}

type fixedSessionSource map[string]map[string]sessionCounts

func (s fixedSessionSource) sessions([]string, time.Time) (map[string]map[string]sessionCounts, bool) {
	return s, true
}

// tokenSource reads timestamped usage, per-session counters, or both. The
// auxiliary counters cover OpenCode events with no usable timestamp.
type tokenSource struct {
	usage     usageSource
	session   sessionSource
	auxiliary sessionSource
}

func (s tokenSource) present() bool {
	return s.usage != nil || s.session != nil
}

var (
	sourcesMu sync.RWMutex
	sources   = map[string]tokenSource{}
)

// sourceFor returns the source registered for an agent, the runtime registry
// first and the build's built-ins second, so a source EnableOpenCodeDB
// withdrew stops being read. A registered entry that is not present counts as
// registered-and-off, not as a fall-through to the built-in. The built-ins
// come from builtinSource, a build-tagged function rather than a registry row
// so no source is installed at module load: a built-in cannot be left behind
// by a runtime switch meant for another agent, and it needs no owner to
// dispose it. The registry holds only what a runtime switch put there
// (opencode).
func sourceFor(tool string) (tokenSource, bool) {
	sourcesMu.RLock()
	s, registered := sources[tool]
	sourcesMu.RUnlock()
	if registered {
		return s, s.present()
	}
	s, ok := builtinSource(tool)
	return s, ok && s.present()
}

// EnableOpenCodeDB turns reading of opencode's SQLite session store on or off.
//
// It is gated twice on purpose. The build tag `sqlite` decides whether the
// database driver is linked in at all, since it is a large dependency for one
// agent, and this switch decides whether a program that has it actually opens
// the operator's session database. Neither gate implies the other.
//
// A watcher resolves its source on every poll, so calling this after Watch
// takes effect on the next poll in either direction: enabling starts reading
// a watcher built while off, and disabling stops one built while on (its
// sample holds where it was). It reports whether this build can read the
// store: false means the binary was compiled without `-tags sqlite`, and
// nothing was enabled.
func EnableOpenCodeDB(on bool) bool { return setOpenCodeDB(on) }
