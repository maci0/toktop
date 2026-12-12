// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package lockfile

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// FuzzLockTokenRead drives the two readers of the lock file's contents over
// arbitrary file bytes: removeIfStillLockedTo, which decides whether a
// releasing holder still owns the lock it took, and holderAlive, which decides whether a
// stale lock naming a live holder must be left alone. The bytes are whatever
// any process with write access to the lock's directory left there -- a peer
// toktop, a killed predecessor, a hand-edited file, a token from another
// machine carried in with a config directory -- so the answers must fail
// safe in both directions: a lock this process cannot recognize as its own is
// never removed on release, and a lock naming a live holder is never broken
// as stale. A token misread either way costs the exclusion the lock exists
// to provide (two holders in the read-modify-write at once, a dropped host-key
// pin, an install replaced mid-replace), so the harness asserts the safe
// direction directly, against the bytes and the token written, rather than
// only that the call returns.
func FuzzLockTokenRead(f *testing.F) {
	self := os.Getpid()
	// A process every host runs: init on POSIX. windows has no pid 1 (pids
	// are multiples of 4), and 4 is System.
	alwaysRunningPID := 1
	if runtime.GOOS == "windows" {
		alwaysRunningPID = 4
	}
	for _, seed := range []string{
		newToken(),
		fmt.Sprintf("toktop-lock %d 1\n", self),
		fmt.Sprintf("toktop-lock %d 2\n", self+1),
		"toktop-lock 1 1\n",
		"toktop-lock 4 1\n",
		"toktop-lock 2147483647 1\n",
		"toktop-lock 9999999999999999999999 1\n",
		"toktop-lock -1 1\n",
		"toktop-lock 0 1\n",
		"toktop-lock +1 1\n",
		"toktop-lock 01 1\n",
		"toktop-lock 1.5 1\n",
		"toktop-lock 1x 1\n",
		"toktop-lock 1\n",
		"toktop-lock\n",
		"toktop-lock ",
		"toktop-lock  1 1\n",
		"toktop-lock\t1\t1\n",
		" toktop-lock 1 1\n",
		"toktop-lock 1 1\ngarbage",
		"TOKTOP-LOCK 1 1\n",
		"toktop-lock \xff 1\n",
		"",
		"\x00\x01\x02",
		"toktop-lock 18446744073709551615 1\n",
		strings.Repeat("toktop-lock 1 ", 100) + "\n",
		strings.Repeat(" ", 4096),
	} {
		f.Add([]byte(seed), seed)
	}
	// The releasing holder's own token, fuzzed apart from the file bytes so
	// the comparison is exercised against tokens no writer in this process
	// minted: a truncated, padded or re-spelled token must not compare equal
	// to bytes that merely contain it.
	for _, tok := range []string{"", "toktop-lock 1 1\n", "toktop-lock 1 1", "toktop-lock 1 1\n\n"} {
		f.Add([]byte("toktop-lock 1 1\n"), tok)
		f.Add([]byte(tok), "toktop-lock 1 1\n")
	}

	write := func(t *testing.T, dir string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, "store.lock")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatalf("seed lock file: %v", err)
		}
		return path
	}
	// An independent reading of the pid a token names, spelled out here so
	// the expectation does not come from the Sscanf under test: the leading
	// "toktop-lock" word, blanks, then decimal digits with an optional sign,
	// and nothing else decides. A spelling the two readers disagree on is a
	// holder the stale break and the release judge differently.
	readHolderPID := func(data []byte) (int, bool) {
		s := strings.TrimPrefix(string(data), "toktop-lock")
		if s == string(data) || s == "" || !strings.ContainsRune(" \t\v\f\r", rune(s[0])) {
			return 0, false
		}
		// The format's one blank is not optional ("toktop-lock1" names
		// nobody), but a blank in fmt's scanning skips space, tab, vertical
		// tab, form feed and carriage return -- and stops at a newline,
		// which the format has no place for and which ends the scan. The
		// separator run is read the same way here, so a token the scan
		// refuses names nobody in either reading.
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[:idx]
		}
		s = strings.TrimLeft(s, " \t\v\f\r")
		if s == "" {
			return 0, false
		}
		digits := s
		if digits[0] == '-' || digits[0] == '+' {
			digits = digits[1:]
		}
		end := 0
		for end < len(digits) && digits[end] >= '0' && digits[end] <= '9' {
			end++
		}
		if end == 0 {
			return 0, false
		}
		pid, err := strconv.Atoi(s[:len(s)-len(digits)+end])
		if err != nil {
			return 0, false
		}
		return pid, true
	}

	f.Fuzz(func(t *testing.T, data []byte, token string) {
		dir := t.TempDir()
		path := write(t, dir, data)

		// A lock this process took itself is the age rule's business, never
		// the alive check's: a self-named pid answers not-alive whatever the
		// counter says, so the stale break's fallback stays age alone.
		alive := holderAlive(path)
		if pid, named := readHolderPID(data); !named || pid <= 0 || pid == self {
			if alive {
				t.Fatalf("holderAlive(%q) = true, but the bytes name no other live holder (pid=%d named=%v)", data, pid, named)
			}
		} else if pid == alwaysRunningPID {
			// A token naming a process every host runs names a running
			// holder: the break must be forgone. (Where pidAlive can be
			// denied the answer is still true -- that is its safe direction.)
			if !alive {
				t.Fatalf("holderAlive(%q) = false, but it names pid %d, which is always running", data, pid)
			}
		}
		// The same bytes read the same way twice: a reader carrying state
		// between calls would show up here as a verdict changing without
		// the file changing.
		if again := holderAlive(path); again != alive {
			t.Fatalf("holderAlive(%q) is not deterministic: %v then %v", data, alive, again)
		}
		// removeIfStillLockedTo removes only for the exact bytes the holder
		// wrote: the token is compared whole against the claimed file, so a
		// file carrying this token among other bytes, or a token this
		// acquisition never wrote, must not read as owned. The claim is
		// destructive on a match (that is the release), so each verdict is
		// taken on a fresh copy: a match leaves no file, a mismatch leaves
		// the bytes untouched, and the same bytes read the same way twice.
		for attempt := range 2 {
			fresh := write(t, dir, data)
			removed, rerr := removeIfStillLockedTo(fresh, token)
			if removed != (string(data) == token) {
				t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) attempt %d = %v, want exact-byte equality", data, token, attempt, removed)
			}
			if rerr != nil {
				t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) attempt %d error: %v", data, token, attempt, rerr)
			}
			after, ferr := os.ReadFile(fresh)
			if removed {
				if ferr == nil {
					t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) removed=true but file still reads %q", data, token, after)
				}
			} else if ferr != nil || string(after) != string(data) {
				t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) removed=false but file changed: %q err=%v", data, token, after, ferr)
			}
			if _, serr := os.Stat(fresh); removed && serr == nil {
				t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) reported removed but the lock stands", data, token)
			} else if !removed && serr != nil && !os.IsNotExist(ferr) {
				t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) put no file back on mismatch: %v", data, token, serr)
			}
		}
		// The same bytes read the same way twice: a reader carrying state
		// between calls would show up here as a verdict changing without
		// the file changing. (The loop above already reads each verdict
		// twice; this states the determinism claim on its own.)
		{
			first := func() bool {
				removed, rerr := removeIfStillLockedTo(write(t, dir, data), token)
				if rerr != nil {
					t.Fatalf("removeIfStillLockedTo(%q bytes, token %q): %v", data, token, rerr)
				}
				return removed
			}
			if a, b := first(), first(); a != b {
				t.Fatalf("removeIfStillLockedTo(%q bytes, token %q) changed between calls: %v then %v", data, token, a, b)
			}
		}
		_ = write(t, dir, data)
		// A path that does not exist names nobody and is owned by nobody:
		// the release leaves it alone and the stale break falls back to age.
		missing := filepath.Join(dir, "gone.lock")
		if removed, rerr := removeIfStillLockedTo(missing, token); removed || rerr != nil {
			t.Fatalf("removeIfStillLockedTo on a missing file with token %q = %v, %v, want false, nil", token, removed, rerr)
		}
		if holderAlive(missing) {
			t.Fatalf("holderAlive on a missing file answered true for bytes %q", data)
		}
	})
}
