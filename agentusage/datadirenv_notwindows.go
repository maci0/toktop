// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows

package agentusage

// PlatformDataDirEnvVars is empty here: no probe runs off Windows.
func PlatformDataDirEnvVars() []string { return nil }

// IgnoredDataDirEnv mirrors the Windows probe for the startup warning;
// off Windows there is no probe to misconfigure.
func IgnoredDataDirEnv() string { return "" }
