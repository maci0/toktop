//go:build darwin || windows

package procs

import "time"

// listTimeout bounds OS-tooling process listings (darwin ps, windows
// PowerShell CIM). A hung tool must not stall every snapshot; the linux path
// reads procfs directly and never approaches it.
const listTimeout = 15 * time.Second

// listPipeGrace bounds the post-kill wait on the listing tool's output pipes
// (see Cmd.WaitDelay): a grandchild inheriting stdout must not keep the
// killed tool's Output call blocked forever.
const listPipeGrace = 500 * time.Millisecond

// maxListOutput bounds one listing's stdout. cmd.Output grows an internal
// buffer for whatever the tool prints before its deadline, and these
// listers run on a dashboard timer: a wedged or hostile ps/PowerShell on
// PATH printing for the whole window is a memory exhaustion, the same
// shape gpu caps vendor CLIs against (its 1 MiB fits one tool's handful
// of rows; a whole process table needs more). Past the cap the listing
// fails, and the sampler falls back to its last good snapshot.
const maxListOutput = 16 << 20
