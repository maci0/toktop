// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package lockfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// ClaimPrefix names the private staging files claimAside renames a claimed
// lock to. A crash between the claim and the put-back leaves one behind.
// Only the lock path itself is ever read as a lock, so the leftover can
// never pose as a live holder; it is unverified content beside the store
// or the binary all the same, and the next acquisition sweeps it once it
// has aged out, like every other staging file beside a protected file.
const ClaimPrefix = ".toktop-lock-claim-"

// removeIfStillLockedTo unlinks path only if the file it names still
// carries expect, reporting whether it removed that file.
//
// A read-then-remove pair is not that check: between the token read and
// os.Remove(path) a peer can break the lock stale and recreate it, and the
// remove then deletes the peer's lock — the exclusion the lock exists to
// provide is gone and a third caller walks in beside the breaker. The
// rename aside is the atomic half: renaming path to a private name takes
// whichever inode the name points at in one directory operation, so the
// file claimed here is the file read below, and a peer recreating path
// afterwards creates a different file the remove never names. On a
// mismatch the claimed file is linked back to path only if the name is
// still free (Link fails rather than replaces), so putting it back can
// never clobber a peer's fresh lock; if the name was taken meanwhile the
// claimed file is dropped under its private name — it was already
// superseded, which is why the names differed.
func removeIfStillLockedTo(path, expect string) (bool, error) {
	aside, err := claimAside(path)
	if err != nil || aside == "" {
		return false, err
	}
	b, rerr := os.ReadFile(aside)
	if rerr == nil && string(b) == expect {
		if uerr := os.Remove(aside); uerr != nil && !errors.Is(uerr, fs.ErrNotExist) {
			return true, uerr
		}
		return true, nil
	}
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		// Unreadable claimed file: put it back rather than drop a lock
		// whose owner could not be identified — that is the read-error
		// direction the release lock read always took. A put-back that
		// itself fails is joined onto the read error rather than dropped:
		// the lock then stands only under its private name, and the caller
		// reporting "not removed" with no cause would leave the next
		// caller to wait out a lock no reader can see.
		if perr := putBack(path, aside); perr != nil {
			return false, errors.Join(rerr, perr)
		}
		return false, nil
	}
	if perr := putBack(path, aside); perr != nil {
		return false, perr
	}
	return false, nil
}

// claimAside renames path to a fresh private name beside it and returns
// that name. A path that vanished before the rename reports ("", nil).
//
// The rename is flushed through core.SyncDir before the claim is acted
// on: unflushed, a crash can resurrect path beside the claim name (the
// lock back in place and its only other name gone), so the unlink the
// caller then performs on the claim name reads as a release that never
// happened and the next caller waits out a lock no holder owns. The
// flush makes the claim the durable state a crash can leave, which is
// the state the put-back and the sweep already describe.
func claimAside(path string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ClaimPrefix+"*")
	if err != nil {
		return "", err
	}
	aside := f.Name()
	_ = f.Close()
	if err := os.Remove(aside); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := os.Rename(path, aside); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if serr := core.SyncDir(filepath.Dir(path)); serr != nil {
		return "", fmt.Errorf("claimed %s aside as %s, but the rename is not durable and a crash can resurrect the lock beside its claim: %w", path, aside, serr)
	}
	return aside, nil
}

// putBack links the claimed file back to path if the name is free, then
// drops the private name. Either way the claimed inode survives under
// exactly one name: path when free, the private name is removed after a
// successful link, or — when path was taken meanwhile — the claimed file
// is unlinked under its private name, having already lost the name to a
// peer's lock.
//
// The ordinary outcomes report nil: a link that fails because the name
// was taken (ErrExist) means the claimed file was superseded, and
// dropping its private name below is the intended end, not a loss. Any
// other link failure, and a failure to drop the private name after a
// successful link, is returned: the claimed inode then survives under
// the private name alone, invisible to every reader of path, and a
// caller told only "not removed" would wait out a lock that is not
// there. Dir cases: a directory put back by rename whose name is taken
// is left under its private name deliberately (renaming onto a peer's
// fresh lock would replace it) and reports nil, as before; a rename
// that fails while the name is free is returned.
//
// A put-back that lands is flushed the way the claim was: unflushed, a
// crash can take back the name this function just restored while keeping
// the private-name removal, so the lock stands only under a name no
// reader looks at -- a live holder reads as debris a peer may break, and
// the section this lock serializes admits its next caller beside it.
func putBack(path, aside string) error {
	// The claim's type decides the branch, read first: os.Link on a
	// directory fails EPERM/EISDIR with platform-varying errnos, and
	// guessing them would misroute a regular claim that failed for a
	// real reason. A claim gone already is the peer-cleaned case, nil.
	info, serr := os.Stat(aside)
	if serr != nil {
		return nil // claimed file already gone; nothing to put back
	}
	if info.IsDir() {
		// Directory claim: put it back by renaming it back only while
		// the name is still free — renaming onto a peer's fresh lock
		// would replace it, so the rename rides the same free-name
		// check, and a taken name leaves the directory under its
		// private name deliberately, as before.
		if _, serr := os.Stat(path); errors.Is(serr, fs.ErrNotExist) {
			if rerr := os.Rename(aside, path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
				return fmt.Errorf("could not put back the lock directory at %s (claimed aside as %s): %w", path, aside, rerr)
			} else if rerr == nil {
				if serr := core.SyncDir(filepath.Dir(path)); serr != nil {
					return fmt.Errorf("put back the lock directory at %s, but the rename is not durable and a crash can lose it: %w", path, serr)
				}
			}
		}
		return nil
	}
	err := os.Link(aside, path)
	if err == nil {
		if rerr := os.Remove(aside); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return fmt.Errorf("put back the lock at %s, but its private name %s could not be removed: %w", path, aside, rerr)
		}
		// The link and the private-name removal are two directory entries
		// for one inode: flush before reporting the lock standing at path,
		// or a crash can keep only the removal and the lock vanishes from
		// the name every reader checks while its holder still runs.
		if serr := core.SyncDir(filepath.Dir(path)); serr != nil {
			return fmt.Errorf("put back the lock at %s, but the entries are not durable and a crash can lose it: %w", path, serr)
		}
		return nil
	} else if errors.Is(err, fs.ErrExist) {
		// Superseded: the name was taken meanwhile and the claimed file
		// is debris under its private name, dropped here.
		if rerr := os.Remove(aside); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return fmt.Errorf("could not drop the claimed lock name %s after supersede at %s: %w", aside, path, rerr)
		}
		return nil
	}
	// Any other Link failure (EACCES, cross-device, ...) leaves the
	// inode under the private name only — invisible to every reader of
	// path. Report it rather than dropping the claim silently.
	return fmt.Errorf("could not put back the lock at %s (claimed aside as %s): %w", path, aside, err)
}

// removeIfStale unlinks path only if the file it names still carries the
// mtime judged stale, reporting whether it removed that file. It is the
// stale break's half of the rename-claim: the judged identity is the
// mtime (a debris lock may carry no token at all), so a name rebound to a
// fresh lock between the judge's stat and this claim carries a new mtime
// and the claimed file is put back, leaving the new holder's lock standing.
func removeIfStale(path string, staleMod time.Time) (bool, error) {
	aside, err := claimAside(path)
	if err != nil || aside == "" {
		return false, err
	}
	info, serr := os.Stat(aside)
	if serr == nil && !info.Mode().IsRegular() {
		// A directory (or other non-file) at the lock path is not a lock
		// this breaker can take: renaming it aside must not move it, so
		// put it back and report the remove that cannot take it — the
		// give-up names an unremovable lock, not a live holder. The
		// remove is attempted on the aside name so the error is the
		// unlink failure itself ("directory not empty" on a stubbed
		// lock dir), carried to the give-up message.
		rerr := os.Remove(aside)
		// The remove above is the error the give-up names; a put-back
		// that fails on top of it is joined, not dropped, for the same
		// reason as in removeIfStillLockedTo.
		if perr := putBack(path, aside); perr != nil {
			rerr = errors.Join(rerr, perr)
		}
		if rerr != nil {
			var pe *os.PathError
			if errors.As(rerr, &pe) {
				rerr = &os.PathError{Op: pe.Op, Path: path, Err: pe.Err}
			}
			return false, rerr
		}
		return false, nil
	}
	if serr == nil && info.ModTime().Equal(staleMod) {
		if uerr := os.Remove(aside); uerr != nil && !errors.Is(uerr, fs.ErrNotExist) {
			return true, uerr
		}
		return true, nil
	}
	if perr := putBack(path, aside); perr != nil {
		return false, perr
	}
	return false, nil
}
