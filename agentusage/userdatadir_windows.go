// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows && sqlite

package agentusage

import (
	"os"
	"path/filepath"
	"strings"
)

// platformDataDir is the Windows data directory opencode uses:
// %LOCALAPPDATA%, falling back to %APPDATA%. A blank or relative value
// names nothing, the same absolute-only rule the other XDG readers apply.
func platformDataDir() string {
	for _, name := range []string{"LOCALAPPDATA", "APPDATA"} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" && filepath.IsAbs(v) {
			return v
		}
	}
	return ""
}
