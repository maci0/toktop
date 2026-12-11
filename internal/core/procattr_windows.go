//go:build windows

package core

import (
	"errors"
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// groupJobs holds the Job Object created for each live command, keyed by
// the *exec.Cmd itself: GroupKill stores it before Start, Cancel and the
// deferred KillGroup read it back, and KillGroup drops the entry and closes
// the handle. A job left in the map because a caller skipped KillGroup
// would pin its handle for the life of the process, so KillGroup is the
// documented pair every caller defers beside GroupKill, exactly as on unix.
var groupJobs sync.Map // *exec.Cmd -> windows.Handle

// GroupKill puts the command in a Job Object with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, the Windows equivalent of the unix
// process group: the deadline Cancel and the deferred KillGroup terminate
// the whole tree, not only the direct child. os/exec's default Cancel
// kills only the direct child, so a grandchild of a wrapper CLI is
// reparented and keeps running past the poll that started it; every caller
// here runs on a dashboard timer, so those survivors accumulate one per
// call for the life of the process.
//
// Assignment cannot happen before Start: os/exec exposes no suspended
// thread handle to resume after AssignProcessToJobObject, and a process
// created suspended and never resumed would hang Wait. So the job is
// created here and the child is assigned from Cancel/the deferred
// KillGroup once Process exists. A grandchild the wrapper spawns in the
// brief window before assignment escapes the job; that window is one
// syscall after Start (both hooks run before the caller reads output),
// and it is the ceiling of this mechanism. The alternative — creating the
// process suspended ourselves — would mean reimplementing os/exec's
// pipe and WaitDelay machinery, which is where the ceiling is named
// rather than hidden.
//
// It requires a command built with exec.CommandContext: os/exec refuses
// to start one whose Cancel it did not set.
func GroupKill(cmd *exec.Cmd) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		// No job: Cancel falls back to the direct-child kill os/exec
		// would have done itself, so the direct child still dies on
		// deadline. The tree leak is the gap this branch leaves, and
		// it is named here rather than silently.
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			return cmd.Process.Kill()
		}
		return
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			return cmd.Process.Kill()
		}
		return
	}
	groupJobs.Store(cmd, job)
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Assign first so the children the wrapper already spawned are
		// in the job when it terminates; TerminateJobObject then takes
		// the tree the direct-child kill would have missed. An assign
		// the job refuses (already in another job that forbids nesting)
		// used to degrade here to a bare TerminateJobObject over an
		// empty job, which killed nothing and reported nothing: the
		// direct-child kill is the fallback that at least ends the
		// wrapper, and its error is the one Cancel returns, so exec
		// does not read the deadline as handled while the tree lives.
		if assignToJob(cmd, job) != nil {
			return cmd.Process.Kill()
		}
		if err := windows.TerminateJobObject(job, 1); err != nil && !errors.Is(err, windows.ERROR_INVALID_HANDLE) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			// The job may already be empty (the whole tree exited);
			// that is the outcome the kill wanted.
			return err
		}
		return nil
	}
}

// assignToJob puts cmd's direct child in job and reports whether it did.
// A child that has already exited reports nil: there is nothing left to
// assign, and the tree the kill wanted is already gone. Any other refusal
// — the process is already in a job that forbids nesting, most commonly —
// is returned so the caller can fall back to the direct-child kill rather
// than terminating an empty job and reporting the deadline handled while
// the wrapper's tree keeps running; that degradation is the silent half
// this return exists to remove. Best-effort callers that cannot act on it
// (KillGroup's deferred terminate) may still discard it, but they now
// discard a named result rather than an unexamined one.
func assignToJob(cmd *exec.Cmd, job windows.Handle) error {
	if cmd.Process == nil {
		return nil
	}
	// cmd.Process is an *os.Process whose handle os/exec does not expose
	// portably; Pid is the documented identity, and OpenProcess with
	// QUERY_LIMITED_INFORMATION|SET_INFORMATION is enough for
	// AssignProcessToJobObject.
	ph, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_SET_INFORMATION, false, uint32(cmd.Process.Pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return nil // the child already exited; nothing to assign
		}
		return err
	}
	defer windows.CloseHandle(ph)
	return windows.AssignProcessToJobObject(job, ph)
}

// KillGroup terminates the command's job and closes its handle, and
// belongs deferred right after GroupKill for the same reason as on unix:
// exec calls Cancel only on a deadline, never on the WaitDelay path, so a
// wrapper that exits on its own while a grandchild still holds the output
// pipe is released by WaitDelay with the grandchild alive and
// unsignalled. The signal is unconditional, including after a clean exit:
// a wrapper that exits 0 having spawned a child is the case, not the
// exception. Closing the last handle with KILL_ON_JOB_CLOSE set also
// terminates any survivor the TerminateJobObject above could not reach,
// so the deferred call is the backstop for both paths.
//
// A command GroupKill never put in a job (creation failed) has no entry:
// there is nothing to signal, and the deferred call every caller makes is
// a no-op rather than a missing one.
func KillGroup(cmd *exec.Cmd) {
	v, ok := groupJobs.LoadAndDelete(cmd)
	if !ok {
		return
	}
	job := v.(windows.Handle)
	// A refused assign leaves an empty job here too; TerminateJobObject
	// over it kills nothing, so the direct kill is the fallback, named
	// for the same reason Cancel names it. The result is discarded here
	// because KillGroup has no error to return — the tree surviving a
	// deferred cleanup is the ceiling this records, not a new signal.
	assignErr := assignToJob(cmd, job)
	if assignErr == nil {
		// Terminate first: closing with KILL_ON_JOB_CLOSE would also kill,
		// but an explicit terminate keeps the exit code path the same as
		// the deadline Cancel above.
		_ = windows.TerminateJobObject(job, 1)
	} else if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	_ = windows.CloseHandle(job)
}
