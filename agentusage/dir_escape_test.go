// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A spec root that escapes its {dir} must not walk outside the project:
// the definitions file declares where one agent keeps its transcripts,
// and a root of "{dir}/../../etc" would read .jsonl-shaped usage out of
// any tree the operator can reach, attributed to this project alone.
func TestDirRootEscapeIsRefused(t *testing.T) {
	work := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(work, filepath.Join(outside, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterSpec("escapetest", Spec{Roots: []string{"{dir}/" + rel}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UnregisterSpec("escapetest") })
	w := Watch("escapetest", work, time.Now())
	if w == nil {
		t.Fatal("watcher nil")
	}
	append_(t, filepath.Join(outside, "logs", "usage.jsonl"), `{"usage":{"output_tokens":99}}`)
	w.Poll()
	if got := w.Sample().Output; got != 0 {
		t.Fatalf("escaped {dir} root counted outside usage: %d", got)
	}
	// Positive control: a root inside the project still counts.
	if err := os.MkdirAll(filepath.Join(work, ".logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RegisterSpec("escapetest2", Spec{Roots: []string{"{dir}/.logs"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { UnregisterSpec("escapetest2") })
	w2 := Watch("escapetest2", work, time.Now())
	append_(t, filepath.Join(work, ".logs", "usage.jsonl"), `{"usage":{"output_tokens":7}}`)
	w2.Poll()
	if got := w2.Sample().Output; got != 7 {
		t.Fatalf("in-project {dir} root counted %d, want 7", got)
	}
}
