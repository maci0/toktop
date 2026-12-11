// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows && sqlite

package agentusage

import (
	"os"
	"path/filepath"

	"github.com/maci0/toktop/internal/core"
)

// platformDataDir is the Windows data directory opencode uses:
// %LOCALAPPDATA%, falling back to %APPDATA%. A blank or relative value
// names nothing, the same absolute-only rule the other XDG readers apply.
func platformDataDir() string {
	for _, name := range PlatformDataDirEnvVars() {
		if v := core.TrimASCIIWS(os.Getenv(name)); v != "" && filepath.IsAbs(v) {
			return v
		}
	}
	return ""
}
