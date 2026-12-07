// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"path/filepath"
	"testing"
)

func TestTrimmedEnvPathVars(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("XDG_CONFIG_HOME", abs+" \n")
	if got, want := defaultKnownHostsPath(), filepath.Join(abs, "toktop", "known_hosts"); got != want {
		t.Fatalf("defaultKnownHostsPath() = %q, want %q", got, want)
	}
	t.Setenv("USER", "alice\n")
	t.Setenv("USERNAME", "bob")
	if got := currentUser(); got != "alice" {
		t.Fatalf("currentUser() = %q, want alice", got)
	}
}
