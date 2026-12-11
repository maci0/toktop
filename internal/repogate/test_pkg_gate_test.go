// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os/exec"
	"strings"
	"testing"
)

// TestTestPkgRefusesUnmatchedSubtestPattern pins the single-test loop's
// empty-pass refusal for a pattern carrying a `/`. `go test -run A/B`
// exits 0 with "[no tests to run]" when A names no top-level test, so a
// mistyped subtest pattern read as ok over nothing asserted, while the
// plain-pattern half of the same check refused it. test-pkg now lists
// RUN_TO_CHECK (the part before the `/`) and refuses an empty match
// naming the pattern; the subtest half itself stays go test's to report.
func TestTestPkgRefusesUnmatchedSubtestPattern(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}

	bad := exec.Command("make", "--no-print-directory", "test-pkg", "PKG=./internal/ui", "RUN=TestToktopRepogateNoSuchTest/Sub", "RACE=0")
	bad.Dir = moduleRoot
	out, err := bad.CombinedOutput()
	if err == nil {
		t.Fatalf("make test-pkg passed a subtest pattern whose top level matches nothing; go test reports ok over no tests run:\n%s", out)
	}
	if !strings.Contains(string(out), "no test in ./internal/ui matches RUN=TestToktopRepogateNoSuchTest/Sub") {
		t.Errorf("refusal does not name the unmatched pattern as the cause:\n%s", out)
	}

	good := exec.Command("make", "--no-print-directory", "test-pkg", "PKG=./internal/ui", "RUN=TestStaticFrameRenders", "RACE=0")
	good.Dir = moduleRoot
	out, err = good.CombinedOutput()
	if err != nil {
		t.Fatalf("make test-pkg refused a pattern that does match: %v\n%s", err, out)
	}
}
