// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `make verify-restore` is the recovery drill for the one backup this
// project has (docs/RECOVERY.md, Backing the store up): it unpacks an
// OPERATOR archive into a scratch directory and parses every copy a
// restore reads. A target that only lists the tar, or only parses
// known_hosts, would leave a truncated archive or a damaged .bak
// reading as a good backup — backup success measured by exit code
// alone. So the target's own checks are pinned here: the non-empty
// guard, the listing, the parse of both copies, and the runbook
// naming it, or the drill silently stops proving a restore.
func TestVerifyRestoreTargetChecksBothCopies(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	mk := string(raw)
	for _, want := range []string{
		".PHONY: verify-restore",
		"verify-restore: ##",
		"[ ! -s \"$$archive\" ]",
		"tar -tzf \"$$archive\"",
		"known_hosts.bak",
		"ssh-keygen -l -f \"$$tmp/toktop/known_hosts\"",
		"ssh-keygen -l -f \"$$tmp/toktop/known_hosts.bak\"",
		"known_hosts.displaced",
	} {
		if !strings.Contains(mk, want) {
			t.Errorf("Makefile verify-restore has no %q: the drill or one check it must run is gone", want)
		}
	}
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "make verify-restore") {
		t.Errorf("%s does not name `make verify-restore`; the runbook's verify step and the target must stay the same drill", recoveryTable)
	}
}
