// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows && sqlite

package agentusage

// platformDataDir is empty on non-Windows sqlite builds. The caller
// (openCodeDBPath) already resolved $XDG_DATA_HOME and falls back to
// ~/.local/share, so no platform probe is needed here. Gated to sqlite
// because the sole caller lives in opencode_sqlite.go.

func platformDataDir() string { return "" } // no Windows probe to run
