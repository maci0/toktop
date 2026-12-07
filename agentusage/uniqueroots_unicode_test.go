// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"path/filepath"
	"slices"
	"testing"
)

// uniqueRoots must collapse spellings SameDir calls one directory. On macOS
// cursorRoots/dshRoots feed it pathSlug(dirVariants(...)) output, which
// carries both the NFC and NFD forms of an accented project; comparing the
// raw roots with spellingEqual folds case only, so the twin survived and
// its transcripts were walked (and counted) twice. On Linux the same two
// forms are two directories and must both stay.
func TestUniqueRootsCollapsesSameDirectorySpellings(t *testing.T) {
	nfc := filepath.Join("home", "caf\u00e9proj", "agent-transcripts")
	nfd := filepath.Join("home", "cafe\u0301proj", "agent-transcripts")
	got := uniqueRoots([]string{nfc, nfd, nfc, ""})
	if SameDir(nfc, nfd) {
		if want := []string{nfc}; !slices.Equal(got, want) {
			t.Errorf("uniqueRoots(NFC, NFD, NFC) = %q, want one root %q on this platform", got, want)
		}
		return
	}
	if want := []string{nfc, nfd}; !slices.Equal(got, want) {
		t.Errorf("uniqueRoots(NFC, NFD, NFC) = %q, want both spellings %q where they are two directories", got, want)
	}
	// Exact duplicates collapse on every platform.
	if got := uniqueRoots([]string{nfc, nfc}); !slices.Equal(got, []string{nfc}) {
		t.Errorf("uniqueRoots(exact dup) = %q, want one root", got)
	}
}
