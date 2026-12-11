// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package lockfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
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
		// direction the release lock read always took.
		putBack(path, aside)
		return false, nil
	}
	putBack(path, aside)
	return false, nil
}

// claimAside renames path to a fresh private name beside it and returns
// that name. A path that vanished before the rename reports ("", nil).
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
	return aside, nil
}

// putBack links the claimed file back to path if the name is free, then
// drops the private name. Either way the claimed inode survives under
// exactly one name: path when free, the private name is removed after a
// successful link, or — when path was taken meanwhile — the claimed file
// is unlinked under its private name, having already lost the name to a
// peer's lock.
func putBack(path, aside string) {
	if err := os.Link(aside, path); err == nil {
		_ = os.Remove(aside)
		return
	}
	// Link fails on a directory (and when the name was taken meanwhile).
	// A directory claimed aside is put back by renaming it back only
	// while the name is still free: renaming onto a peer's fresh lock
	// would replace it, so the rename rides the same free-name check —
	// a name that exists now is left alone and the claimed directory is
	// renamed back only on ErrNotExist from the stat. A regular file
	// whose name was taken is superseded debris and is dropped here.
	if info, serr := os.Stat(aside); serr == nil && info.IsDir() {
		if _, serr := os.Stat(path); errors.Is(serr, fs.ErrNotExist) {
			_ = os.Rename(aside, path)
		}
		return
	}
	_ = os.Remove(aside)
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
		putBack(path, aside)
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
	putBack(path, aside)
	return false, nil
}
