// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows

package lockfile

import (
	"errors"
	"syscall"
)

// pidAlive reports whether pid names a running process on this host. Signal
// zero asks without delivering: no such process is dead, and no permission
// is a process this account may not signal but that is plainly running.
// Anything else is treated as running too — the stale break forgone is a
// wait outlived, while one taken against a live holder is two holders in
// the section at once.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || !errors.Is(err, syscall.ESRCH)
}
