// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A present-but-unreadable attribution file dropped every session it named
// with no line anywhere, reading exactly like an agent that never ran. The
// sqlite stores already latch one line per outage (auditStoreRead); these
// files must do the same, and a missing file must stay silent.

func testIndexReset(t *testing.T) {
	t.Helper()
	indexReadState.Lock()
	indexReadState.failed = map[string]bool{}
	indexReadState.order = nil
	indexReadState.Unlock()
	t.Cleanup(func() {
		indexReadState.Lock()
		indexReadState.failed = map[string]bool{}
		indexReadState.order = nil
		indexReadState.Unlock()
	})
}

func TestUnreadableAgyHistoryIsReportedOnce(t *testing.T) {
	testIndexReset(t)
	lines := captureAudit(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	// A line past the scanner buffer fails the read outright.
	if err := os.WriteFile(path, []byte(strings.Repeat("x", agyHistoryLineMax+10)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, ok := loadAgyHistory(path); ok {
			t.Fatal("oversized history reported readable")
		}
	}
	if got := strings.Count(lines.String(), "attribution file unreadable"); got != 1 {
		t.Errorf("%d audit lines for 3 polls, want 1 latched:\n%s", got, lines.String())
	}
	if !strings.Contains(lines.String(), path) {
		t.Errorf("line does not name the file:\n%s", lines.String())
	}
	// Repaired: reads again, latch clears, a later outage reports again.
	if err := os.WriteFile(path, []byte(`{"conversationId":"c1","workspace":"/w"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadAgyHistory(path); !ok {
		t.Fatal("repaired history did not read")
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", agyHistoryLineMax+10)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loadAgyHistory(path)
	if got := strings.Count(lines.String(), "attribution file unreadable"); got != 2 {
		t.Errorf("%d audit lines after repair+refail, want 2:\n%s", got, lines.String())
	}
}

func TestMissingAgyIndexStaysSilent(t *testing.T) {
	testIndexReset(t)
	lines := captureAudit(t)
	if _, ok := loadAgyHistory(filepath.Join(t.TempDir(), "nope.jsonl")); ok {
		t.Fatal("missing history reported readable")
	}
	if _, ok := loadAgyLast(filepath.Join(t.TempDir(), "nope.json")); ok {
		t.Fatal("missing last reported readable")
	}
	if lines.String() != "" {
		t.Errorf("missing index produced audit noise:\n%s", lines.String())
	}
}

func TestMalformedAgyLastIsReported(t *testing.T) {
	testIndexReset(t)
	lines := captureAudit(t)
	path := filepath.Join(t.TempDir(), "last_conversations.json")
	if err := os.WriteFile(path, []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadAgyLast(path); ok {
		t.Fatal("malformed last reported readable")
	}
	if !strings.Contains(lines.String(), "attribution file unreadable") {
		t.Errorf("malformed last produced no line:\n%s", lines.String())
	}
}

func TestUnreadableKimiStateIsReported(t *testing.T) {
	testIndexReset(t)
	lines := captureAudit(t)
	dir := t.TempDir()
	// A directory where state.json belongs: present, but not readable as a file.
	if err := os.Mkdir(filepath.Join(dir, "state.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := readKimiState(dir); ok {
		t.Fatal("directory state.json reported readable")
	}
	if !strings.Contains(lines.String(), "attribution file unreadable") {
		t.Errorf("unreadable state.json produced no line:\n%s", lines.String())
	}
}

func TestUnreadableKimiStoreIsReported(t *testing.T) {
	testIndexReset(t)
	lines := captureAudit(t)
	// A file where the store directory belongs fails ReadDir for a reason
	// other than absence. The file is the store path itself: a path under a
	// file reads as absent on windows.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := blocker
	if got := kimiStoreDirs(store, time.Now()); got != nil {
		t.Fatalf("unreadable store listed %v", got)
	}
	if !strings.Contains(lines.String(), "attribution file unreadable") {
		t.Errorf("unreadable kimi store produced no line:\n%s", lines.String())
	}
}
