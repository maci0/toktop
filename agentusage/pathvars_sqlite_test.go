// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build sqlite

package agentusage

import (
	"path/filepath"
	"testing"
)

// Set-but-empty OPENCODE_DB read as unset earlier: LookupEnv reported it set
// and the name resolved to the opencode directory itself. A blank value and
// a padded absolute path follow the same trimmed rule as the other readers.
func TestOpenCodeDBPathEmptyAndPadded(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	def := filepath.Join(data, "opencode", "opencode.db")
	for _, v := range []string{"", "  \n", "\t"} {
		t.Setenv("OPENCODE_DB", v)
		if got := openCodeDBPath(); got != def {
			t.Fatalf("OPENCODE_DB=%q: got %q, want default %q", v, got, def)
		}
	}
	abs := filepath.Join(data, "custom.db")
	t.Setenv("OPENCODE_DB", abs+"\n")
	if got := openCodeDBPath(); got != abs {
		t.Fatalf("padded absolute: got %q, want %q", got, abs)
	}
	t.Setenv("OPENCODE_DB", "custom.db")
	t.Setenv("XDG_DATA_HOME", data+" \n")
	if got, want := openCodeDBPath(), filepath.Join(data, "opencode", "custom.db"); got != want {
		t.Fatalf("padded data home: got %q, want %q", got, want)
	}
}
