// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package lockfile

import "golang.org/x/sys/windows"

// pidAlive reports whether pid names a running process on this host, the
// Windows reading of signal zero: open it with the least access the
// exit-code query needs, and alive while the exit code is still
// STILL_ACTIVE (259). A pid that names nothing fails the open; a process
// this account may not open at all fails it too, and either way the holder
// is treated as running — the stale break forgone is a wait outlived, while
// one taken against a live holder is two holders in the section at once.
func pidAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return true
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == 259 // STILL_ACTIVE
}
