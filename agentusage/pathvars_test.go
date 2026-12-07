// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"path/filepath"
	"testing"
)

// A GAUNTLET_HOME exported from a command substitution keeps its newline.
// Trimmed like the secret and frame readers, it still resolves.
func TestTrimmedPathEnvVars(t *testing.T) {
	gh := t.TempDir()
	t.Setenv("GAUNTLET_HOME", gh+" \n")
	if got, want := DefinitionsPath(), filepath.Join(gh, "agents.json"); got != want {
		t.Fatalf("DefinitionsPath() = %q, want %q", got, want)
	}
	t.Setenv("KIMI_CODE_HOME", gh+"\n")
	if got, want := KimiStorePath(), filepath.Join(gh, "sessions"); got != want {
		t.Fatalf("KimiStorePath() = %q, want %q", got, want)
	}
}
