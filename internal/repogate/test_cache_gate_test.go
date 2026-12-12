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

// TestGateRunsRefuseCachedVerdicts pins the gate lines to -count=1. The go
// command caches a test result keyed on the test binary and flags, not on
// the files tests read outside it: scripts/screenshot.py and the packages
// in the scripts env, zsh and fish, git history, and the checkout's own
// files (CHANGELOG.md, docs/openapi.yaml, the Makefile recipes the gate
// tests drive). A second run answered "(cached)" without executing any of
// it, so an edit to one of those inputs passed `make test`, `make ci` and
// the CI test legs from cache while the run rendered, parsed and diffed
// nothing. check-test-flags refuses a Makefile gate line without -count=1
// and check-ci-tags refuses a workflow one; this test drives both guards
// over a stripped copy so dropping the flag again fails here, and requires
// the real tree to pass them (a guard that refuses every tree would fail
// the gate for the wrong reason and hide the drift behind a broken guard).
func TestGateRunsRefuseCachedVerdicts(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	for _, pin := range []string{
		filepath.Join(moduleRoot, "go.mod"),
		filepath.Join(moduleRoot, ".tool-versions"),
		filepath.Join(moduleRoot, ".bun-version"),
		filepath.Join(moduleRoot, ".python-version"),
	} {
		if _, err := os.Stat(pin); err != nil {
			t.Skipf("pin file %s unavailable: %v", pin, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}

	scratch := t.TempDir()
	stripped := strings.Replace(string(raw), "-shuffle=on -count=1 ./...", "-shuffle=on ./...", 1)
	if stripped == string(raw) {
		t.Fatal("Makefile carries no -count=1 gate line to strip; the cache refusal this test pins is gone")
	}
	if err := os.WriteFile(filepath.Join(scratch, "Makefile"), []byte(stripped), 0o644); err != nil {
		t.Fatalf("write stripped Makefile: %v", err)
	}
	for _, name := range []string{"go.mod", ".tool-versions", ".bun-version", ".python-version"} {
		body, err := os.ReadFile(filepath.Join(moduleRoot, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(scratch, name), body, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	cmd := exec.Command("make", "--no-print-directory", "check-test-flags")
	cmd.Dir = scratch
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("check-test-flags passed a gate line stripped of -count=1; a cached verdict would read as a run:\n%s", out)
	}
	if !strings.Contains(string(out), "-count=1") {
		t.Errorf("refusal does not name -count=1 as the cause:\n%s", out)
	}

	// The workflow half: a go test line spelled out in a workflow without
	// -count=1 reads the same cached verdict on that leg.
	workflows := filepath.Join(t.TempDir(), "ci.yml")
	if err := os.WriteFile(workflows, []byte("jobs:\n  test:\n    steps:\n      - run: go test -mod=readonly -tags timetzdata -race -shuffle=on ./...\n"), 0o644); err != nil {
		t.Fatalf("write fixture workflow: %v", err)
	}
	cmd = exec.Command("make", "--no-print-directory", "WORKFLOWS="+filepath.ToSlash(workflows), "check-ci-tags")
	cmd.Dir = moduleRoot
	out, err = cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("check-ci-tags passed a workflow go test line without -count=1; a cached verdict would read as a run on that leg:\n%s", out)
	}
	if !strings.Contains(string(out), "-count=1") {
		t.Errorf("refusal does not name -count=1 as the cause:\n%s", out)
	}

	for _, target := range []string{"check-test-flags", "check-ci-tags"} {
		cmd = exec.Command("make", "--no-print-directory", target)
		cmd.Dir = moduleRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("make %s refused the real tree: %v\n%s", target, err, out)
		}
	}
}
