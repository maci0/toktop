// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package agentusage

import (
	"os"
	"path/filepath"

	"github.com/maci0/toktop/internal/core"
)

// PlatformDataDirEnvVars names the variables platformDataDir probes, in
// precedence order. Exported so the startup warning and the near-miss pass
// name the same spellings the reader consults.
func PlatformDataDirEnvVars() []string { return []string{"LOCALAPPDATA", "APPDATA"} }

// IgnoredDataDirEnv returns the first probe variable set to a non-absolute
// path, the value platformDataDir skips: the same fallback the XDG readers
// take and the startup warning names for them. Only the name is returned,
// never the value. Empty when the first set probe is absolute or no probe
// is set.
func IgnoredDataDirEnv() string {
	for _, name := range PlatformDataDirEnvVars() {
		v := core.TrimASCIIWS(os.Getenv(name))
		if v == "" {
			continue
		}
		if filepath.IsAbs(v) {
			return ""
		}
		return name
	}
	return ""
}
