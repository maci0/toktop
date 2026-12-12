package remote

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/lockfile"
	"github.com/maci0/toktop/internal/logcfg"
)

// XDGConfigHomeEnv is the XDG base directory the host-key store lives under.
// Exported so the startup warning that names a value it cannot use spells it
// the way defaultKnownHostsPath reads it, the way PasswordEnv is shared with
// the top-level command.
const XDGConfigHomeEnv = "XDG_CONFIG_HOME"

// knownHostsFile is the trust-on-first-use store. Overridable in tests.
//
// XDGConfigHomeEnv is honored only when absolute. The XDG base-directory spec
// calls a relative value invalid, and honoring one would place the host-key
// pin store under whatever directory the run happens to start in: the store
// would vanish with the cwd, and a second run would re-TOFU. A relative value
// falls through to os.UserConfigDir, which rejects it by name, so the run
// fails at connect instead of quietly writing pins somewhere else.
//
// The fallback gets the same check. os.UserConfigDir builds its answer from
// $HOME when XDGConfigHomeEnv is unset, and a relative $HOME yields a relative
// config directory, which is the store that vanishes with the cwd all over
// again. An unusable home therefore names no store, and the run fails at
// connect rather than writing pins under the working directory.
var knownHostsPath = defaultKnownHostsPath

func defaultKnownHostsPath() string {
	if dir := core.TrimASCIIWS(os.Getenv(XDGConfigHomeEnv)); filepath.IsAbs(dir) {
		return filepath.Join(dir, "toktop", "known_hosts")
	}
	dir, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "toktop", "known_hosts")
}

// HostKeyStorePath is the store the next ssh connect reads and writes, or ""
// when this environment places none. Exported so the startup warning in
// cmd/toktop resolves the store the same way the connect does, rather than
// describing a fallback the reader does not take.
func HostKeyStorePath() string { return knownHostsPath() }

// storeMu serializes TOFU reads and writes inside this process, per store
// path. Handshake callbacks from one connection are sequential; the mutex
// covers concurrent connections and the file itself. It says nothing about
// other processes, which is what lockStore is for.
//
// The mutex is keyed by path so two stores cannot block each other, and it is
// taken inside lockStore rather than held across it: lockStore sleeps for up
// to storeLockWait waiting on a peer process, and a mutex held across that
// sleep would stall every concurrent handshake in the process, not just the
// one for the contended host. Holding it briefly around a read, as the
// trust-on-first-use probe does, costs no such wait.
//
// Entries are reference-counted and deleted when the last user lets go, so
// the table holds a path only while a section on it is running or queued.
// The previous never-deleted map kept one mutex per store path the process
// ever saw: production names one fixed path, but any caller (and every test
// tempdir) minting a fresh path per operation grew it without bound.
//
// The one caller that takes the mutex without acquireStoreMutex is a test
// holding a store's lock to prove another section waits: it takes the raw
// entry mutex (storeEntryFor) and no reference, so the entry stays live in
// the table for exactly as long as that raw lock is held literally, and
// production acquires racing it queue on the same entry. In production
// every holder goes through acquireStoreMutex's reference; a bare
// storeEntryFor entry with no reference is deleted only by a later
// zero-reference sweep, never while its raw mutex is locked, because the
// holder's own acquire incremented refs before it queued.
type storeEntry struct {
	mu   sync.Mutex
	refs int // guarded by storeMuTableMu
}

var (
	storeMuTableMu sync.Mutex
	storeMuTable   = map[string]*storeEntry{} // path -> entry
)

// storeEntryFor returns the live entry for path, minting it if none is live.
// Callers that lock it must hold a reference from acquireStoreMutex, except
// the test described on storeMuTable, which locks the returned mutex raw.
func storeEntryFor(path string) *storeEntry {
	storeMuTableMu.Lock()
	defer storeMuTableMu.Unlock()
	e, ok := storeMuTable[path]
	if !ok {
		e = &storeEntry{}
		storeMuTable[path] = e
	}
	return e
}

// acquireStoreMutex takes the per-path mutex for path and returns the release
// that hands the reference back. The entry is removed from the table when its
// last reference goes, and a later acquire for the same path mints a fresh
// entry: that is safe because removal happens only with no holder and no
// waiter left to exclude.
func acquireStoreMutex(path string) (release func()) {
	storeMuTableMu.Lock()
	e, ok := storeMuTable[path]
	if !ok {
		e = &storeEntry{}
		storeMuTable[path] = e
	}
	e.refs++
	storeMuTableMu.Unlock()
	e.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Unlock()
			storeMuTableMu.Lock()
			e.refs--
			if e.refs == 0 {
				delete(storeMuTable, path)
			}
			storeMuTableMu.Unlock()
		})
	}
}

// maxKnownHostsBytes bounds one store read. Each record is one line per
// pinned host; without the cap a padded store is read whole on every
// connect and reconnect for the life of the dashboard. Past the cap the
// store is refused, never read as holding no pins.
const maxKnownHostsBytes = 4 << 20

// readBoundedStore reads path under maxKnownHostsBytes, deferring Close.
func readBoundedStore(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxKnownHostsBytes+1))
	// A Close on a network or FUSE mount is where a delayed read error
	// surfaces; returning possibly truncated bytes would present a
	// partial store as holding no pins, so a close failure is a failed
	// read, as in loadSigner.
	if cerr := f.Close(); cerr != nil && err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if len(b) > maxKnownHostsBytes {
		return nil, fmt.Errorf("%s: over %d bytes; refusing a host-key store that large", path, maxKnownHostsBytes)
	}
	return b, nil
}

// The mutex only serializes this process. Two toktop processes (a dashboard
// and `toktop update`, or two dashboards) each snapshot the store, add a
// different host, and last-write the other away, losing a pin and forcing a
// re-TOFU on the next connect. The lock file below closes that window across
// processes: it is held for the whole read-modify-write, not just the write.
const (
	// storeLockSuffix names the lock file beside the store.
	storeLockSuffix = ".lock"
	// storeLockWait bounds how long a callback waits for another process to
	// finish its read-modify-write. The critical section is a read of a small
	// file and a rename, so this is generous; exceeding it means a peer died
	// holding the lock, which the stale check then breaks.
	storeLockWait = 5 * time.Second
	storeLockPoll = 20 * time.Millisecond
	// storeLockStale is how old a lock file has to be before it is assumed to
	// belong to a process that died mid-write and is broken. A live critical
	// section is a few milliseconds, so this is orders of magnitude clear of
	// it; without the break, one kill would wedge the store permanently.
	storeLockStale = time.Minute
)

// lockStore runs fn with the cross-process lock held beside path, so a peer
// process cannot take the store away mid read-modify-write. A lock left by a
// dead process is broken once it is older than storeLockStale, so the store
// cannot wedge.
func lockStore(path string, fn func() error) error {
	lock := path + storeLockSuffix
	// The lock lives beside the store, and the store's directory is created by
	// the write inside fn. On a first remote connect the directory does not
	// exist yet, the exclusive create fails with ENOENT rather than EEXIST, and
	// lockfile.With would run the read-modify-write with no lock at all: two
	// first contacts racing on a fresh install, the loser renaming away the
	// winner's pin, and the next connect re-trusting that host silently.
	// Create the directory first so the lock is always real.
	if err := ensureStoreDir(filepath.Dir(lock)); err != nil {
		return err
	}
	return lockfile.With(lock, path, lockfile.Policy{
		Wait:  storeLockWait,
		Poll:  storeLockPoll,
		Stale: storeLockStale,
	}, lockfile.Raw, fn)
}

// tofu returns a HostKeyCallback implementing trust-on-first-use against a
// small local store: first contact is remembered, changed keys are refused
// with both fingerprints so the operator can judge.
func tofu() (ssh.HostKeyCallback, error) {
	path := knownHostsPath()
	if path == "" {
		return nil, fmt.Errorf("cannot resolve config dir for host key store")
	}
	// Fail at Connect, not mid-handshake, if the store is unreadable.
	// A missing file is fine; the callback creates it on first contact.
	// A read-only probe takes the same per-path mutex the writer holds, so
	// it never observes this process half way through its own rewrite. It
	// waits for a rewrite in progress (a read and a rename) but never for
	// another process's lock: the store is replaced by rename, so a reader
	// sees either the old or the new file, never a partial one.
	release := acquireStoreMutex(path)
	var err error
	func() {
		defer release()
		_, err = readKnownHosts(path)
	}()
	if err != nil {
		return nil, err
	}
	// The four steps below are the store's integrity pass, and they are one
	// function rather than four here, so a caller that is not a connect can
	// run the same pass. See [CheckStore].
	settleStore(path)
	return func(hostname string, _ net.Addr, key ssh.PublicKey) error {
		// The store line is "host key", split on ASCII space when read
		// back, and readKnownHosts TrimSpaces the line first — which
		// trims Unicode whitespace, not only ASCII. A hostname carrying
		// one at an edge (a leading U+00A0) would pin, read back under a
		// different key than the lookup computes, and silently re-pin on
		// every contact, rotated key included. Reject every Unicode
		// space, not only the ASCII four, so a pin means what it reads.
		if strings.IndexFunc(hostname, unicode.IsSpace) >= 0 || strings.ContainsRune(hostname, '\x00') {
			return fmt.Errorf("invalid hostname %q: contains whitespace or newline", hostname)
		}
		// The store is keyed case-insensitively, as DNS is: without this a
		// target spelled ssh://Box.example and the same host spelled
		// ssh://box.example are two entries, and the second connection
		// silently re-trusts a host the operator already pinned. The composed
		// spelling is the other half of the same key: an accented host typed
		// in the NFD form a macOS terminal supplies is one host, and
		// readKnownHosts folds it the same way.
		storeKey := foldHost(hostname)
		// The written host field is the NFC spelling the key is folded
		// from, not the hostname as dialed: a host dialed decomposed
		// (cafe + combining acute) pinned under that spelling reads back
		// under the composed key here, but every other reader of the
		// store, ssh included, splits the line on bytes and sees the
		// decomposed host it was never handed. One spelling on disk.
		line := norm.NFC.String(hostname) + " " + string(ssh.MarshalAuthorizedKey(key))
		line = core.TrimASCIIWS(line)
		// The read and the write are one critical section, across processes
		// too: a store another toktop is rewriting under the read would make
		// this write resurrect the snapshot and drop whatever that process
		// had just pinned. lockStore serializes on the lock file; the mutex
		// is taken inside it so this process's wait for a peer never blocks
		// the file-lock wait of another host.
		return lockStore(path, func() error {
			release := acquireStoreMutex(path)
			defer release()
			store, err := readKnownHosts(path)
			if err != nil {
				return err
			}
			if old, ok := store[storeKey]; ok {
				// Compare the key material, not the whole line: a pinned
				// host whose target changed case is the same pin, not a
				// changed key.
				if pinKey(old) == pinKey(line) {
					return nil
				}
				return fmt.Errorf(
					"host key for %s changed!\n  stored:    %s (%s)\n  presented: %s (%s)\nrefusing to connect; remove the stale line from %s if this host was rebuilt",
					hostname,
					short(old), fingerprintOf(old),
					short(line), fingerprintOf(line),
					path)
			}
			store[storeKey] = line
			if err := writeKnownHosts(path, store); err != nil {
				return err
			}
			// First contact is the one moment the operator can still judge the
			// key. OpenSSH says so; a silent trust means a fresh config dir, a
			// different account, or a container with no store accepts whatever
			// key is presented, with nothing in the output to notice.
			// The backups this write leaves beside the store sit in the same
			// failure domain: losing the config directory loses all of them, and
			// the next connect re-trusts on first contact. Say so at the one
			// moment the operator can still copy them out (docs/RECOVERY.md).
			// Both copies are named, not only the backup: a restore reads the
			// freshest copy that parses (copiesByRecency), so a moment when the
			// displaced copy is the only one holding a pin is a moment an
			// instruction naming only the backup sends the operator out of the
			// directory with the older file.
			fmt.Fprintf(os.Stderr, "toktop: first use of %s, host key %s pinned to %s (backups: %s, %s; copy them out of this directory -- losing them means re-pinning on first contact)\n",
				hostname, short(line), fingerprintOf(line), backupPath(path), displacedPath(path))
			// The pin is also an audit event: the stderr line dies with the
			// alt screen, and the log is the only record that this host key
			// was trusted on first contact rather than rejected. The
			// fingerprint is the identifier an operator compares against
			// the host's own ssh-keygen output; the key blob itself stays
			// out, as it does everywhere else a pin is named.
			audit().Info("toktop: host key pinned on first use",
				"host", logcfg.Field(hostname, logcfg.FieldCap),
				"fingerprint", logcfg.Field(fingerprintOf(line), logcfg.FieldCap))
			return nil
		})
	}, nil
}

// readKnownHosts returns the pins the store holds, reading the store itself
// and, when it is not there *because a write was interrupted*, the two copies
// written beside it in turn:
//
//   - the backup copy, which every write refreshes, so a store lost, emptied
//     or overwritten by something else is read back rather than read as
//     "nothing pinned";
//   - the displaced copy, which replaceFile leaves when a kill lands between
//     the two renames it makes on Windows.
//
// The copies are consulted only where interruptedWrite finds the marks of a
// write that did not finish. A store that is simply gone is a different state:
// deleting it is how an operator re-pins a host on purpose, after a key change
// they have checked, and handing back the backup would silently undo that and
// pin them to the very key they just rejected. The backup exists on every
// write, so its presence alone proves nothing; a leftover staging file or a
// displaced copy is the evidence that this store went missing mid-write rather
// than by hand.
//
// The two copies are read freshest first (copiesByRecency), so a store
// recovered from whichever one was written last does not lose the pins the
// other had.
//
// Either way the pins are enforced, not merely returned: the caller compares
// them against the presented key. A store that is gone with neither copy
// beside it has nothing to recover, and the empty map it returns is the one
// honest reading left.
//
// A record is only a pin if its key parses. Lines that are blank or comments
// are skipped; anything else must be `host key-type base64`, optionally with a
// trailing comment, and must parse as an authorized key.
//
// Two shapes are refused rather than skipped, because skipping either one
// silently drops a pin and the next connection re-TOFUs the host, which is
// exactly what the store exists to prevent:
//
//   - A malformed record (a truncated last line from a hand edit or a
//     filesystem that lost the tail). Reading it as an empty store turns
//     corruption into a forced re-trust.
//   - A host recorded twice with different keys. The map would keep the last
//     one, so appending a line to the file overrides an existing pin without
//     rewriting it, and the original pin is gone with no trace.
//
// A file that parses to no records at all is refused for the same reason: it
// is not a store anybody can have written, because every writer emits at
// least the host it just pinned. Zero length, or comments and blanks alone, is
// a store that lost its contents, and reading it as "nothing pinned yet"
// re-trusts every host on the next connect with nothing in the output.
//
// The same host repeated verbatim is a no-op, not an error: re-running a
// migration that concatenated the file must not brick the store.
//
// A file that does not parse is still refused rather than replaced by a copy
// that does: a copy predating the last write is missing pins, and reading it
// in place of a damaged store would re-trust every host the missing pins
// covered. The error names a copy that parses, because a damaged store is the
// one loss the operator repairs by copying a file back, and naming the
// unbroken one is what turns the refusal into a repair.
func readKnownHosts(path string) (map[string]string, error) {
	candidates := []string{path}
	if interruptedWrite(path) {
		candidates = append(candidates, copiesByRecency(path)...)
	}
	var copyErr error
	for i, candidate := range candidates {
		b, err := readBoundedStore(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		store, err := parseKnownHosts(candidate, b)
		if err != nil {
			// The store itself is refused rather than replaced by a copy
			// that parses, for the reason above. A copy is different: it is
			// already the fallback, so a copy that does not parse is passed
			// over for the next one rather than ending the recovery. A
			// damaged fresher copy (a tail a filesystem lost) must not hide
			// an older copy that still parses and holds pins.
			if i == 0 {
				return nil, withRecoveryHint(err, path)
			}
			if copyErr == nil {
				copyErr = err
			}
			continue
		}
		return store, nil
	}
	if copyErr != nil {
		// Every copy that could stand in for a lost store was tried and none
		// parsed. Refuse rather than read as empty: reading as empty would
		// re-trust every host silently.
		return nil, copyErr
	}
	return map[string]string{}, nil
}

// withRecoveryHint appends the copy of the store that still parses to a read
// that refused the store, and the one command that puts it back. The error is
// wrapped rather than replaced, so the record that could not be read stays the
// part an operator reads first.
func withRecoveryHint(err error, path string) error {
	copy, ok := freshestParsedCopy(path)
	if !ok {
		return err
	}
	return fmt.Errorf("%w; %s still parses, so the pins this file held can be restored with: %s",
		err, copy, restoreCommand(copy, path))
}

// freshestParsedCopy returns the copy beside the store that a read would
// accept, in the order a read would try them, and false when none of them
// parses. A copy that is missing, unreadable, or damaged is not named: the
// hint is a command an operator is meant to run, and one that restores a file
// toktop would then refuse is worse than no hint.
func freshestParsedCopy(path string) (string, bool) {
	for _, candidate := range copiesByRecency(path) {
		b, rerr := readBoundedStore(candidate)
		if rerr != nil {
			continue
		}
		if _, perr := parseKnownHosts(candidate, b); perr == nil {
			return candidate, true
		}
	}
	return "", false
}

// parseKnownHosts turns store bytes into pins, naming path in every error so
// a store that must be repaired by hand says which file it is looking at.
func parseKnownHosts(path string, b []byte) (map[string]string, error) {
	out := map[string]string{}
	for n, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		host, rest, ok := strings.Cut(line, " ")
		if !ok {
			return nil, malformedPin(path, n, line, "no key after the host")
		}
		rest = strings.TrimSpace(rest)
		// An older writer emitted the host twice on one line. The second copy
		// is dropped before parsing, so such a record still reads as a pin.
		rest = strings.TrimSpace(strings.TrimPrefix(rest, host+" "))
		if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(rest)); err != nil {
			// The library's message quotes the blob it choked on, raw, so it
			// carries store bytes to a terminal on its own. It goes through
			// the same snippet as the line.
			return nil, malformedPin(path, n, line, core.Snippet([]byte(err.Error())))
		}
		record := host + " " + rest
		key := foldHost(host)
		if prev, dup := out[key]; dup && pinKey(prev) != pinKey(record) {
			return nil, fmt.Errorf("%s: host %s is recorded twice with different keys; refusing to pick one", path, core.Snippet([]byte(host)))
		}
		out[key] = record
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: holds no host records; an emptied or truncated store cannot re-trust these hosts, so restore it from a copy or delete it to pin them again on purpose", path)
	}
	return out, nil
}

// copiesByRecency returns the copies beside the store, freshest first.
//
// A store recovered from a copy costs a pin for every host that copy predates,
// so the copy carrying the most pins is the one to read, and a fixed order gets
// that wrong. The backup is normally the fresher file, being the content of the
// last write, while the displaced copy is whatever replaceFile moved aside,
// which is the content before it. mtime decides rather than that assumption,
// because the case where the assumption fails is the one that costs pins: a
// write whose backup could not land leaves a backup older than the displaced
// copy, and reading the backup hands back the store as it was before the
// failure. A copy that cannot be dated sorts last, and the backup stays ahead of
// the displaced copy on a tie, which is the order a store written without a
// kill prefers.
func copiesByRecency(path string) []string {
	type copy struct {
		path string
		at   time.Time
	}
	copies := []copy{{path: backupPath(path)}, {path: displacedPath(path)}}
	for i := range copies {
		if info, err := os.Stat(copies[i].path); err == nil {
			copies[i].at = info.ModTime()
		}
	}
	slices.SortStableFunc(copies, func(a, b copy) int { return b.at.Compare(a.at) })
	paths := make([]string, len(copies))
	for i, c := range copies {
		paths[i] = c.path
	}
	return paths
}

// pinKey returns the key material of a stored record, which is everything
// after the host field, less any trailing comment the record is allowed to
// carry. Two records with the same pinKey are the same pin however their host
// was spelled; a comment is not part of the key, so a store written by another
// tool that annotates its lines is not read as a changed key.
func pinKey(record string) string {
	_, rest, ok := strings.Cut(record, " ")
	if !ok {
		return record
	}
	rest = cutTrailingComment(strings.TrimSpace(rest))
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(rest))
	if err != nil {
		return rest
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

// malformedPin names the file and the line so a store that must be repaired
// by hand says which one. The line is quoted through the snippet cap: a
// truncated record can be an arbitrary tail, and it is attacker-shaped input
// reaching a terminal.
func malformedPin(path string, n int, line, why string) error {
	return fmt.Errorf("%s: line %d is not a valid host record (%s): %s", path, n+1, why, core.Snippet([]byte(line)))
}

// atomicWriteFile writes contents to path through a temp file in the same
// directory, so a reader never sees a half-written store. The temp file is
// owner-only from the moment it is created, and [core.DiscardStaged] removes it
// unless the rename landed.
func atomicWriteFile(path, contents string) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), knownHostsTempPrefix+"*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed := false
	defer func() {
		var cerr error
		if !closed {
			cerr = tmp.Close()
		}
		err = core.DiscardStaged(tmpName, errors.Join(err, cerr))
	}()
	if _, err := tmp.WriteString(contents); err != nil {
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	closed = true
	return replaceFile(tmpName, path)
}

// ensureStoreDir makes dir exist at 0700 on POSIX. MkdirAll's mode applies
// only to directories it creates, so a store directory an earlier tool, an
// installer or a restored archive left at 0755 kept that mode while the
// store inside it was written 0600: on a shared host every account could
// list the directory and read the lock, and on a restored directory the
// archive's mode, not the store's, decided who could read the pins. 0700 is
// the mode a first write creates the directory with, so tightening an
// existing one to match is the same promise rather than a new one. A
// directory that cannot be tightened is reported by the caller, never
// silently left wider.
//
// Windows has no permission bits: Go reports ACL-derived modes there and
// os.Chmod manages only the inherited read-only flag, so a chmod to 0700
// does not tighten anything — it strips the directory's ACL protections
// that inherited the per-user %AppData% default. The mode tightening is
// therefore POSIX-only (storeDirMode helper); on Windows the directory is
// still created and both entries are still flushed the same way.
//
// Both halves are flushed, here rather than only in writeKnownHosts: the
// other caller is lockStore, which creates the directory so a first
// connect's lock can exist, and a restore or copy rewrite driven through
// that lock writes a store whose directory entry a crash can still take
// with it. Creating dir is a change to its parent and tightening its mode
// is a change to dir itself, so each gets the flush that matches it
// (core.SyncDir on the parent, a sync on dir). Without either, the
// guarantee every other write of the store makes — a write that reported
// success is on disk — stopped at the directory the store lives in.
func ensureStoreDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if storeDirPrivate(fi.Mode().Perm()) {
		// An existing dir keeps its entry; only a directory this call
		// created needs its parent flushed, and flushing an existing
		// one is harmless. Syncing unconditionally keeps the
		// created-or-existing question out of the durability answer.
		return syncDirEntry(dir)
	}
	if err := tightenStoreDir(dir); err != nil {
		return err
	}
	return syncDirEntry(dir)
}

// syncDirEntry reports whether dir's own entry and mode survive a crash:
// its mode is metadata on dir's inode, so dir is synced (SyncDir on dir
// itself does that), and dir's entry lives in its parent, so the parent is
// synced too. A flush that fails is returned rather than dropped, for the
// reason core.SyncDir gives: this is the step that makes the mkdir durable,
// and deciding what an unflushable directory means is the caller's.
func syncDirEntry(dir string) error {
	if err := core.SyncDir(dir); err != nil {
		return err
	}
	if err := core.SyncDir(filepath.Dir(dir)); err != nil {
		return err
	}
	return nil
}

func writeKnownHosts(path string, store map[string]string) error {
	dir := filepath.Dir(path)
	if err := ensureStoreDir(dir); err != nil {
		return err
	}
	// The first write creates the store directory, and syncStoreDir flushes
	// only that directory: a crash can then lose the directory entry itself,
	// taking the durable store and its copy with it and reading as a fresh
	// re-TOFU. Flushing the parent makes the directory the rename lands in
	// survive the crash the rename was flushed for.
	if err := core.SyncDir(filepath.Dir(dir)); err != nil {
		return fmt.Errorf("created %s, but the directory is not durable and a crash can lose the store inside it: %w",
			core.RedactHome(dir), err)
	}
	var b strings.Builder
	for _, host := range slices.Sorted(maps.Keys(store)) {
		b.WriteString(store[host] + "\n")
	}
	// A leftover the sweep could not unlink is not a reason to fail the
	// write: the pins are being written either way, and the sweep runs
	// before it only to keep the directory tidy. It is reported rather than
	// dropped, so an operator looking at a directory holding an unverified
	// staging file learns which one left it.
	if err := core.SweepStaleTemps(dir, knownHostsTempPrefix, time.Now()); err != nil {
		audit().Warn("toktop: staging file beside the host key store not removed",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
	}
	if err := atomicWriteFile(path, b.String()); err != nil {
		return err
	}
	// The store is durable at this point, so a copy that does not land is a
	// warning rather than a failed write: the pin is pinned either way, and
	// reporting an error here would leave the operator with a pin to distrust.
	if err := writeBackup(path, b.String()); err != nil {
		audit().Warn("toktop: host key store backup not written",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
	}
	return nil
}

// interruptedWrite reports whether the store is missing because a write did
// not finish, which is the only state where the copies beside it stand in for
// it. A leftover staging file is a write that died between creating the
// temporary and renaming it over the store; a leftover displaced copy is a
// Windows replaceFile that died between its two renames. Either one is
// evidence, and neither can be produced by an operator removing the file, so
// a store deleted on purpose reads as empty and re-pins on the next connect.
func interruptedWrite(path string) bool {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return false
	}
	displaced := filepath.Base(displacedPath(path))
	for _, e := range entries {
		if !e.IsDir() && interruptedMark(e.Name(), displaced) {
			return true
		}
	}
	return false
}

// interruptedMark reports whether a file beside the store is one of the marks
// a write that did not finish leaves. It is the one definition of the set, so
// the marks clearInterruptedWrite removes cannot drift from the ones that
// make a copy stand in for the store: a mark the check ignores and the clear
// removes leaves a loss nothing will ever read, and a mark the clear leaves
// and the check counts outlives the recovery that spent it.
func interruptedMark(name, displaced string) bool {
	return strings.HasPrefix(name, knownHostsTempPrefix) || name == displaced
}

// clearInterruptedWrite removes the marks a killed write left beside a store
// that has just been recovered: the staging files it created and never
// renamed, and the copy replaceFile moved aside and never replaced.
//
// The evidence is spent by the restore that acted on it. The store is back and
// carries every pin, and writeKnownHosts has left a refreshed copy beside it,
// so nothing here is the last record of anything. Left in place, a mark keeps
// answering for a loss already repaired, and the re-pin gesture stops being
// one: deleting the store to accept a host's new key finds a mark beside it,
// and the copy is handed back with the rejected key in it. A mark outlives
// its repair until the next write sweeps it, which is StaleTempAge away at the
// earliest.
//
// Callers hold the store lock, which no writer of the store can be inside, so
// every mark found here belongs to a write that is already dead.
func clearInterruptedWrite(path string) {
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	displaced := filepath.Base(displacedPath(path))
	for _, e := range entries {
		if e.IsDir() || !interruptedMark(e.Name(), displaced) {
			continue
		}
		mark := filepath.Join(dir, e.Name())
		// A mark this cannot delete is the one the re-pin gesture keys on, and
		// readKnownHosts hands the store back from the displaced copy whenever
		// the store is deleted on purpose. Reported, so the operator can clear
		// it: the write that recovered the store reported success, and this is
		// what it left behind.
		if rerr := core.DiscardStaged(mark, nil); rerr != nil {
			audit().Warn("toktop: interrupted-write mark not removed beside the host key store",
				"path", logcfg.RedactedField(core.RedactHome(mark), logcfg.FieldCap),
				"error", logcfg.RedactedField(rerr.Error(), logcfg.FieldCap))
		}
	}
	if serr := core.SyncDir(dir); serr != nil {
		audit().Warn("toktop: host key store recovery not durable",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"error", logcfg.RedactedField(serr.Error(), logcfg.FieldCap))
	}
}

// restoreStore rewrites a store that an interrupted write left present only
// under one of the copies beside it. It does nothing when the store is where it
// belongs, when its absence is deliberate, or when a write left no staging
// marks (interruptedWrite), and it takes the cross-process lock rather than
// the bare in-process mutex, because a peer toktop may be mid-write: a restore
// that raced one would undo the pin that write had just recorded.
//
// A restore spends the marks that justified it (clearInterruptedWrite): once
// the store is back, they are the evidence of a loss that no longer happened,
// and leaving them would turn the next deletion into a second, unwanted one.
//
// settleStore is the store's integrity pass, in the order a connect and a
// startup check both need it: read-recovery first (a store that survived only
// under a copy beside it is put back), then the copy check and the
// operator-restore settle (both read the store restoreStore may have just
// written), then the superseded-copy clear, which keys off a store that parses.
//
// Best effort throughout, and every failure is reported rather than returned:
// readKnownHosts already refuses a store it cannot parse, so these steps run
// only on stores that do read, and their work is tidying the state beside the
// store so the *next* run is not the one that discovers it. A step that fails
// must not fail a connect over a backup that matters only if the store is lost.
func settleStore(path string) {
	restoreStore(path)
	checkStoreCopy(path)
	settleOperatorRestore(path)
	clearSupersededCopy(path)
}

// CheckStore runs the store's integrity pass without connecting to anything,
// and reports whether this environment names a store at all.
//
// A run with no ssh:// target never reaches tofu(), so before this the pass
// ran only on a connect: a run that attached to http:// endpoints, ran --demo,
// or did a local --once left a store whose copy was missing or damaged exactly
// as it found it, silently, for the whole run. The store is the only state
// toktop writes that a copy protects and the copy is the only backup of it, so
// a run is the wrong place to learn that backup is unusable: whether this run
// dials a host or not, the store is what the next one reads.
//
// It is a no-op where the environment names no store (an unusable home, a
// relative XDG_CONFIG_HOME). That case is warnNoHostKeyStore's line to print,
// which the caller has done by the time a run gets here.
func CheckStore() bool {
	path := knownHostsPath()
	if path == "" {
		return false
	}
	settleStore(path)
	return true
}

func restoreStore(path string) {
	// Only a store that is actually gone is worth a lock. Taking one on every
	// connect would make a dashboard pay a peer's full storeLockWait to learn
	// there is nothing to restore, which is a cost the connect cannot justify
	// for a state that is already correct.
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return
	}
	// A store an operator deleted is a re-pin request, not a loss to repair:
	// writing the backup back here would re-pin the key they just rejected.
	if !interruptedWrite(path) {
		warnDeletedStore(path)
		return
	}
	err := lockStore(path, func() error {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return nil
		}
		if !interruptedWrite(path) {
			return nil
		}
		release := acquireStoreMutex(path)
		defer release()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return nil
		}
		store, err := readKnownHosts(path)
		if err != nil {
			return err
		}
		if len(store) == 0 {
			audit().Warn("toktop: host key store was missing and its backup holds no pins",
				"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap))
			return nil
		}
		audit().Warn("toktop: host key store was missing, pins recovered from its backup",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap))
		if err := writeKnownHosts(path, store); err != nil {
			return err
		}
		clearInterruptedWrite(path)
		return nil
	})
	if err != nil {
		audit().Warn("toktop: host key store not restored from its backup",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
	}
}

// warnDeletedStore reports a store that is gone while a copy of it still
// parses beside it.
//
// The copy is not read back. An operator who removed the store to accept a
// host's new key must not have that key handed to them again by the copy, and
// the absence of the store is the whole signal that they meant it. What the
// warning carries is what the removal cost, and the command that undoes it if
// the removal was not theirs.
//
// Without it the deletion is silent. Nothing else logs a store that is simply
// absent, because absent is the re-pin gesture, so an accidental removal (a
// config reset, a cleanup script, a sync that dropped it) is first reported by
// the next connect trusting a host the operator had already pinned, which is
// the interception the store exists to refuse. The copy sitting beside the
// missing store is the only evidence left of what was lost, and it is evidence
// nobody would otherwise look at.
//
// Nothing is said when no copy parses: there is nothing to restore, and a
// first run on a host with no store yet is not a loss.
func warnDeletedStore(path string) {
	copy, ok := freshestParsedCopy(path)
	if !ok {
		return
	}
	audit().Warn("toktop: host key store was removed, so every pin it held is dropped",
		"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
		"copy", logcfg.RedactedField(core.RedactHome(copy), logcfg.FieldCap),
		"restore", logcfg.RedactedField(core.RedactHome(restoreCommand(copy, path)), logcfg.FieldCap))
}

// settleOperatorRestore finishes the recovery an operator's own copy performed.
//
// The command printed above restores the store, and the store coming back is
// only the first half of the state that loss leaves. Two things beside it are
// then wrong, and neither is fixed by the copy itself:
//
//   - A staging file or a displaced copy the killed write left is still there,
//     so interruptedWrite reads a store that is present as one a write did not
//     finish. That outlasts the repair: the next rm, the re-pin gesture, is
//     answered from the copy and hands back the key the operator deleted the
//     store to reject. clearInterruptedWrite spends the marks, and it is safe
//     on a store that is present, so the operator does not have to know which
//     of the two kinds of loss they had.
//   - The copy the store was copied from is now older than the store it was
//     copied into, which staleStoreCopy reports on every connect from then on.
//     The report is true and the gap closes the moment one write lands, but
//     the operator who was told to copy a file back has no write coming.
//     Refreshing it here closes the gap now, from the store that was just put
//     back rather than from the copy, so the copy ends up either the store's
//     twin or the one a later write makes.
//
// Neither step can lose a pin: both read the store that was restored, and the
// copy is rewritten from those bytes. A step that fails is reported rather than
// taken as a restore that did not happen, and the restore itself is already
// done before any of it runs, which is why the failures are warnings.
func settleOperatorRestore(path string) {
	if !interruptedWrite(path) && staleStoreCopy(path) == "" {
		return // healthy: nothing a restore left behind to spend or refresh
	}
	if why := staleStoreCopy(path); why != "" {
		audit().Warn("toktop: host key store copy is not current after a restore",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"reason", why)
	}
	// The lock every writer of the store takes, so a connect pinning a host
	// at this moment is waited for rather than having the copy rewritten
	// underneath it.
	err := lockStore(path, func() error {
		release := acquireStoreMutex(path)
		defer release()
		b, err := readBoundedStore(path)
		if err != nil {
			return err
		}
		if _, err := parseKnownHosts(path, b); err != nil {
			// A store that does not parse is not one an operator put back,
			// and readKnownHosts has already refused it. There is nothing to
			// copy, and the marks are not spent on a store that is still the
			// loss it was.
			return err
		}
		if err := writeBackup(path, string(b)); err != nil {
			return err
		}
		clearInterruptedWrite(path)
		return core.SyncDir(filepath.Dir(path))
	})
	if err != nil {
		audit().Warn("toktop: host key store restore not settled",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
		return
	}
	audit().Warn("toktop: host key store restored from a copy beside it, its marks cleared and its copy brought current",
		"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap))
}

// checkStoreCopy re-creates the copy the store is recovered from when that
// copy is missing, damaged, or older than the store, and reports it.
//
// A copy that could not be written is warned about once, at the write, by
// writeKnownHosts. That is the only word the operator gets: a run that never
// connects again leaves the store with no copy beside it and nothing further
// said about it, so the store silently becomes the only record of every pin
// on the host. The gap is a state rather than a moment, and the next connect
// is where it can be seen and closed.
//
// The store is the source, never a copy: it is the file readKnownHosts parsed
// on this connect, so the pins copied are the pins in force, and copying it
// is the one write that cannot lower the RPO. A copy that parses and is not
// older than the store is left alone, which is the case every healthy run
// takes and the only one that does no work.
//
// A store that is gone is the one state this writes nothing in, because the
// copy beside it is then the only record of every pin on the host. See the
// lock body below.
func checkStoreCopy(path string) {
	why := staleStoreCopy(path)
	if why == "" {
		return
	}
	rebuilt := false
	err := lockStore(path, func() error {
		// Re-read the state under the lock: a peer toktop that rewrote the
		// store and its copy between the check above and this write has
		// already closed the gap, and saying so was not this run's finding.
		if staleStoreCopy(path) == "" {
			return nil
		}
		b, err := readBoundedStore(path)
		if err != nil {
			// A store that is not there has nothing to copy, and the one
			// case this step must not act on is a store beside its copy:
			// restoreStore reads the copy back in exactly that state, and
			// overwriting it with an empty store would leave a lost store
			// that reads as holding no pins, which is the silent re-TOFU
			// the copy exists to prevent. The operator's own copy of the
			// directory comes with the store inside it, but a store removed
			// on its own leaves the copy behind, and this is where that copy
			// is the only record of every pin on the host.
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		// A store that does not parse is readKnownHosts's error, and the
		// connect has already failed by the time this runs, so there is
		// nothing here to copy.
		if _, err := parseKnownHosts(path, b); err != nil {
			return nil
		}
		rebuilt = true
		return writeBackup(path, string(b))
	})
	if err != nil {
		audit().Warn("toktop: host key store backup not rewritten from the store",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
		return
	}
	if rebuilt {
		audit().Warn("toktop: host key store backup rewritten from the store",
			"path", logcfg.RedactedField(core.RedactHome(path), logcfg.FieldCap),
			"reason", why)
	}
}

// clearSupersededCopy removes a displaced copy whose replacement landed, which
// is the leftover replaceFile warned about when its removal failed.
//
// Left beside a store that is there, the copy is evidence of nothing: it holds
// the pins from before a write the store already carries, so it cannot recover
// a loss the store did not have. Left in place, though, its name keeps
// answering interruptedWrite, and a store the operator later deletes on purpose
// reads as a write that died rather than as the re-pin it is. That reads the
// copy back and hands over the key the deletion was meant to reject, and it
// does so for as long as the leftover survives: nothing else removes it, since
// the write that could not already happened.
//
// A copy beside a store that parses is superseded whatever it holds, so the
// check is the store parsing and not the copy being a leftover of a
// particular write. A displaced copy the store has caught up with is the same
// file with the same consequence; waiting for the store to be rewritten again
// to notice it leaves the re-pin gesture reading as a loss for as long as the
// copy sits there.
//
// So every connect tries again, once the store is known to parse. A store that
// is missing, or one that does not parse, keeps the copy: there it is the
// fallback readKnownHosts would recover the store from, and a copy nobody could
// delete is reported rather than retried in silence.
func clearSupersededCopy(path string) {
	// The unlink is a write to the store's directory, so it runs under the same
	// two locks every other mutator takes. Unlocked, it races a concurrent
	// writer's own displaced copy: replaceFile renames the store aside, leaves
	// the previous pins under the displaced name, and renames the replacement
	// in. A removal landing in that window deletes the rollback copy a failing
	// rename still needs, so the writer reports a loss it could have undone.
	// The check is repeated under each lock because each of them can find the
	// state changed on the way in.
	if !supersededCopyRemovable(path) {
		return
	}
	err := lockStore(path, func() error {
		if !supersededCopyRemovable(path) {
			return nil
		}
		release := acquireStoreMutex(path)
		defer release()
		if !supersededCopyRemovable(path) {
			return nil
		}
		// DiscardStaged folds the directory flush into the removal, so an
		// unflushed unlink that a crash resurrects is reported here rather
		// than read as cleared.
		return core.DiscardStaged(displacedPath(path), nil)
	})
	if err != nil {
		audit().Warn("toktop: superseded host key copy beside the store not removed",
			"path", logcfg.RedactedField(core.RedactHome(displacedPath(path)), logcfg.FieldCap),
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
	}
}

// supersededCopyRemovable reports whether a displaced copy beside the store is
// the leftover of a write that landed, and so carries nothing the store does
// not already hold.
func supersededCopyRemovable(path string) bool {
	b, err := readBoundedStore(path)
	if err != nil {
		return false
	}
	_, err = parseKnownHosts(path, b)
	return err == nil
}

// staleStoreCopy returns why the copy beside the store cannot recover it, and
// an empty string when it can: missing, unreadable, not parsing, or older
// than the store are all a store whose pins survive nothing.
//
// A store that is not there is not a stale copy: it is what restoreStore is
// for, and there is nothing to copy from until it has been put back. The
// backup copy is the one checked, since every write of the store refreshes it.
// The displaced copy is not: only a Windows write leaves one, it is a
// leftover of the replacement rather than a copy the store is written, and
// warning about an absent one would fire on every platform but that one.
func staleStoreCopy(path string) string {
	store, err := os.Stat(path)
	if err != nil {
		return ""
	}
	bak, err := os.Stat(backupPath(path))
	if err != nil {
		if os.IsNotExist(err) {
			return "the copy beside it is missing"
		}
		return "the copy beside it cannot be read"
	}
	if bak.ModTime().Before(store.ModTime()) {
		return "the copy beside it is older than the store"
	}
	b, err := readBoundedStore(backupPath(path))
	if err != nil {
		return "the copy beside it cannot be read"
	}
	copyPins, err := parseKnownHosts(backupPath(path), b)
	if err != nil {
		return "the copy beside it does not parse"
	}
	// Equal mtime is not currency. A write stamps store and copy in the
	// same tick on coarse filesystems, and a copy write that failed after
	// that tick leaves a .bak that parses, is not older, and lacks the
	// newest pin: a restore from it silently re-trusts that host. Only the
	// pins decide, so compare them; differing bytes with differing host
	// spelling or comments still hold the same pins and cost nothing.
	sb, err := readBoundedStore(path)
	if err != nil {
		return "the copy beside it cannot be read"
	}
	storePins, err := parseKnownHosts(path, sb)
	if err != nil {
		// The store itself is refused by readKnownHosts; copying a damaged
		// store over a parseable copy would destroy the recovery copy.
		return ""
	}
	if len(copyPins) != len(storePins) {
		return "the copy beside it is missing pins the store holds"
	}
	for host, line := range storePins {
		if pinKey(copyPins[host]) != pinKey(line) {
			return "the copy beside it is missing pins the store holds"
		}
	}
	return ""
}

// backupSuffix names the copy of the store kept beside it.
const backupSuffix = ".bak"

func backupPath(path string) string { return path + backupSuffix }

// writeBackup saves a copy of the store next to it, in the same atomic shape
// the store itself is written in, so the copy is never a half-written file
// either.
//
// It lands after the store, not before: a crash between the two leaves a
// store that is complete with a stale or absent copy, and readKnownHosts
// prefers the store, so nothing is lost. The other order would leave a copy
// newer than the store, and a later deletion of the store would hand back
// pins that were never actually enforced.
func writeBackup(path string, b string) error {
	// The copy names the same host keys, so it is as private as the store.
	return atomicWriteFile(backupPath(path), b)
}

// knownHostsTempPrefix names the staging file the store is written to before
// it is renamed into place.
const knownHostsTempPrefix = ".known_hosts-"

// displacedSuffix names the copy replaceFile moves the old store to before
// renaming the new one in. readKnownHosts reads it back when the store itself
// is gone, so a kill between the two renames costs nothing.
const displacedSuffix = ".displaced"

func displacedPath(path string) string { return path + displacedSuffix }

// replaceFile renames tmpName over path.
//
// Rename replaces the destination atomically and is tried first, on Windows
// as much as on Unix: os.Rename is MoveFileEx with MOVEFILE_REPLACE_EXISTING
// there. What it cannot do on Windows is replace a destination another
// process holds open, which an indexer or an antivirus scanner does to a
// config directory, so the store is renamed aside and put back when the
// replacement fails, rather than removed: a crash between the two renames
// then leaves the previous pins on disk under the displaced name instead of
// no store at all. Removing the destination outright would turn that window
// into a total loss of pins, which is a silent re-TOFU for every host the
// operator had ever connected to. readKnownHosts is what makes that leftover
// recoverable rather than merely present.
//
// Callers serialize writers (the store's mutex, taken inside lockStore).
func replaceFile(tmpName, path string) error {
	err := os.Rename(tmpName, path)
	if err == nil {
		return syncStoreDir(path)
	}
	displaced := displacedPath(path)
	// Flush a leftover clear before the move-aside below overwrites the name:
	// unflushed, a crash can resurrect the leftover over the displaced copy
	// the move-aside is about to create, leaving the previous pins under a
	// name that then holds the older leftover instead. DiscardStaged already
	// folds that failure onto the write, so a refusal here fails the write by
	// name rather than being reported and overwritten.
	if derr := core.DiscardStaged(displaced, nil); derr != nil {
		// Returning err here would blame the destination rename for a
		// leftover this cleanup could not delete, which is a different
		// problem with a different fix.
		return fmt.Errorf("cannot clear leftover %s: %w", core.RedactHome(displaced), derr)
	}
	if derr := os.Rename(path, displaced); derr != nil && !os.IsNotExist(derr) {
		return fmt.Errorf("cannot move %s aside: %w", core.RedactHome(path), derr)
	}
	// The move-aside is a rename in the same directory, so it gets the
	// flush the rename it precedes returns through: unflushed, a crash
	// here can lose it and leave the store missing with no displaced
	// copy — no interrupted-write mark, no copy to read back, and a
	// silent re-TOFU on the next connect. A flush that fails has not
	// taken the store anywhere, so the write has not started in earnest
	// and failing here is the honest answer.
	if serr := core.SyncDir(filepath.Dir(path)); serr != nil {
		return fmt.Errorf("moved %s aside, but the rename is not durable and a crash can lose the only copy: %w",
			core.RedactHome(path), serr)
	}
	if rerr := os.Rename(tmpName, path); rerr != nil {
		if berr := os.Rename(displaced, path); berr != nil {
			return fmt.Errorf("%w (could not restore the previous store: %w)", rerr, berr)
		}
		// The rollback rename is the one that puts the previous pins back,
		// so it gets the same flush the successful path returns through:
		// unflushed, a crash can lose it and leave the store missing with
		// the displaced copy beside it — recovered, but only because the
		// mark survived the same crash that took the rename.
		if serr := core.SyncDir(filepath.Dir(path)); serr != nil {
			return fmt.Errorf("%w (restored %s, but the rename is not durable and a crash can lose it: %w)",
				rerr, core.RedactHome(path), serr)
		}
		return rerr
	}
	// DiscardStaged, not a bare Remove: a removal the crash takes back leaves
	// the displaced copy beside a store that parses, answering
	// interruptedWrite on every later run and handing the rejected key back
	// on the next deliberate deletion. The flushed removal is the durable
	// half; a refusal is reported and left for clearSupersededCopy to retry,
	// because the new store is in place and the write must not be told it
	// failed.
	if rerr := core.DiscardStaged(displaced, nil); rerr != nil {
		audit().Warn("toktop: known_hosts backup left behind",
			"path", logcfg.RedactedField(core.RedactHome(displaced), logcfg.FieldCap),
			"error", logcfg.RedactedField(rerr.Error(), logcfg.FieldCap))
	}
	return syncStoreDir(path)
}

// syncStoreDir makes the rename that put the store at path durable, or reports
// that it is not.
//
// A store write that reported success while the flush failed promised pins a
// crash can take back, and the next connect re-TOFUs every host in it with no
// line saying the pins were never saved. The write is not undone here: the
// bytes are in place and every failure below it is reported. Returning the
// error is what tells the operator the difference.
func syncStoreDir(path string) error {
	if err := core.SyncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("wrote %s, but the rename is not durable and a crash can lose it: %w",
			core.RedactHome(path), err)
	}
	return nil
}

// short names a stored pin by key type and base64 blob, the shape the change
// warning prints.
func short(s string) string {
	fields := strings.Fields(s)
	if len(fields) > 2 {
		return fields[2]
	}
	if len(fields) > 1 {
		return fields[len(fields)-1]
	}
	return s
}

// fingerprintOf renders the stored key's SHA-256 fingerprint; unknown shapes
// degrade to a short hash of the raw text. The line is hostname plus an
// authorized-keys blob (any key type): parsing it as written is what
// ssh-keygen -lf would show, so a changed RSA or ECDSA key is comparable
// instead of a hash of the raw line.
func fingerprintOf(line string) string {
	_, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
	if ok {
		if k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(rest)); err == nil {
			return ssh.FingerprintSHA256(k)
		}
	}
	sum := sha256.Sum256([]byte(line))
	return base64.RawStdEncoding.EncodeToString(sum[:8])
}
