// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package agentusage

import (
	"os"
	"strings"
)

// userDataDir is the Windows data directory opencode uses: %LOCALAPPDATA%,
// falling back to %APPDATA%. A blank or relative value names nothing, the
// same absolute-only rule the other XDG readers apply.
func userDataDir() (string, error) {
	for _, name := range []string{"LOCALAPPDATA", "APPDATA"} {
		if v := strings.TrimSpace(os.Getenv(name)); v != "" {
			return v, nil
		}
	}
	return "", nil
}
