// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScreenshotGateRefusesSilentSkips pins the census in ci.yml's
// screenshot step. That step is the only CI run of the TestScreenshot*
// tests, and the steps above it build the pinned scripts env, so a skip
// there is a missing prerequisite (no interpreter with pyte, no monospace
// font) rather than coverage: the bare `go test -v` line read ok over
// every render test skipped and named none of them. The step now prints
// the test output, requires each render test to pass exactly once, fails
// on any TestScreenshot skip other than the no-CJK-fallback case, and
// surfaces that one skip as a warning annotation instead of reading it
// as a pass. This test reads the step back so dropping the census again
// fails here rather than passing a leg that rendered nothing.
func TestScreenshotGateRefusesSilentSkips(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("read ci.yml: %v", err)
	}
	body := string(raw)
	for _, want := range []string{
		"run the screenshot gate (linux only)",
		"-count=1 -v -run 'TestScreenshot'",
		"did not pass exactly once",
		"a TestScreenshot test other than the",
		"::warning::TestScreenshotFallsBackPerCharacter skipped",
		"TestScreenshotColourMapping",
		"TestScreenshotMeasuresRowsInDisplayColumns",
		"TestScreenshotHonorsAnExplicitColumnCount",
		"TestScreenshotRefusesUnboundedGeometry",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ci.yml's screenshot step no longer carries %q; a skipped render test would read as coverage again", want)
		}
	}
	// The no-fallback-face case is the one skip the census warns about
	// rather than fails on; it must stay the only one.
	if strings.Contains(body, "::warning::TestScreenshotColour") {
		t.Error("ci.yml warns-and-passes a skip other than the no-fallback-face case; a missing prerequisite would read as coverage")
	}
}
