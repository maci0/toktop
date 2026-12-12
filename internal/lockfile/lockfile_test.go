// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package lockfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// A caller that is inside its critical section when its lock is broken as
// stale must not remove the lock the breaker took. An unconditional release
// deleted the breaker's file on the way out, and the caller after that
// acquired a third lock and ran its read-modify-write beside both: the
// exclusion the lock exists to provide was gone, and the two callers it guards
// (the ssh host-key pin store and the self-update install) both lose a pin
// when two of them interleave.
func TestStaleBrokenHolderLeavesTheBreakersLockAlone(t *testing.T) {
	// Same-process callers are now serialized by the per-path in-process
	// mutex before the file is ever touched (see inProcessLocks), so the
	// holder/breaker overlap this test staged through With itself can no
	// longer be staged that way. The property it pins — a displaced
	// holder's release must not delete the breaker's lock, admitting a
	// third caller beside the breaker — is now exercised at the rename
	// claim primitives the release and the break share (unlink.go):
	// removeIfStillLockedTo with the displaced holder's token must refuse
	// to claim a file carrying the breaker's token, and
	// removeIfStillLockedTo with the breaker's own token then claims it.
	dir := t.TempDir()
	lock := filepath.Join(dir, "store.lock")
	holderToken := "4242:1\n"
	breakerToken := "4242:2\n"
	writeTok := func(tok string) {
		t.Helper()
		if err := os.WriteFile(lock, []byte(tok), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The breaker has displaced the holder and installed its own token;
	// the displaced holder's conditional release now runs.
	writeTok(breakerToken)
	if removed, err := removeIfStillLockedTo(lock, holderToken); err != nil || removed {
		t.Fatalf("removeIfStillLockedTo(holder) = %v, %v; want false, nil (must leave the breaker's lock alone)", removed, err)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("the breaker's lock was removed by the displaced holder: %v", err)
	}
	// A third caller is kept out while the breaker's file stands: the
	// claim with any other token refuses, exactly as the file lock's
	// give-up would wait on it.
	if removed, err := removeIfStillLockedTo(lock, "4242:3\n"); err != nil || removed {
		t.Fatalf("removeIfStillLockedTo(third) = %v, %v; want false, nil", removed, err)
	}
	// The breaker's own release claims it.
	if removed, err := removeIfStillLockedTo(lock, breakerToken); err != nil || !removed {
		t.Fatalf("removeIfStillLockedTo(breaker) = %v, %v; want true, nil", removed, err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("the lock outlived the breaker's release: %v", err)
	}
	// And the displaced holder's release against an absent lock is a
	// no-op, not an error that would mask the breaker's state.
	if removed, err := removeIfStillLockedTo(lock, holderToken); err != nil || removed {
		t.Fatalf("removeIfStillLockedTo(holder, absent) = %v, %v; want false, nil", removed, err)
	}
}

// The ordinary path still works: the lock is gone once the holder returns, and
// a lock written with a token is one the next caller can take.
func TestLockIsReleasedWhenNothingBrokeIt(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	policy := Policy{Wait: time.Second, Poll: 5 * time.Millisecond, Stale: time.Minute}
	if err := With(lock, "store", policy, Raw, func() error { return nil }); err != nil {
		t.Fatalf("first With: %v", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("lock still present after release: %v", err)
	}
	if err := With(lock, "store", policy, Raw, func() error { return nil }); err != nil {
		t.Fatalf("second With: %v", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Fatalf("lock still present after the second release: %v", err)
	}
}

// Two acquisitions in one process carry different tokens, so a holder
// releasing its own lock cannot be confused by a re-acquisition of the same
// path.
func TestEachAcquisitionCarriesItsOwnToken(t *testing.T) {
	first, second := newToken(), newToken()
	if first == second {
		t.Fatal("two acquisitions of one process produced the same token")
	}
}

// testPolicy keeps the give-up arms short enough for a unit test and long
// enough that a scheduling hiccup does not read as a broken lock.
func testPolicy() Policy {
	return Policy{Wait: 200 * time.Millisecond, Poll: time.Millisecond, Stale: time.Minute}
}

// virtualOrigin is where the simulated timelines below start. A fixed instant
// rather than time.Now: the lock mtimes a test ages are set against it, so the
// stale break is decided on the same timeline every run rather than on how far
// the run happened to take.
var virtualOrigin = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

// virtualClock is the timeline a simulated contention runs on. Sleep advances
// it instead of blocking, so a wait costs no wall time and the number of polls
// is a function of the policy alone: the same contention replays the same
// number of times on every run, which is the whole point of the seam.
type virtualClock struct {
	mu     sync.Mutex
	at     time.Time
	slept  []time.Duration
	origin time.Time
}

func newVirtualClock() *virtualClock {
	return &virtualClock{at: virtualOrigin, origin: virtualOrigin}
}

func (c *virtualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *virtualClock) Sleep(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.slept = append(c.slept, d)
	c.mu.Unlock()
}

// elapsed is how far the simulated timeline has moved, and polls how many times
// the loop slept to get there.
func (c *virtualClock) elapsed() (time.Duration, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at.Sub(c.origin), len(c.slept)
}

// onClock returns p running on this clock.
func (c *virtualClock) onClock(p Policy) Policy {
	p.Now, p.Sleep = c.Now, c.Sleep
	return p
}

// The wait loop is a function of the policy and the clock alone: run twice from
// the same origin against the same stuck holder and the two give up on the same
// poll of the same timeline. Under wall-clock time the poll count is a function
// of how long the process was descheduled, so a failure in the give-up could
// not be replayed from the instant it was seen.
func TestStuckHolderGivesUpOnTheSameStepEveryRun(t *testing.T) {
	p := Policy{Wait: 200 * time.Millisecond, Poll: 5 * time.Millisecond, Stale: time.Minute}
	run := func() (time.Duration, int, error) {
		dir := t.TempDir()
		lock := filepath.Join(dir, "store.lock")
		holdLock(t, lock)
		clock := newVirtualClock()
		ran := false
		err := With(lock, "known-host store", clock.onClock(p), Raw, func() error {
			ran = true
			return nil
		})
		if ran {
			t.Fatal("fn ran while another process held the lock")
		}
		elapsed, polls := clock.elapsed()
		return elapsed, polls, err
	}
	firstElapsed, firstPolls, firstErr := run()
	secondElapsed, secondPolls, secondErr := run()
	if firstErr == nil || secondErr == nil {
		t.Fatalf("With succeeded against a lock nobody released: %v / %v", firstErr, secondErr)
	}
	if firstElapsed != secondElapsed || firstPolls != secondPolls {
		t.Errorf("the same contention gave up at %s after %d polls and at %s after %d polls",
			firstElapsed, firstPolls, secondElapsed, secondPolls)
	}
	// The deadline is what ends the wait, not a scheduler: past Wait, and
	// within one poll of it, because the loop only looks at the clock between
	// polls.
	if firstElapsed <= p.Wait || firstElapsed > p.Wait+p.Poll {
		t.Errorf("gave up after %s; the deadline is %s and the loop checks it between polls of %s",
			firstElapsed, p.Wait, p.Poll)
	}
}

// A lock that ages past Stale on the simulated timeline is broken on the first
// attempt, with no poll at all. Wall-clock time cannot place a break that
// precisely: whether the break beat the deadline is a race between the test's
// ageing and the loop's first deadline check.
func TestStaleLockBreaksOnTheFirstPollOfAVirtualTimeline(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	holdLock(t, lock)
	stale := virtualOrigin.Add(-2 * time.Minute)
	if err := os.Chtimes(lock, stale, stale); err != nil {
		t.Fatal(err)
	}
	clock := newVirtualClock()
	p := Policy{Wait: 200 * time.Millisecond, Poll: 5 * time.Millisecond, Stale: time.Minute}
	ran := false
	if err := With(lock, "store", clock.onClock(p), Raw, func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("a stale lock was not broken: %v", err)
	}
	if !ran {
		t.Error("fn never ran after the stale lock was broken")
	}
	if elapsed, polls := clock.elapsed(); elapsed != 0 || polls != 0 {
		t.Errorf("the break waited %s over %d polls; a lock already stale is taken at once", elapsed, polls)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("the lock outlived the broken critical section: %v", err)
	}
}

// A lock stamped after now is a clock that stepped forward while the holder
// was inside its section: its age reads past Stale at once, and breaking it
// on age alone would put two holders in the section together. Never broken
// on age while the stamp is in the future; the holderAlive pid check is the
// only break that can still name a live holder then, and it answers false
// for a dead one, so the lock waits out the deadline instead.
func TestFutureStampedLockNeverBreaksOnAgeAlone(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	holdLock(t, lock)
	future := virtualOrigin.Add(time.Hour)
	if err := os.Chtimes(lock, future, future); err != nil {
		t.Fatal(err)
	}
	clock := newVirtualClock()
	p := Policy{Wait: 50 * time.Millisecond, Poll: 5 * time.Millisecond, Stale: time.Minute}
	ran := false
	if err := With(lock, "store", clock.onClock(p), Raw, func() error {
		ran = true
		return nil
	}); err == nil {
		t.Fatal("With broke a future-stamped lock on age alone")
	}
	if ran {
		t.Error("fn ran while a future-stamped lock stood")
	}
}

// holdLock takes the lock the way a peer process would and leaves it behind,
// so a test can contend with a holder that never releases.
func holdLock(t *testing.T, lock string) {
	t.Helper()
	f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatalf("plant the peer lock: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close the planted lock: %v", err)
	}
}

// The critical section runs, and the lock is gone on the way out: a lock file
// left behind makes every later caller report a holder that is not running.
func TestWithRunsAndReleases(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	ran := false
	if err := With(lock, "store", testPolicy(), Raw, func() error {
		ran = true
		if _, err := os.Stat(lock); err != nil {
			t.Errorf("the lock was not held while fn ran: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatalf("uncontended With: %v", err)
	}
	if !ran {
		t.Error("fn never ran")
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("the lock outlived the critical section: %v", err)
	}
}

// A claimAside crash leaves its private staging file beside the lock, and
// nothing else ever removes it: the put-back that ends a claim never runs
// for a dead process. The next acquisition sweeps an aged-out leftover
// before it takes the lock, and spares a fresh one, which may belong to a
// peer mid-claim. A sweep that cannot unlink names the leftover rather
// than reporting a clean acquisition beside it.
func TestWithSweepsAgedClaimLeftoversAndSparesFreshOnes(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "store.lock")
	old := time.Now().Add(-25 * time.Hour)
	aged := filepath.Join(dir, ClaimPrefix+"dead")
	if err := os.WriteFile(aged, []byte("toktop-lock 1 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(aged, old, old); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(dir, ClaimPrefix+"live")
	if err := os.WriteFile(fresh, []byte("toktop-lock 2 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := With(lock, "store", testPolicy(), Raw, func() error { return nil }); err != nil {
		t.Fatalf("With beside claim leftovers: %v", err)
	}
	if _, err := os.Stat(aged); !os.IsNotExist(err) {
		t.Errorf("aged claim leftover survived the sweep: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("a fresh claim staging file was swept while its peer may be mid-claim: %v", err)
	}
}

// fn's own failure is the caller's answer, and the release still happens: a
// lock kept past a failed critical section is the wedge the whole package
// exists to avoid.
func TestWithReleasesOnAFailedCriticalSection(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	want := errors.New("read-modify-write failed")
	err := With(lock, "store", testPolicy(), Raw, func() error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("With = %v, want the failure fn returned", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("a failed critical section left the lock behind: %v", err)
	}
}

// A lock held by a peer is waited on, not taken: the second caller runs only
// once the first is out, and never interleaves with it.
func TestWithWaitsForTheHolder(t *testing.T) {
	// Same-process peer held through With itself, so the in-process
	// exclusion (not the file) is what the waiter blocks on here; the
	// sequential entry below proves the file lock is also taken.
	lock := filepath.Join(t.TempDir(), "store.lock")
	release := make(chan struct{})
	held := make(chan struct{})
	// With removes the lock after fn returns, so the test waits for both
	// calls to return before TempDir cleanup runs.
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- With(lock, "first", testPolicy(), Raw, func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held

	ran := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- With(lock, "second", testPolicy(), Raw, func() error { close(ran); return nil })
	}()
	select {
	case <-ran:
		t.Fatal("the second caller ran while the lock was held")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the second caller never got the lock after the holder released")
	}
	for _, done := range []chan error{firstDone, secondDone} {
		if err := <-done; err != nil {
			t.Fatalf("contended With: %v", err)
		}
	}
}

// A lock nobody releases is a real failure with a real cause: the give-up
// names what is locked and how long the caller waited, so the operator can
// tell a slow peer from a wedged one.
func TestWithGivesUpOnAStuckHolder(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	holdLock(t, lock)

	clock := newVirtualClock()
	err := With(lock, "known-host store", clock.onClock(testPolicy()), Raw, func() error {
		t.Error("fn ran while another process held the lock")
		return nil
	})
	if err == nil {
		t.Fatal("With succeeded against a lock nobody released")
	}
	for _, want := range []string{"known-host store", "locked by another toktop", testPolicy().Wait.String()} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("give-up message %q does not name %q", err, want)
		}
	}
}

// A stale lock that will not unlink is a different failure from a live one,
// and reporting it as the latter names a peer that is not running. The
// message carries the path, so it goes through the caller's redactor: a
// caller that hides its home directory must not leak one into an error. A
// non-empty directory stands in for the unlink that keeps failing (a
// read-only config dir cannot be arranged portably), and it also proves the
// retry gives up on the deadline instead of spinning on the stale arm.
func TestWithReportsAnUnremovableStaleLock(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "store.lock")
	if runtime.GOOS == "windows" {
		// An exclusive create over a directory fails with EISDIR there, before
		// the stale arm. A file held open is the windows unlink that keeps
		// failing: Go opens without FILE_SHARE_DELETE.
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		held, err := os.Open(lock)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = held.Close() })
	} else {
		if err := os.Mkdir(lock, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(lock, "held"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stale := virtualOrigin.Add(-2 * time.Minute)
	if err := os.Chtimes(lock, stale, stale); err != nil {
		t.Fatal(err)
	}

	redact := func(s string) string { return strings.ReplaceAll(s, dir, "<home>") }
	clock := newVirtualClock()
	err := With(lock, "known-host store", clock.onClock(testPolicy()), redact, func() error {
		t.Error("fn ran while the lock could not be broken")
		return nil
	})
	if err == nil {
		t.Fatal("With succeeded against a stale lock that would not unlink")
	}
	// On the simulated timeline the spin the stale arm would have caused is a
	// poll count, not a wall-clock stall.
	if elapsed, polls := clock.elapsed(); elapsed > 10*time.Second || polls > int(testPolicy().Wait/testPolicy().Poll)+1 {
		t.Errorf("the give-up took %s over %d polls; the stale arm spins instead of checking the deadline", elapsed, polls)
	}
	for _, want := range []string{"known-host store", "could not be removed", "<home>"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("give-up message %q does not name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), dir) {
		t.Errorf("give-up message %q leaked the unredacted path", err)
	}
	// The redaction rewrites the path a *fs.PathError (or, for the claiming
	// rename on windows, an *os.LinkError) carries; it must not cost the
	// caller the reason the call failed.
	wantPath := filepath.Join("<home>", "store.lock")
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		if pe.Path != wantPath {
			t.Errorf("PathError.Path = %q, want the redacted lock path %q", pe.Path, wantPath)
		}
		if pe.Err == nil {
			t.Error("PathError.Err is nil, so the reason the break failed was dropped")
		}
	case errors.As(err, &le):
		if le.Old != wantPath {
			t.Errorf("LinkError.Old = %q, want the redacted lock path %q", le.Old, wantPath)
		}
		if le.Err == nil {
			t.Error("LinkError.Err is nil, so the reason the break failed was dropped")
		}
	default:
		t.Fatalf("give-up error %v carries no path error; the cause is unreachable", err)
	}
}

// A lock older than the stale age belongs to a process that died holding it.
// Waiting out the full deadline on it would report a holder that is not
// running, so it is broken and the caller proceeds.
func TestWithBreaksAStaleLock(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "store.lock")
	holdLock(t, lock)
	stale := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(lock, stale, stale); err != nil {
		t.Fatal(err)
	}

	ran := false
	if err := With(lock, "store", testPolicy(), Raw, func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("a stale lock was not broken: %v", err)
	}
	if !ran {
		t.Error("fn never ran after the stale lock was broken")
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Errorf("the lock outlived the broken critical section: %v", err)
	}
}

// A lock that cannot be created fails the work rather than running it
// unlocked: an unwritable directory or a filesystem without exclusive
// create would otherwise put the host-key store and the installed binary
// back to last-write-wins between two processes, silently.
func TestWithFailsWhenTheLockCannotBeCreated(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "absent", "store.lock")
	ran := false
	err := With(lock, "store", testPolicy(), Raw, func() error {
		ran = true
		return nil
	})
	if ran {
		t.Error("fn ran unlocked: the missing exclusion is the failure, not a fallback")
	}
	if err == nil {
		t.Fatal("With succeeded over a lock it could not take")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("With = %v, want the create failure folded in", err)
	}
}

// TestLockHelperProcess is not a test: it is the live peer the tests below
// contend with, re-exec'd through the test binary and held open on stdin, so
// its pid names a process that is genuinely running rather than this one.
func TestLockHelperProcess(t *testing.T) {
	if os.Getenv("LOCKFILE_TEST_HELPER") != "1" {
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// A forward wall-clock step (NTP catch-up at boot, a resumed VM) inflates a
// live holder's lock age past Stale in one read, and breaking it puts two
// holders in the read-modify-write at once — the interleaving the lock
// exists to close. Age alone must not break a lock whose token names a
// process that is still running; once that process is gone the same aged
// lock breaks as before.
func TestLiveHolderLockIsNotBrokenByAgeAlone(t *testing.T) {
	helper := exec.Command(os.Args[0], "-test.run=TestLockHelperProcess")
	helper.Env = append(os.Environ(), "LOCKFILE_TEST_HELPER=1")
	if _, err := helper.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() {
		_ = helper.Wait()
		close(reaped)
	}()
	defer func() {
		_ = helper.Process.Kill()
		<-reaped
	}()

	lock := filepath.Join(t.TempDir(), "store.lock")
	token := fmt.Sprintf("toktop-lock %d 1\n", helper.Process.Pid)
	if err := os.WriteFile(lock, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	// Age the lock an hour: what a forward step of that size makes a lock
	// written seconds ago look like.
	stale := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, stale, stale); err != nil {
		t.Fatal(err)
	}

	ran := false
	err := With(lock, "store", testPolicy(), Raw, func() error {
		ran = true
		return nil
	})
	if ran {
		t.Fatal("With ran beside a live holder whose lock only looked stale")
	}
	if err == nil {
		t.Fatal("With succeeded against a live holder's aged lock")
	}

	// The holder dies holding it: the same aged lock now breaks.
	_ = helper.Process.Kill()
	<-reaped
	ran = false
	if err := With(lock, "store", testPolicy(), Raw, func() error {
		ran = true
		return nil
	}); err != nil {
		t.Fatalf("a stale lock whose holder is gone was not broken: %v", err)
	}
	if !ran {
		t.Error("fn never ran after the dead holder's lock was broken")
	}
}

// Raw is the policy a caller with nothing to hide passes: the lock path
// reaches its own messages unchanged.
func TestRawIsIdentity(t *testing.T) {
	const path = "/home/operator/.config/toktop/known_hosts"
	if got := Raw(path); got != path {
		t.Errorf("Raw(%q) = %q, want it unchanged", path, got)
	}
}

// redactPathErr: a PathError's path must be redacted while Op/Err survive,
// or the lock/unwritable-dir errors leak the account name the redaction
// exists to remove (the wrap prints the redacted path, then the raw one).
// Non-PathError passes through unchanged (identity), so errors.Is reaches
// the cause either way.
func TestRedactPathErrRedactsPathButKeepsCause(t *testing.T) {
	home := filepath.Join(t.TempDir(), "private-user")
	raw := &fs.PathError{Op: "open", Path: filepath.Join(home, "bin", "store.lock"), Err: fs.ErrPermission}
	redact := func(s string) string { return strings.Replace(s, home, "~", 1) }
	got := redactPathErr(redact, raw)
	var pe *fs.PathError
	if !errors.As(got, &pe) {
		t.Fatalf("redactPathErr = %T %v, want *PathError", got, got)
	}
	if pe.Op != "open" || pe.Path != filepath.Join("~", "bin", "store.lock") {
		t.Fatalf("redacted = %+v, want op=open path=~/bin/store.lock", pe)
	}
	if !errors.Is(got, fs.ErrPermission) {
		t.Fatal("redactPathErr dropped the cause: errors.Is(Permission) = false")
	}
	if strings.Contains(got.Error(), "private-user") {
		t.Fatalf("redacted error still names the account: %q", got.Error())
	}
	// The rename that claims a stale lock fails with an *os.LinkError naming
	// both paths.
	link := &os.LinkError{Op: "rename", Old: filepath.Join(home, "store.lock"), New: filepath.Join(home, ".claim"), Err: fs.ErrPermission}
	got = redactPathErr(redact, link)
	if strings.Contains(got.Error(), "private-user") || !errors.Is(got, fs.ErrPermission) {
		t.Fatalf("redacted LinkError = %q (cause kept: %v), want both paths folded and the cause kept", got, errors.Is(got, fs.ErrPermission))
	}
	plain := errors.New("boom")
	if got := redactPathErr(redact, plain); got != plain {
		t.Fatalf("non-PathError altered: %v, want the same error", got)
	}
}

// With against an unwritable/missing directory must fail (not run fn
// unlocked) and the error must carry the redacted path only: running
// unlocked beside a peer loses pins/installs interleaved.
func TestLockWithUnwritableDirFailsRedacted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private-user", "no-such-dir")
	lock := filepath.Join(dir, "store.lock")
	ran := false
	err := With(lock, "store", testPolicy(), Raw, func() error { ran = true; return nil })
	// Raw redactor: path appears verbatim here, but the call must fail and
	// fn must not run unlocked.
	if err == nil {
		t.Fatal("With in a missing directory succeeded; fn would run without exclusion")
	}
	if ran {
		t.Fatal("fn ran without holding the lock")
	}
	if !strings.Contains(err.Error(), "cannot take the lock") {
		t.Fatalf("With error = %v, want cannot-take-the-lock naming the cause", err)
	}
	// Redacting redactor: the account segment must not survive anywhere,
	// including the wrapped PathError clause.
	err = With(lock, "store", testPolicy(), func(s string) string {
		return strings.ReplaceAll(s, "private-user", "~")
	}, func() error { ran = true; return nil })
	if err == nil || strings.Contains(err.Error(), "private-user") {
		t.Fatalf("redacted With error (%v), want nil-free and no account name", err)
	}
}

// A put-back that cannot restore the claimed lock must surface, not be
// dropped: the claimed inode then stands only under its private name,
// invisible to every reader of the lock path, and a caller told a bare
// "not removed" would wait out a lock no reader can see. Exercised
// directly because the reachable non-ErrExist put-back failure needs a
// link failure the claim rename itself would not survive.
func TestPutBackFailureIsSurfaced(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "store.lock")
	aside := filepath.Join(dir, "aside")
	if err := os.WriteFile(aside, []byte("4242:9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(aside, "store.lock")
	if err := putBack(blocked, aside); err == nil {
		t.Fatal("putBack onto a path under a regular file = nil, want the link failure surfaced")
	} else if !strings.Contains(err.Error(), "could not put back") {
		t.Fatalf("putBack error = %q, want it to name the failed put-back", err)
	}
	if _, err := os.Stat(aside); err != nil {
		t.Fatalf("claimed lock was dropped despite the failed put-back: %v", err)
	}
	if err := putBack(lock, aside); err != nil {
		t.Fatalf("ordinary putBack = %v, want nil", err)
	}
	if _, err := os.Stat(aside); !os.IsNotExist(err) {
		t.Fatalf("private name survived an ordinary put-back: %v", err)
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatalf("lock not restored by the ordinary put-back: %v", err)
	}
}
