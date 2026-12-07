// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package lockfile

// pidAlive has no Windows reading here: the standard library offers no
// signal-zero liveness probe, and FindProcess accepts a pid that names
// nothing. Answering false leaves the stale break to the age rule alone,
// which is the behaviour this package has always had on Windows.
func pidAlive(pid int) bool {
	return false
}
