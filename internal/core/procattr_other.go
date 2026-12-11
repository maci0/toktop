//go:build !unix && !windows

package core

import "os/exec"

// GroupKill is a no-op where there is no process group or job to signal:
// the deadline kill is os/exec's Process.Kill, which terminates the direct
// child only. Unix has process groups (procattr_unix.go) and Windows has
// Job Objects (procattr_windows.go); a platform with neither leaves the
// tree a hung wrapper spawned behind, which the comment here names rather
// than hides.
func GroupKill(*exec.Cmd) {}

// KillGroup has nothing to signal here, for the reason GroupKill has: with
// no group or job of the command's own there is nothing to address, so the
// deferred call every caller makes after it is a no-op rather than a
// missing one.
func KillGroup(*exec.Cmd) {}
