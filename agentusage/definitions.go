// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
)

// knownAgents are the CLIs this package recognizes by name.
//
// Recognition and readability are separate questions: an agent here is one
// whose process can be identified, which is what makes it appear in Discover.
// Whether its tokens can be read is decided by the adapters in registry.go
// and the definitions below.
var knownAgents = []string{
	"agy", "claude", "clanker", "codex", "copilot", "crush", "cursor-agent",
	"dsh", "feynman", "gemini", "grok", "kimi", "microagent", "omp",
	"opencode", "pi", "prime-agent", "qwen",
}

// Agents lists every agent name this package knows: the recognized CLIs it was
// compiled with, the definitions [LoadDefinitions] registered, and the agents
// [RegisterSpec] added. Sorted and deduplicated, so an agent several of those
// name appears once.
//
// It is a list of names, not a promise: recognition and readability are
// separate questions, and the only two built-in names nothing here can read
// are crush and opencode, which need the sqlite build tag, opencode needing
// [EnableOpenCodeDB] on top. Use [Supported] to tell which of the names can be
// read on this machine right now.
func Agents() []string {
	out := slices.Clone(knownAgents)
	defsMu.RLock()
	for name := range defs {
		out = append(out, name)
	}
	defsMu.RUnlock()
	adaptersMu.RLock()
	for name := range adapters {
		out = append(out, name)
	}
	adaptersMu.RUnlock()

	slices.Sort(out)
	return slices.Compact(out)
}

// Spec describes where a defined agent keeps its transcripts, so live usage
// works for agents this package was not compiled to know about (pi and the
// CLIs built on it, in-house wrappers). The records are parsed generically:
// any JSONL whose objects carry recognizable token counters works, and one
// whose objects do not simply reports nothing.
type Spec struct {
	// Roots are directories to search, with ~ expanded. Blank entries are
	// ignored, and a spec with none left is not usable.
	//
	// {dir} in a root stands for the agent process's working directory, which
	// is what an agent keeping its transcripts inside the project it works in
	// needs (clanker keeps one under state/):
	//
	//	{"roots": ["{dir}/state"]}
	//
	// Roots name directories; the suffix chooses the files inside them.
	Roots []string `json:"roots"`
	// Suffix filters transcript files (default [DefaultSuffix]). Surrounding
	// whitespace is trimmed, and a value left blank by that falls back to the
	// default rather than matching nothing. Suffixes, when set, replaces it:
	// this field is then unused, and a value decoded from a file that spells
	// both is left holding the one the reader will use, so the value a caller
	// reads is the value the watcher applies.
	Suffix string `json:"suffix,omitempty"`
	// Suffixes matches several extensions, for an agent that writes more than
	// one (compressed by default, plain when compression is off). It replaces
	// Suffix when set, and blank entries among them are ignored.
	Suffixes []string `json:"suffixes,omitempty"`
	// Cumulative says the counters already include everything before them, so
	// the first value seen becomes a baseline. Default is per message.
	Cumulative bool `json:"cumulative,omitempty"`

	// HeaderCwd says the working directory appears once in a session header
	// rather than on every record, so ownership is decided from the head of
	// the file. Without it, a transcript whose usage lines carry no cwd is
	// attributed by location alone.
	HeaderCwd bool `json:"header_cwd,omitempty"`
}

// UnmarshalJSON decodes a spec and resolves its two suffix fields, so the
// value a caller reads back is the value a watcher will apply to it rather
// than both values with a precedence the caller has to know. A file spelling
// `suffix` and `suffixes` is not ambiguous to the reader, which reads only the
// list, but it is to a program that read the spec, changed Suffix and wrote
// the file back: the field it edited would have been the one out of force.
func (s *Spec) UnmarshalJSON(data []byte) error {
	type specFields Spec // the fields, without these two methods
	if err := json.Unmarshal(data, (*specFields)(s)); err != nil {
		return err
	}
	*s = s.resolved()
	return nil
}

// MarshalJSON writes the resolved form, so a value assembled in Go and a value
// read from a file produce the same file. Without it, a program that set
// Suffixes on a spec carrying a Suffix wrote a file naming both, which reads
// back with the Suffix gone: the change it made would appear to apply and then
// not be the one any watcher used.
func (s Spec) MarshalJSON() ([]byte, error) {
	// The alias, not the resolved Spec: a value of Spec's own type still
	// carries this method, so marshalling it would call the method again.
	type specFields Spec
	return json.Marshal(specFields(s.resolved()))
}

// resolved is the spec with one suffix field in force: the list where it holds
// a non-blank entry, the single value otherwise, trimmed. The adapter derives
// its filters the same way, so a spec, the file it writes and the adapter a
// watcher builds all agree on which field counts.
func (s Spec) resolved() Spec {
	out := s
	out.Suffix = core.TrimASCIIWS(s.Suffix)
	for _, suffix := range s.Suffixes {
		if core.TrimASCIIWS(suffix) != "" {
			// A suffix list is in force, so a single suffix beside it is not.
			out.Suffix = ""
			break
		}
	}
	return out
}

// canonicalTool is the map key for an agent name. Surrounding ASCII
// whitespace is not part of the name, and would otherwise make Watch miss
// a spec registered as "claude " while Discover reports "claude". The
// name is composed to NFC so "café" spelled NFD (e + combining acute,
// typical of a macOS-typed definitions file) and NFC (precomposed JSON)
// are one agent. Only ASCII padding comes off (core.TrimASCIIWS, the trim
// every other identity reader here uses): strings.TrimSpace also removes
// a U+00A0 or U+3000 edge, so a process named "claude"+NBSP would alias
// the built-in "claude" although no known agent has that name.
func canonicalTool(tool string) string {
	return norm.NFC.String(core.TrimASCIIWS(tool))
}

// specRoots is the usable transcript directories in spec. Blank entries are
// not roots, matching RegisterSpec.
func specRoots(spec Spec) []string {
	out := make([]string, 0, len(spec.Roots))
	for _, r := range spec.Roots {
		if core.TrimASCIIWS(r) != "" {
			out = append(out, r)
		}
	}
	return out
}

var (
	defsMu sync.RWMutex
	// The pi family keeps ordinary JSONL transcripts, so they need locations
	// rather than adapters. They ship here so both this tool and gauntlet read
	// them without a definitions file.
	defs = builtinDefs()
	// defsGen counts changes to defs: a load that registered an entry, or
	// ResetDefinitions. A watcher re-derives its adapter from a spec on every
	// poll; the spec it reads cannot have changed unless this moved, so an
	// unchanged counter turns that rebuild into a load.
	defsGen atomic.Uint64
	// unknownKeys is what the file most recently read named in a usage block
	// without a key to decode it from, as "agent: key" entries. Reset on every
	// load, so it describes the file in force rather than every file ever read.
	unknownKeys []string
)

// UnknownUsageKeys reports the usage keys the definitions file most recently
// read through [LoadDefinitions] named that this package does not decode, one
// "agent: key" entry per key and sorted. Nothing until a file is read, and
// nothing when every key it names is one [Spec] has a field for.
//
// A load that was refused leaves the previous answer in place: the file that
// would have named these keys is not the one in force. A load of a path with
// no file at it is not a refusal, and clears the answer.
func UnknownUsageKeys() []string {
	defsMu.RLock()
	defer defsMu.RUnlock()
	return slices.Clone(unknownKeys)
}

func bumpDefsGen() { defsGen.Add(1) }

// builtinDefs are the definitions compiled into this build, which
// ResetDefinitions restores.
func builtinDefs() map[string]Spec {
	// HeaderCwd: the session file's first record names the working directory,
	// and the usage lines after it do not. Without that, every session under
	// the store would count for every project.
	return map[string]Spec{
		"pi":          {Roots: []string{"~/.pi/agent/sessions"}, HeaderCwd: true},
		"prime-agent": {Roots: []string{"~/.prime/agent/sessions"}, HeaderCwd: true},
		"feynman":     {Roots: []string{"~/.feynman/sessions"}, HeaderCwd: true},
		"omp":         {Roots: []string{"~/.omp/agent/sessions"}, HeaderCwd: true},
	}
}

// ResetDefinitions drops every definition [LoadDefinitions] added, leaving
// the ones compiled into this build. It is the undo that call otherwise has
// none of, and the counterpart to [UnregisterSpec]: like it, the definitions
// registry is process-wide, so a program (or a test in one) that teaches this
// package an agent has to be able to take it back out.
//
// Agents registered with [RegisterSpec] are adapters rather than definitions
// and are left alone; UnregisterSpec removes those.
func ResetDefinitions() {
	defsMu.Lock()
	defer defsMu.Unlock()
	defs = builtinDefs()
	// The keys named in a usage block described a file this call is dropping,
	// so reporting them afterwards would name a file that is no longer in
	// force.
	unknownKeys = nil
	bumpDefsGen()
}

// SpecFor reports the transcript location registered for an agent, whether it
// was compiled in (the pi family) or loaded by [LoadDefinitions], and whether
// there is one at all. It is how a program that wrote a definitions file finds
// out what that file registered, since [LoadDefinitions] says nothing about
// entries it skipped and a skipped entry is otherwise indistinguishable from
// one that was never in the file.
//
// The name is canonicalized like everywhere else, so " pi " and "pi" name the
// same agent. Roots come back as written: ~ and {dir} are expanded per process
// when a watcher walks them, which is why a spec is the right thing to show a
// person and the resolved paths are not.
//
// An agent this package was compiled to read (claude, codex, dsh, …) is
// described by a built-in adapter rather than a definition, so SpecFor reports
// false for it; [Supported] is the question that covers every agent. That holds
// for one a definitions file tried to define as well, since LoadDefinitions
// skips an entry an adapter outranks.
func SpecFor(tool string) (Spec, bool) {
	tool = canonicalTool(tool)
	defsMu.RLock()
	defer defsMu.RUnlock()
	s, ok := defs[tool]
	if ok {
		s.Roots = slices.Clone(s.Roots)
		s.Suffixes = slices.Clone(s.Suffixes)
	}
	return s, ok
}

// Definition is one agent's entry in a definitions file. It is the type a
// program generates the file with, or edits it with, since the file is a
// documented input: an entry carrying only a usage block is what this package
// reads, and the rest describes how to launch an agent, which is not its
// business. A definition with no usage is kept by a round trip rather than
// dropped, so editing a file this package ignored does not delete the
// launch fields beside it.
//
// Extra holds the entry's remaining keys exactly as the file spelled them, so
// the same holds for them: a program that reads a file, changes a usage root
// and writes it back preserves the launch configuration it does not model
// rather than deleting it. The values are the raw JSON, which is what a
// program writing them needs (an arbitrary object, unmodeled here, has no Go
// type to hold). A key this package does decode is not accepted here, so an
// entry's two sources of truth cannot disagree.
type Definition struct {
	Usage *Spec                      `json:"usage,omitempty"`
	Extra map[string]json.RawMessage `json:"-"`
}

// UnmarshalJSON splits one entry into the usage block this package reads and
// the keys beside it, which it keeps rather than drops. A usage block that is
// present but not an object is an error, since every field a watcher will walk
// comes from it, and an entry that is not an object at all is an error for the
// same reason a null one is: the file cannot mean what it appears to mean.
//
// A program that embeds Definition in a struct of its own has to decode into a
// Definition and copy it across. encoding/json promotes this method to the
// outer type, so a struct that embeds Definition decodes through it with the
// whole document, and every field beside the embedded one is left at its zero
// value without an error. A program reading and writing a whole file should
// use [Definitions], which does the split itself.
func (d *Definition) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*d = Definition{}
	for k, v := range raw {
		if k == "usage" {
			if isJSONNull(v) {
				continue
			}
			var s Spec
			if err := json.Unmarshal(v, &s); err != nil {
				return err
			}
			d.Usage = &s
			continue
		}
		if d.Extra == nil {
			d.Extra = make(map[string]json.RawMessage, len(raw))
		}
		d.Extra[k] = bytes.Clone(v)
	}
	return nil
}

// MarshalJSON writes the usage block beside the keys the entry carried and
// this package does not model, so a file this package read and a program wrote
// again is the file it read. Keys are emitted in one object, sorted by
// encoding/json, which is a spelling a reader does not care about.
func (d Definition) MarshalJSON() ([]byte, error) {
	out := make(map[string]json.RawMessage, len(d.Extra)+1)
	for k, v := range d.Extra {
		if k == "usage" {
			continue // the Usage field is the one that spells it
		}
		out[k] = v
	}
	if d.Usage != nil {
		usage, err := json.Marshal(d.Usage)
		if err != nil {
			return nil, err
		}
		out["usage"] = usage
	}
	return json.Marshal(out)
}

// isJSONNull reports whether raw is the JSON null literal, which an agent
// entry may carry in place of an object. A null usage block is a launch-only
// entry as far as this package is concerned, so it decodes to no spec rather
// than to an error, the same as leaving the key out.
func isJSONNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// Definitions is a whole definitions file, keyed by agent name as written
// rather than canonicalized: LoadDefinitions canonicalizes on load, and a
// program rewriting a file should leave the spellings a person wrote alone.
// A nil entry is the `null` the file format forbids, and LoadDefinitions
// refuses the file rather than skipping it.
//
// An empty Definitions marshals as `{}`, the empty file LoadDefinitions
// accepts; a nil one marshals as `null`, which it refuses, so a program
// writing this file declares the map rather than leaving it unset.
type Definitions map[string]*Definition

// usageKeyNames lists the keys the usage block above decodes, in the order
// [UsageKeyNames] spells them to an operator. The two lists have to agree:
// the struct tags name what is read, this names what an operator can type.
var usageKeyNames = []string{"cumulative", "header_cwd", "roots", "suffix", "suffixes"}

// UsageKeyNames lists the keys a definitions file's usage block can spell, so
// a caller reporting an unknown one can say what the known set is without
// repeating it.
func UsageKeyNames() []string { return slices.Clone(usageKeyNames) }

// unknownUsageKeys returns one "agent: key" entry per key a usage block names
// that the struct above does not decode, sorted, or nothing when every key is
// one this package reads.
//
// A misspelled key is otherwise silent: "root" leaves the agent with no usable
// root, so it registers nothing and the dashboard shows an agent producing no
// tokens, which is what an agent that was never defined also looks like.
// Rejecting the file instead would be wrong in the other direction, since the
// file is gauntlet's format and a newer gauntlet may add a key here that this
// build does not read yet, so the key is reported rather than refused.
//
// The agent name is the one the file spells, not the canonical form, so the
// operator can find the line. The second decode reads the same bytes the typed
// one accepted, so a shape it rejects cannot reach here.
func unknownUsageKeys(data []byte) []string {
	var raw map[string]struct {
		Usage map[string]json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	known := make(map[string]bool, len(usageKeyNames))
	for _, k := range usageKeyNames {
		known[k] = true
	}
	var out []string
	for agent, entry := range raw {
		for key := range entry.Usage {
			if !known[key] {
				out = append(out, agent+": "+key)
			}
		}
	}
	slices.Sort(out)
	return out
}

// maxDefinitionsBytes bounds the agent definitions file. It is a JSON object
// of transcript locations, so a real one is a few kilobytes; a file past this
// is a mistake or an attack, and either way must not be read into memory to be
// rejected. The read is capped here rather than by a Stat so a file grown
// between the two cannot slip past the bound, and json.Unmarshal below builds
// a second copy of everything it decodes, so an uncapped read costs twice what
// the file is.
const maxDefinitionsBytes = 8 << 20

// ErrInvalidDefinitions is returned by LoadDefinitions when the file exists
// but cannot be used: invalid JSON, colliding agent names after normalization,
// or a file past maxDefinitionsBytes. JSON errors are wrapped, so errors.As
// still recovers the parse position.
var ErrInvalidDefinitions = errors.New("malformed agent definitions")

// ErrCollidingDefinitions marks an agents.json holding two names that NFC
// reduces to one canonical key, an overlap the per-name checks in
// LoadDefinitions cannot see. It is wrapped inside an [ErrInvalidDefinitions]
// error that names the file and both spellings, so a caller can tell a file
// whose JSON is wrong from one whose agent names are, and say which.
var ErrCollidingDefinitions = errors.New("agent names collide after NFC normalization")

// redactedError renders a diagnostic with the home directory folded out while
// keeping the wrapped cause reachable through errors.Is and errors.As.
//
// The fold has to run over the whole rendered message, not just the path this
// function interpolates: an *fs.PathError from the os package carries its own
// copy of the absolute path, so a message that names the file twice would leak
// the account through the second copy. Formatting the message and then
// discarding the chain to fold it would cost the callers their errors.Is
// checks, so the fold is a wrapper rather than a rewrite.
type redactedError struct {
	msg   string
	cause error
}

func (e redactedError) Error() string { return e.msg }
func (e redactedError) Unwrap() error { return e.cause }

// defsErr builds a LoadDefinitions diagnostic with the home directory folded
// out. Every error this function returns goes through it, since every one
// names a file under $HOME. The cause is joined rather than interpolated so
// errors.Is still matches every error named in the message, which is the
// contract LoadDefinitions documents for ErrInvalidDefinitions.
func defsErr(causes []error, format string, args ...any) error {
	return redactedError{
		msg:   redactStorePath(fmt.Sprintf(format, args...)),
		cause: errors.Join(causes...),
	}
}

// LoadDefinitions reads agent definitions from a JSON file, teaching this
// package about agents it was not compiled to know, including where they keep
// their transcripts:
//
//	{"myagent": {"usage": {"roots": ["~/.myagent/sessions"]}}}
//
// A missing file is not an error, since most machines have none. A malformed,
// oversize or unreadable one is: running with a half-loaded agent set is worse
// than refusing. The error names the file, with $HOME folded to "~" so the
// line can be pasted into issues; errors.Is matches ErrInvalidDefinitions for
// a file that exists but cannot be used.
//
// A definition may replace another definition, including one compiled into
// this build: the pi family is defined rather than adapted, so a file naming
// feynman with different roots redirects it. What it cannot displace is a
// registered adapter, built-in or installed by RegisterSpec, so a usage entry
// for an agent already read that way (claude, codex, dsh, ...) is skipped
// rather than registered, the same as one naming no roots. Registering it
// would leave SpecFor reporting roots no watcher reads. Use [RegisterSpec] to
// read such an agent elsewhere; it displaces the built-in for as long as it
// is held.
//
// Names are canonicalized before registration, so two spellings that NFC
// reduces to one key (NFD "café" beside precomposed "café") would silently
// overwrite each other in defs. That overlap is refused instead: the file is
// ambiguous about which spec the surviving key should hold, and silently
// keeping whichever entry iterates last makes the loaded agent set depend on
// map order. The registry is left untouched. That one cause is also
// [ErrCollidingDefinitions], so a caller can name it without reading the
// message.
//
// Entries are walked in sorted name order, so a file this call refuses always
// names the same entry, whatever order the JSON object decoded into.
//
// Loading is additive per name, so a second load of the same agent replaces
// that agent rather than adding a second copy. [ResetDefinitions] drops
// everything this call added.
func LoadDefinitions(path string) error {
	// Every diagnostic below names the file, and the file is an absolute path
	// under $HOME ($GAUNTLET_HOME/agents.json, or ~/.gauntlet/agents.json): it
	// names the account, and these are the lines pasted into issues. defsErr
	// folds the home out of all of them, the way warnIgnoredGauntletHome and
	// the ssh store's reader both spell the same path, so the reason the file
	// could not be used survives while the account name does not.
	data, err := readCapped(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// A file that is not there is not a file that was refused, so the
			// load still describes what is in force: nothing. The keys a
			// previous file named were named by that file, not this one.
			defsMu.Lock()
			unknownKeys = nil
			defsMu.Unlock()
			return nil
		}
		// A file that is there but cannot be read is a file that cannot be
		// used, which is the one thing ErrInvalidDefinitions names, so it
		// carries that error as well as the I/O failure. A caller asking
		// errors.Is whether this path is usable gets the same answer for a
		// permission failure, a directory passed by mistake, an oversized
		// file, and malformed JSON. The os error is joined, so errors.Is
		// against fs.ErrPermission and errors.As against *fs.PathError still
		// work through it.
		return defsErr([]error{ErrInvalidDefinitions, err}, "%s: %s: %v", ErrInvalidDefinitions, path, err)
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	var file Definitions
	if err := json.Unmarshal(data, &file); err != nil {
		return defsErr([]error{ErrInvalidDefinitions, err}, "%s: %s: %v", ErrInvalidDefinitions, path, err)
	}
	if file == nil {
		return defsErr([]error{ErrInvalidDefinitions}, "%s: %s: expected an object, not null", ErrInvalidDefinitions, path)
	}
	type pendingSpec struct {
		name string
		spec Spec
	}
	var pending []pendingSpec
	seen := make(map[string]string, len(file))
	// Sorted, not map order: every diagnostic below names the entry it stopped
	// on, and a run that named a different one of the same two from line to
	// line is a bug report nobody can reproduce. The order the pending specs
	// are applied in is settled the same way.
	for _, name := range slices.Sorted(maps.Keys(file)) {
		def := file[name]
		if def == nil {
			return defsErr([]error{ErrInvalidDefinitions}, "%s: %s: agent %q must be an object, not null", ErrInvalidDefinitions, path, name)
		}
		canonical := canonicalTool(name)
		if canonical == "" || def.Usage == nil {
			continue // a launch-only definition says nothing about tokens
		}
		if _, registered := registeredAdapter(canonical); registered {
			// A registered adapter, built-in or installed by RegisterSpec,
			// outranks every definition, so registering this entry would leave
			// SpecFor reporting transcript roots that Watch never reads.
			// Skipping keeps the registry the answer to "what did this file
			// register", which is how a program finds the entries a file
			// failed to apply.
			continue
		}
		if prev, dup := seen[canonical]; dup {
			return defsErr([]error{ErrInvalidDefinitions, ErrCollidingDefinitions},
				"%s: %s: %s: %q and %q both reduce to %q",
				ErrInvalidDefinitions, path, ErrCollidingDefinitions, prev, name, canonical)
		}
		// The decoded value is this call's own, and the registry takes it as it
		// stands, so there is nothing to copy out of.
		spec := *def.Usage
		if len(specRoots(spec)) == 0 {
			// A spec with no root registers nothing, so it cannot hold a
			// canonical name: recording it in seen would let a definition the
			// registry never sees veto the one that does.
			continue
		}
		seen[canonical] = name
		pending = append(pending, pendingSpec{name: canonical, spec: spec})
	}
	defsMu.Lock()
	defer defsMu.Unlock()
	unknownKeys = unknownUsageKeys(data)
	for _, p := range pending {
		defs[p.name] = p.spec
	}
	if len(pending) > 0 {
		bumpDefsGen()
	}
	return nil
}

// errDefinitionsTooLarge marks a definitions file past the cap. It is folded
// into ErrInvalidDefinitions at the call site, because a file too large to
// hold definitions is one LoadDefinitions already refuses, and the caller
// contract is that every refusal of a file that exists is that error: a
// second kind would split it in two for no reason a caller could act on.
var errDefinitionsTooLarge = errors.New("agent definitions file is too large")

// readCapped reads the definitions file whole, refusing one past
// maxDefinitionsBytes. One byte past the cap is read so a truncated file
// cannot decode as a complete document, the same shape snapshotValue applies
// to a transcript snapshot. A missing file is returned as the os error it is,
// so the caller keeps telling "no definitions here" apart from "definitions
// unreadable": the first is the ordinary case, the second is a fault.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxDefinitionsBytes+1))
	if cerr := f.Close(); cerr != nil && err == nil {
		// A Close on a network or FUSE mount is where a delayed read error
		// surfaces; handing back possibly truncated bytes would let them
		// decode as (or fail as) a definitions file they are not the whole
		// of, where reporting the close keeps "unreadable" distinct from
		// "absent" the way the open error above does.
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if len(data) > maxDefinitionsBytes {
		return nil, fmt.Errorf("%w: over %d bytes", errDefinitionsTooLarge, maxDefinitionsBytes)
	}
	return data, nil
}

// GauntletHomeEnv is the environment variable that relocates agents.json.
// Exported so the startup warning that names a value it cannot use spells it
// the way DefinitionsPath reads it, the way logcfg.LevelEnv and
// remote.PasswordEnv are shared with the top-level command.
const GauntletHomeEnv = "GAUNTLET_HOME"

// XDGDataHomeEnv is the XDG base directory opencode's session database is
// read under. Declared here rather than beside openCodeDBPath because that
// reader is behind the sqlite build tag and the startup warning that names a
// relative value is not: a build without the driver still has to say which
// variable the operator set.
const XDGDataHomeEnv = "XDG_DATA_HOME"

// OpenCodeDBEnv overrides the OpenCode session database path.
const OpenCodeDBEnv = "OPENCODE_DB"

// DefinitionsPath is where agent definitions live by default. It follows
// gauntlet's location so one file serves both tools.
//
// GauntletHomeEnv is honored only when absolute, the same rule the XDG base
// directories get in openCodeDBPath and defaultKnownHostsPath. A relative
// value would place agents.json under whatever directory the run started in,
// where a missing file is not an error: the defined agents would simply never
// appear, looking like agents producing no tokens. Falling back to the
// documented default keeps the run reading the file it always read; the
// startup warning (warnIgnoredGauntletHome) names the ignored value.
func DefinitionsPath() string {
	if h := core.TrimASCIIWS(os.Getenv(GauntletHomeEnv)); filepath.IsAbs(h) {
		return filepath.Join(h, "agents.json")
	}
	home := HomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".gauntlet", "agents.json")
}
