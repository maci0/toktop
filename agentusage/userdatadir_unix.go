// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows

package agentusage

// userDataDir is the platform data directory on non-Windows builds. On
// Linux and macOS it is $XDG_DATA_HOME or ~/.local/share, which the caller
// already resolved explicitly, so this probe is empty there and the
// caller's POSIX spelling stands.
func userDataDir() (string, error) { return "", nil }
