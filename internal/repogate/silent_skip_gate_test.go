// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGateRefusesSilentSkips pins the census in ci.yml's test job: the
// repogate history gates must fail, not skip, when the history they read
// is unreadable or the file they check is missing. A skip there reads as
// coverage in a bare `go test ./...` leg (exit 0, "ok"), the same shape
// the screenshot census refuses. The Makefile gates already refuse a
// shallow clone outright (check-api, check-changelog-covers); the tests
// must refuse an unreadable history the same way instead of skipping on
// it, except in a tree with no git at all (a source export), where there
// is nothing to read and the skip names why.
//
// This test reads the gate sources back so reintroducing a bare Skip on
// an unreadable history or a missing CHANGELOG.md fails here rather
// than passing a leg that checked nothing.
func TestGateRefusesSilentSkips(t *testing.T) {
	for _, f := range []string{"changelog_test.go", "openapi_test.go", "json_report_test.go"} {
		raw, err := os.ReadFile(filepath.Join(moduleRoot, "internal", "repogate", f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		body := string(raw)
		// Built by concatenation so this file does not match its own census.
		banned := []string{
			`t.Skip("CHANGELOG.md not found relative` + ` to test runner")`,
			`t.Skipf("git diff ` + `unavailable")`,
			`t.Skipf("cannot read the history of docs/openapi.yaml:` + ` %v", err)`,
			`t.Skipf("no committed change to docs/openapi.yaml to compare a release against (%q)", ` + `changed)`,
		}
		for _, b := range banned {
			if strings.Contains(body, b) {
				t.Errorf("%s still skips on %s; an unreadable history or a missing file must fail the gate, not read as coverage", f, b)
			}
		}
	}
	// The refusal must name the cause and the fix, like the Makefile gates.
	for f, want := range map[string]string{
		"changelog_test.go":   "cannot be judged (shallow=",
		"openapi_test.go":     "cannot be dated against a release (shallow=",
		"json_report_test.go": "shallow checkout:",
	} {
		raw, err := os.ReadFile(filepath.Join(moduleRoot, "internal", "repogate", f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s no longer refuses an unreadable history naming %q; a bare skip would pass a leg that compared nothing", f, want)
		}
	}
}
