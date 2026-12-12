// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLinuxOnlyInventoryNamesEverySkippedStep pins the census in ci.yml's
// test job: on the macOS and Windows legs every linux-only step is skipped,
// visible as a skipped step in the UI but printing nothing on its own, so
// the one notice that names them all is the only place a log reader can
// tell what this leg's pass does not include. A step added with
// `if: runner.os == 'Linux'` and not named there reads as coverage on
// legs that never ran it -- the same silent-skip shape the screenshot
// census and TestGateRefusesSilentSkips refuse. This test counts the
// linux-only steps in the file and requires the notice to carry one
// identifying token per step, so adding a step without naming it fails
// here rather than on the next log read.
func TestLinuxOnlyInventoryNamesEverySkippedStep(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read ci.yml: %v", err)
	}
	body := string(raw)
	lines := strings.Split(body, "\n")

	// One identifying token per linux-only step in the test job, in file
	// order. The notice names make targets by their target name and the
	// two steps that are not a bare target by the work they wrap.
	tokens := []string{
		"gofmt -s",
		"go mod tidy -diff",
		"check-ci-tags",
		"check-test-flags",
		"check-benchmark-modes",
		"check-ci-env",
		"check-ci-platforms",
		"check-install-prefix",
		"check-install-set",
		"check-orphan-tags",
		"check-help-docs",
		"check-site-records",
		"check-site-rollback-states",
		"check-site-tools",
		"check-durable-markers",
		"check-changelog-structure",
		"check-changelog-covers",
		"check-silent-skips",
		"analyze-the-completion-scripts",
		"check-workflow-shell",
		"govulncheck",
		"screenshot gate",
		"test-asan",
	}
	linuxSteps := 0
	for _, line := range lines {
		if strings.Contains(line, "if: runner.os == 'Linux'") {
			linuxSteps++
		}
	}
	// The screenshot gate is three linux-only steps (uv pins, scripts-env,
	// the run) named as one gate in the notice.
	wantSteps := len(tokens) + 2
	if linuxSteps != wantSteps {
		t.Fatalf("ci.yml's test job carries %d linux-only steps, want %d (the token list below plus the screenshot gate's three); a step was added or removed without updating the inventory this test pins", linuxSteps, wantSteps)
	}
	notice := ""
	for _, line := range lines {
		if strings.Contains(line, "every linux-only step is skipped on this") ||
			strings.HasPrefix(strings.TrimSpace(line), `echo "  `) {
			notice += line + "\n"
		}
	}
	if notice == "" {
		t.Fatal("ci.yml's test job carries no linux-only inventory notice; a skipped step there names nothing in the log")
	}
	for _, tok := range tokens {
		if !strings.Contains(notice, tok) {
			t.Errorf("the linux-only inventory does not name %q; that step's skip reads as coverage on the macOS and Windows legs", tok)
		}
	}
	// The pass side of the census: the allocation budgets run on every
	// leg (no `if:`), so the notice must count them in, not leave a
	// reader to guess whether this leg's pass includes them.
	if !strings.Contains(notice, "allocation budgets") {
		t.Error("the linux-only inventory does not say the allocation budgets run on this leg; a reader cannot tell whether this leg's pass includes them")
	}
}

// TestLongStepsPrintWallClock pins the timers on ci.yml's long steps. The
// test job's test steps already print their wall-clock seconds; the
// staticcheck and vet halves, the completion-script analysis, and the
// site, scripts, repro and build jobs' work steps printed nothing, so a
// step that grew had no kept start/end to be compared against and the
// gate could not say which step the chain that ends last spent its time
// in. Each wrapped step reads `start` before its command and prints
// `wall-clock: Ns (exit rc)` after, exiting with the command's own status
// so the timer never becomes the verdict. This test reads the workflow
// back so dropping a timer (or a step's work) fails here rather than
// silently returning the gate to recording nothing.
func TestLongStepsPrintWallClock(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read ci.yml: %v", err)
	}
	body := string(raw)
	for _, want := range []string{
		// Test job: the analysis halves and the shell analysis the
		// inventory notice names beside the test steps.
		"step 'staticcheck' wall-clock",
		"step 'staticcheck (sqlite)' wall-clock",
		"step 'vet' wall-clock",
		"step 'vet (sqlite)' wall-clock",
		"step 'analyze the completion scripts (check-shell)' wall-clock",
		"step 'test' wall-clock",
		"step 'test (sqlite build)' wall-clock",
		"step 'allocation budgets' wall-clock",
		"step 'test (address sanitizer)' wall-clock",
		// Site job: every step that calls make.
		"step 'check-wrangler-doc' wall-clock",
		"step 'site-lint' wall-clock",
		"step 'site-check' wall-clock",
		// Scripts job.
		"step 'check-yaml' wall-clock",
		"step 'scripts-check' wall-clock",
		// Repro job.
		"step 'repro-check-pair' wall-clock",
		// Build job: one line per command, keyed by platform so a
		// regressed leg is identifiable in the kept log.
		"step 'vet' wall-clock",
		"step 'vet (sqlite)' wall-clock",
		"step 'staticcheck' wall-clock",
		"step 'staticcheck (sqlite)' wall-clock",
		"step 'compile (no-driver half)' wall-clock",
		"step 'compile (sqlite)' wall-clock",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ci.yml no longer carries %q; a long step there records no wall-clock, so a growth in it has nothing to be compared against", want)
		}
	}
	// The site job's bare `make` lines became named steps so the timers
	// have a step to name; the old unnamed spellings must not return,
	// or the timer name and the step that ran drift apart.
	for _, banned := range []string{"- run: make site-lint", "- run: make site-check", "- run: make check-wrangler-doc", "- run: make repro-check-pair"} {
		if strings.Contains(body, banned) {
			t.Errorf("ci.yml's site/repro job carries the unnamed %q again; the named, timed step it replaced recorded which step the time was spent in", banned)
		}
	}
}
