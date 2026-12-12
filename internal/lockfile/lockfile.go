// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

// Package lockfile takes the cross-process lock toktop holds before it
// rewrites a file another process may be reading: the known-host pin store
// and the installed binary. The lock is a file created exclusively and
// removed on release, because creation is atomic on every filesystem toktop
// runs on, which a lock over the target file itself is not on Windows.
package lockfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// inProcessLocks serializes With callers inside this process, per lock path.
// The file lock alone cannot exclude same-process goroutines once the stale
// break is in play: holderAlive reads a lock naming this pid as its own and
// answers false (see holderAlive), so a waiter judging a live peer
// goroutine's lock past Stale would break it and enter beside the holder.
// The per-path mutex is taken for the acquisition loop plus fn and released
// after, so within a process With never overlaps itself on a path; across
// processes the file still does the excluding, and a peer process's holder
// names a foreign pid, which holderAlive leaves to the age rule for a full
// Stale window. Keyed by path so unrelated locks do not block each other.
// Note the ordering: this mutex is never held while acquiring another
// inProcessLocks entry, and it is released before any other lock a caller
// takes inside fn can deadlock — fn runs while it is held, so nested
// same-path With calls from one goroutine would self-deadlock; no caller
// nests (lockInstall and lockStore each wrap distinct paths, and their
// sections never call With on the same path).
//
// Entries are reference-counted and deleted when the last user lets go, so
// the table holds a path only while a With on it is running or queued. The
// previous never-deleted map kept one mutex per path the process ever saw
// for its whole life: production names two fixed paths, but any caller
// minting a fresh path per operation (and every test tempdir) grew it
// without bound.
type inProcessEntry struct {
	mu   sync.Mutex
	refs int // guarded by inProcessLocksMu
}

var (
	inProcessLocksMu sync.Mutex
	inProcessLocks   = map[string]*inProcessEntry{} // path -> entry
)

// acquireInProcess takes the per-path mutex for lock and returns the release
// that hands the reference back. The entry is removed from the table when its
// last reference goes, and a later acquire for the same path mints a fresh
// entry: that is safe because removal happens only with no holder and no
// waiter left to exclude.
func acquireInProcess(lock string) (release func()) {
	inProcessLocksMu.Lock()
	e, ok := inProcessLocks[lock]
	if !ok {
		e = &inProcessEntry{}
		inProcessLocks[lock] = e
	}
	e.refs++
	inProcessLocksMu.Unlock()
	e.mu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Unlock()
			inProcessLocksMu.Lock()
			e.refs--
			if e.refs == 0 {
				delete(inProcessLocks, lock)
			}
			inProcessLocksMu.Unlock()
		})
	}
}

// Policy is the timing one caller takes its lock under. The constants differ
// per lock, not the rule, which is what With implements.
type Policy struct {
	// Wait bounds how long a caller waits for a peer to finish.
	Wait time.Duration
	// Poll is how often a waiting caller looks for the lock again.
	Poll time.Duration
	// Stale is how old a lock has to be before its holder is assumed to have
	// died holding it and the lock is broken.
	Stale time.Duration
	// Now reads the clock the deadline and the stale age are measured on, and
	// Sleep is the wait between polls. A nil half is wall-clock time, which is
	// production. A driver supplies a virtual pair, so the polls, the instant
	// the deadline is reached and the instant a lock ages past Stale are steps
	// it took rather than how long the process happened to block: the same
	// contention then breaks and gives up at the same steps on every run,
	// which is the only way the give-up and the break can be replayed.
	Now   func() time.Time
	Sleep func(time.Duration)
}

// clock returns the timing the policy runs on, substituting wall-clock time for
// either half a caller left nil.
func (p Policy) clock() (func() time.Time, func(time.Duration)) {
	now, sleep := p.Now, p.Sleep
	if now == nil {
		now = time.Now
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	return now, sleep
}

// Raw prints a path as it is. A caller whose messages hide the home
// directory passes core.RedactHome in its place.
func Raw(s string) string { return s }

// redactPathErr returns err with the path it names printed through redact.
//
// The os calls below fail with a *fs.PathError, or an *os.LinkError for the
// rename that claims a stale lock, and either message spells its paths out
// in full. Wrapping one with %w next to a redacted path
// therefore prints the redacted path and then the same path unredacted one
// clause later, and the account name the redaction exists to remove is in the
// message either way. The operation and the cause are carried over intact, so
// errors.Is and errors.As still reach the reason the call failed.
func redactPathErr(redact func(string) string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return &fs.PathError{Op: pe.Op, Path: redact(pe.Path), Err: pe.Err}
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return &os.LinkError{Op: le.Op, Old: redact(le.Old), New: redact(le.New), Err: le.Err}
	}
	return err
}

// With runs fn while holding the lock file at lock and releases it on the way
// out. owner names what the lock protects, and redact maps a path to the form
// the failure messages print.
//
// A lock that cannot be released is reported rather than dropped: the next
// caller spends p.Wait on it before breaking it as stale, and an operator who
// never learns why has no way to act. The result is named so the deferred
// release can fold its own failure into whatever fn returned.
//
// The waiting is paced on p.Now and p.Sleep, so a driver supplies a virtual
// pair and the wait, the stale break and the give-up land on the steps it took
// rather than on real time.
func With(lock, owner string, p Policy, redact func(string) string, fn func() error) (err error) {
	// Serialize same-process callers on this path first (see inProcessLocks):
	// the file lock's stale break cannot tell a live peer goroutine from
	// debris, because both name this pid.
	release := acquireInProcess(lock)
	defer release()
	now, sleep := p.clock()
	deadline := now().Add(p.Wait)
	// A claimAside crash leaves its private staging file beside the lock.
	// This sweep runs under the lock this call has yet to take only in the
	// sense that the acquisition loop below has not started; it therefore
	// runs here, before the loop, aged against the wall clock rather than
	// the policy clock: a virtual clock's origin need not share a timeline
	// with the mtimes on disk, and sweeping against it could read a live
	// peer's fresh staging file as aged (or spare a dead run's forever).
	// The age gate is what keeps it from deleting a peer's in-flight
	// claim, whose file is seconds old at most.
	if serr := core.SweepStaleTemps(filepath.Dir(lock), ClaimPrefix, time.Now()); serr != nil {
		err = errors.Join(err, fmt.Errorf("sweeping staging files beside %s: %w", redact(lock), serr))
	}
	for {
		// The token names this acquisition, and the release below removes the
		// lock only while the file still carries it.
		token := newToken()
		f, cerr := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if cerr == nil {
			_, werr := f.WriteString(token)
			if werr == nil {
				// The token is what a peer breaking this lock stale
				// reads to tell a live holder from debris, and what
				// the release compares against its own acquisition.
				// An unflushed token can vanish in a crash that keeps
				// the directory entry, leaving a lock no holder can
				// identify; flush it like every other staged write.
				werr = f.Sync()
			}
			if closeErr := f.Close(); werr == nil {
				werr = closeErr
			}
			if werr != nil {
				// A lock file that survives the failed write makes every
				// later caller report a lock held by no process, so the
				// failure to clear it rides along with the failure that
				// left it there.
				lerr := fmt.Errorf("cannot write the lock %s: %w", redact(lock), redactPathErr(redact, werr))
				if rerr := os.Remove(lock); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
					lerr = errors.Join(lerr,
						fmt.Errorf("left a lock file at %s that must be deleted: %w", redact(lock), redactPathErr(redact, rerr)))
				}
				return lerr
			}
			// The create is a change to the directory like the rename
			// core.SyncDir exists to flush: unflushed, a crash can lose
			// the entry and admit a second holder into the section
			// this lock serializes while the first still runs.
			if serr := core.SyncDir(filepath.Dir(lock)); serr != nil {
				lerr := fmt.Errorf("took the lock at %s, but its creation is not durable and a crash can admit a second holder: %w",
					redact(lock), redactPathErr(redact, serr))
				if rerr := os.Remove(lock); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
					lerr = errors.Join(lerr,
						fmt.Errorf("left a lock file at %s that must be deleted: %w", redact(lock), redactPathErr(redact, rerr)))
				}
				return lerr
			}
			defer func() {
				// Only while the file is still this acquisition's. The break
				// below hands the lock to a peer that is inside its own
				// critical section by then, and an unconditional remove here
				// deleted that peer's lock instead: the process that broke
				// the stale lock was still running, so two holders were in
				// the section at once and the third caller to arrive walked
				// straight in beside both. That is the read-modify-write race
				// the lock exists to close, and the host-key store and the
				// install are both read-modify-writes. A lock whose token has
				// moved on belongs to someone else and is left alone; the
				// peer breaks it on its own stale policy.
				//
				// The token check and the removal are one rename-claim
				// (removeIfStillLockedTo), not a read followed by a remove:
				// a break landing between a token read and its os.Remove
				// handed the name to a peer whose fresh lock the remove then
				// deleted — the same two-holders outcome through the release
				// path, in the window the token check was meant to close.
				removed, rerr := removeIfStillLockedTo(lock, token)
				if rerr != nil {
					err = errors.Join(err, fmt.Errorf("cannot release the lock at %s: %w",
						redact(lock), redactPathErr(redact, rerr)))
				} else if removed {
					// Flushing the unlink keeps a crash from resurrecting
					// this lock beside a store whose write already landed:
					// the resurrected file is then a stale lock the next
					// caller waits out and breaks, holding the section it
					// was meant to serialize. core.SyncDir reports nil on
					// Windows, where the journal makes the unlink durable.
					if serr := core.SyncDir(filepath.Dir(lock)); serr != nil {
						err = errors.Join(err, fmt.Errorf("released the lock at %s, but the removal is not durable and a crash can bring it back: %w",
							redact(lock), redactPathErr(redact, serr)))
					}
				}
			}()
			return fn()
		}
		if !os.IsExist(cerr) {
			// The directory is unwritable, or the filesystem has no
			// exclusive create. Running fn unlocked silently drops the
			// exclusion this lock exists to provide: two processes then
			// interleave a read-modify-write and the loser resurrects its
			// snapshot over the winner's (a host-key pin dropped, an
			// install replaced mid-replace). Fail the work instead, with
			// the create error folded in so the operator sees the cause.
			return fmt.Errorf("cannot take the lock at %s for %s: %w",
				redact(lock), redact(owner), redactPathErr(redact, cerr))
		}
		// A stale lock is only retried once the break actually took. A lock
		// that cannot be unlinked (a read-only config dir, a peer recreating
		// it between the Stat and the Remove) would otherwise keep the stale
		// arm true and spin here with no sleep and no deadline check. The
		// reason the break failed is carried to the give-up message: without
		// it an unremovable lock is reported as one another toktop holds,
		// which is not true and leaves the operator with nothing to act on.
		var breakErr error
		// core.Age, not time.Since: the mtime carries no monotonic reading,
		// so this ages a wall clock, and a backward step (an NTP correction, a
		// resumed laptop) makes the age negative. A negative age is not
		// "older than the stale age", so the lock from a killed toktop is
		// never broken and the give-up below names a peer that is not
		// running. A forward step does the opposite: it makes a lock written
		// seconds ago look older than Stale at once, and breaking it puts two
		// holders in the section together, so a token naming a process that
		// is still running is never broken on age alone. The pid is this
		// host's own spelling of the holder: a lock carried in from another
		// machine names a pid that means nothing here, and holderAlive
		// answers false for it, which leaves the age rule in charge exactly
		// as it was.
		if info, serr := os.Stat(lock); serr == nil && !info.ModTime().After(now()) && core.Age(now(), info.ModTime()) > p.Stale && !holderAlive(lock) {
			// The break removes the file that was judged stale, claimed by
			// the same rename-aside as the release: an unconditional
			// os.Remove here deleted a peer's fresh lock when the holder's
			// own release (or another breaker's) landed between the stat
			// above and the remove, putting this caller in the section
			// beside the peer that had just taken it. Identity is the
			// judged file itself: the claim renames whichever inode the
			// name points at now and removes it only while its mtime is
			// still the stale one read above — a rebound name carries a
			// fresh mtime and the claimed file is put back.
			removed, rerr := removeIfStale(lock, info.ModTime())
			if rerr != nil {
				breakErr = rerr
			} else if removed {
				breakErr = nil
				// An unflushed break resurrects beside the acquisition
				// that replaced it, so two holders stand at once: flush
				// the unlink beside this lock before taking it again.
				breakErr = core.SyncDir(filepath.Dir(lock))
				if breakErr == nil {
					continue
				}
			}
		}
		// Sub, not After: the readings carry a monotonic clock, and After
		// compares wall readings only, so a forward NTP step expires the
		// wait at once and a backward step holds it for the size of the
		// step. Sub of two monotonic-carrying readings is the elapsed
		// time between them; on a virtual clock neither side carries one,
		// and the difference is the timeline step the driver took.
		if now().Sub(deadline) > 0 {
			if breakErr != nil {
				return fmt.Errorf("%s is locked by another toktop; the stale lock at %s could not be removed: %w",
					redact(owner), redact(lock), redactPathErr(redact, breakErr))
			}
			return fmt.Errorf("%s is locked by another toktop; giving up after %s", redact(owner), p.Wait)
		}
		sleep(p.Poll)
	}
}

// newToken names one acquisition of the lock. The process id says which
// process holds it, and the counter says which of its acquisitions, so a
// process that takes the lock twice in a row never writes the same token
// twice: a holder comparing its own token against the file cannot mistake a
// re-acquisition for the one it is releasing.
//
// The value is diagnostic. Nothing parses it, and a lock whose file cannot be
// read is treated as held by someone else rather than as free, so a token
// nobody wrote costs a wait and a stale break, not a lost lock.
func newToken() string {
	return fmt.Sprintf("toktop-lock %d %d\n", os.Getpid(), nextToken.Add(1))
}

// nextToken numbers the acquisitions within one process, so two With calls
// from the same process carry different tokens.
var nextToken atomic.Uint64

// holderAlive reports whether the lock at path names a holder that is still
// running on this host. The token's pid is the only name the file carries;
// anything this process cannot read as another process's pid — no token, a
// token of an older build, this process's own pid (a lock this process took
// itself is the age rule's business, as it always was) — answers false, and
// the stale break falls back to age alone.
func holderAlive(lock string) bool {
	b, err := os.ReadFile(lock)
	if err != nil {
		return false
	}
	var pid int
	if _, serr := fmt.Sscanf(string(b), "toktop-lock %d", &pid); serr != nil || pid <= 0 || pid == os.Getpid() {
		return false
	}
	return pidAlive(pid)
}
