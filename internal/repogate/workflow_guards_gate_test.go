// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorkflowGuardsRefuseEmptyWorkflowSet pins the fail-closed shape of the
// Makefile guards that read $(WORKFLOWS): check-ci-tags, check-ci-env,
// check-benchmark-modes and check-yaml. Each spells its workflow half as an
// awk or a loop over that list, so an empty match (a wildcard that stopped
// matching here, a checkout that lost .github/workflows) read as "nothing
// untagged, nothing unpinned, nothing to lint" and exited 0 over a comparison
// that never happened — the empty-set pass check-workflow-shell already
// refuses for its extracted blocks and workflowFiles already refuses for the
// dependency walk. The guards now refuse on the empty set first; this test
// drives the recipes with WORKFLOWS empty and requires that refusal, naming
// the missing workflows, so a guard that drops its empty check again fails
// here rather than passing a tree CI never read.
func TestWorkflowGuardsRefuseEmptyWorkflowSet(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	targets := []string{"check-ci-tags", "check-ci-env", "check-benchmark-modes", "check-yaml"}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			cmd := exec.Command("make", "--no-print-directory", "WORKFLOWS=", target)
			cmd.Dir = moduleRoot
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("make WORKFLOWS= %s passed over an empty workflow set; a guard that reads nothing must refuse, not pass:\n%s", target, out)
			}
			if !strings.Contains(string(out), "no workflow files matched") {
				t.Errorf("refusal does not name the empty workflow set as the cause:\n%s", out)
			}
		})
	}
	// The workflows that do exist still have to pass: a guard that refuses
	// every set, empty or not, would fail the gate for the wrong reason and
	// hide a real drift behind a broken guard.
	for _, target := range targets {
		t.Run(target+" on the real workflows", func(t *testing.T) {
			cmd := exec.Command("make", "--no-print-directory", target)
			cmd.Dir = moduleRoot
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("make %s refused the tree's real workflows: %v\n%s", target, err, out)
			}
		})
	}
	// Makefile is the file this test reads its recipes from; a missing one is
	// a checkout that cannot run the guards at all, not a pass.
	if _, err := os.Stat(filepath.Join(moduleRoot, "Makefile")); err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
}
