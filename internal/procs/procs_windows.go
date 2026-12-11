//go:build windows

package procs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
)

func init() {
	platformList = listWindows
}

type cimProc struct {
	ProcessID      int    `json:"ProcessId"`
	Name           string `json:"Name"`
	CommandLine    string `json:"CommandLine"`
	WorkingSetSize uint64 `json:"WorkingSetSize"`
	KernelModeTime uint64 `json:"KernelModeTime"`
	UserModeTime   uint64 `json:"UserModeTime"`
}

// windowsTicksPerJiffy is how many of the 100-nanosecond units Win32_Process
// reports CPU time in make up one jiffy: a second is 1e7 of those units and
// clkTck jiffies, so the delta math in procs.go works the same on every
// platform.
const windowsTicksPerJiffy = 1e7 / clkTck

// windowsCPUTicks is a process's cumulative kernel plus user time in jiffies.
// Without it every process reports 0% CPU on windows while linux and darwin
// report the real figure, which the engine panels print per process.
//
// The sum saturates: the two CIM fields are separate 100-ns counters and
// their sum can pass MaxUint64, and the wrapped value becomes the sampler's
// new baseline, so the process would read 0% until its real tick count
// overtook it.
func windowsCPUTicks(kernel, user uint64) uint64 {
	return core.SatAddU64(kernel, user) / windowsTicksPerJiffy
}

// windowsShell is the PowerShell CIM runs under. See pickShell for why
// neither implementation can be named outright.
//
// A resolved path is cached for the life of the process: the shell does
// not move under a running dashboard, and re-resolving it on every sweep
// would re-walk PATH per poll. A resolution that finds nothing is not
// cached. LookPath can miss transiently — PATH edited in another
// terminal, a shell installed after launch — and caching the miss would
// pin the process listing to errNoShell for the life of the process,
// one failed sweep per refresh window, long after the shell appeared.
// The sampler already throttles sweeps, so retrying the lookup per
// sweep costs one PATH walk per window, never a spin.
var (
	shellMu    sync.Mutex
	shellCache string
)

func windowsShell() string {
	shellMu.Lock()
	defer shellMu.Unlock()
	if shellCache != "" {
		return shellCache
	}
	name := pickShell(exec.LookPath, "pwsh", "powershell")
	if name == "" {
		return ""
	}
	// Resolve to the full path: exec.Command with a bare name falls back to
	// the implicit current-directory search on Windows, so a pwsh.exe or
	// powershell.exe planted in the working directory would run instead
	// of the installed shell. A match in "." (exec.ErrDot) is that plant,
	// so it is refused rather than absolutized.
	p, err := exec.LookPath(name)
	if err != nil || errors.Is(err, exec.ErrDot) {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	shellCache = abs
	return abs
}

// listWindows queries Win32_Process via PowerShell CIM once per poll.
// There is no unprivileged pure-Go window into the NT process table with
// command lines; CIM is the documented interface and needs no vendor libs.
func listWindows() ([]raw, error) {
	shell := windowsShell()
	if shell == "" {
		return nil, errNoShell
	}
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	// PowerShell 5.1 otherwise writes redirected stdout in the OEM code
	// page, which json.Unmarshal rejects for command lines that are not ASCII.
	// PowerShell 7 is UTF-8 already; the assignment is a no-op there.
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-Command",
		`$OutputEncoding = [Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-CimInstance Win32_Process | Select-Object ProcessId,Name,CommandLine,WorkingSetSize,KernelModeTime,UserModeTime | ConvertTo-Json -Compress`)
	cmd.WaitDelay = listPipeGrace
	core.GroupKill(cmd)
	// Deferred beside the group, and for the reason listDarwin gives: CIM is
	// polled on a dashboard timer (defaultSamplerRefresh), and a helper
	// PowerShell spawned that outlives it is one more process per sweep for the
	// life of the process. On Windows the group is a Job Object
	// (procattr_windows.go in core), so the two listers share one shape and
	// the deferred terminate takes the tree the direct-child kill misses.
	defer core.KillGroup(cmd)
	out := core.NewCappedWriter(maxListOutput)
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s -NoProfile -Command Get-CimInstance Win32_Process: %w", shell, err)
	}
	outBytes := out.Bytes()
	var procs []cimProc
	if err := json.Unmarshal(outBytes, &procs); err != nil {
		var single cimProc
		if serr := json.Unmarshal(outBytes, &single); serr != nil {
			return nil, fmt.Errorf("%w: %v", errBadJSON, err)
		}
		procs = []cimProc{single}
	}
	list := make([]raw, 0, len(procs))
	for _, p := range procs {
		if p.ProcessID <= 0 {
			continue
		}
		args := splitWindowsArgs(p.CommandLine)
		r := raw{
			pid:   p.ProcessID,
			name:  p.Name,
			args:  append([]string{p.Name}, args...),
			rss:   p.WorkingSetSize,
			ticks: windowsCPUTicks(p.KernelModeTime, p.UserModeTime),
		}
		annotate(&r)
		list = append(list, r)
	}
	return list, nil
}

var errBadJSON = jsonError{}

type jsonError struct{}

func (jsonError) Error() string { return "unexpected powershell output" }

// errNoShell reports that the image carries neither PowerShell, so there is no
// documented way to read Win32_Process. It names the way out rather than
// surfacing the exec lookup failure, which reads as a missing file.
var errNoShell = noShellError{}

type noShellError struct{}

func (noShellError) Error() string {
	return "neither pwsh nor powershell is installed, so Win32_Process cannot be read"
}

func init() {
	// CIM enumeration costs seconds; serve a cached list between refreshes.
	defaultSamplerRefresh = 3 * time.Second
}
