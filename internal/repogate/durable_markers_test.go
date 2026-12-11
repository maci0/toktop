// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Go pin store and the self-update install flush their renames through
// core.SyncDir; the Makefile recipes that do the same job for the site
// markers and `make install` flushed nothing, so a crash could lose the new
// directory entry and leave the previous record or binary in place after
// the recipe reported the new state. `make check-durable-markers` pins the
// sync_path calls in those recipes; this test pins that the gate itself is
// wired where it must be: defined, and run by `check`, so a recipe that
// drops its flush is refused rather than silently unbacked.
func TestDurableMarkersSyncIsWired(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	mk := string(raw)
	for _, want := range []string{
		"define SYNC_PATH_FN",
		"sync_path $(SITE_DEPLOYED) $(SITE_STATE)",
		"sync_path $(SITE_ROLLED_BACK) $(SITE_STATE)",
		`sync_path "$$dest"`,
		"rm -rf $(SITE_DEPLOYED) && sync_path $(SITE_STATE)",
		".PHONY: check-durable-markers",
		"check-durable-markers: ##",
		"@$(MAKE) --no-print-directory check-durable-markers",
	} {
		if !strings.Contains(mk, want) {
			t.Errorf("Makefile has no %q: the marker/install flush or its gate is gone", want)
		}
	}
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "sync_path") {
		t.Errorf("%s does not record that the markers are flushed; the RPO row prices a crash the flush now covers", recoveryTable)
	}
}
