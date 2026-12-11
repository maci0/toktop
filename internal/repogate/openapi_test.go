// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var openAPIVersionRe = regexp.MustCompile(`(?m)^\s{2}version:\s*"?([^"\s]+)"?\s*$`)

// TestOpenAPIVersionNamesTheReleaseItDescribes holds the OpenAPI document's
// `info.version` to the release its content shipped in.
//
// A client generator reads that field to decide whether its generated code
// still matches the server, so it has to move when the feed does. Nothing else
// in the tree watches it: internal/ingest/openapi_test.go holds the document
// to the handlers, and make check-changelog-covers holds the file to a
// changelog entry, but a changelog entry for a changed feed is compatible with
// a version that stood still, and the document said 0.1.0 through a string of
// changes to the answers, the headers and the event caps.
//
// The rule reads the file's last committed change and the release dates in
// CHANGELOG.md. The release that shipped that change is the newest section
// dated on or after it; where the change is not in a release yet, the newest
// section is the floor, so unreleased work is held to the version it will ship
// as. A version above the newest section is refused too, since it names a
// release no one has cut.
func TestOpenAPIVersionNamesTheReleaseItDescribes(t *testing.T) {
	path := filepath.Join(moduleRoot, "docs", "openapi.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read docs/openapi.yaml: %v", err)
	}
	m := openAPIVersionRe.FindSubmatch(raw)
	if m == nil {
		t.Fatal("docs/openapi.yaml has no info.version line to read")
	}
	docVersion, ok := parseSemver(string(m[1]))
	if !ok {
		t.Fatalf("docs/openapi.yaml info.version is %q, which is not a version", m[1])
	}

	releases := changelogReleases(t)
	if len(releases) == 0 {
		// No dated section in a real changelog is a broken gate input, not
		// coverage: an undated heading would empty this list and skip both
		// OpenAPI version tests while the documents stood still. Only a tree
		// with no CHANGELOG.md at all cannot be read this way — but
		// changelogReleases already fails on a missing file, so an empty
		// list here means every section is undated and must fail, matching
		// TestChangelogIntegrity's refusal of the same shape.
		t.Fatalf("CHANGELOG.md carries no dated release section to compare against; date the newest release section (## [x.y.z] - YYYY-MM-DD) so info.version can be held to it")
	}
	newest := releases[0].version

	// A shallow clone holds exactly one commit, so `git log` for the file
	// answers with HEAD's date whatever the file's real last change was:
	// the comparison below would date the document by the checkout, not
	// by the change it names, and pass a version that stood still through
	// real edits for that reason. The Makefile gates refuse a shallow
	// clone outright for the same reason; refuse it here too rather than
	// dating by HEAD.
	if isShallowRepository(t) {
		t.Fatalf("shallow checkout: the last change to docs/openapi.yaml cannot be dated against a release from a one-commit history; unshallow the clone (git fetch --unshallow --tags) rather than skipping the comparison here")
	}

	out, err := exec.Command("git", "-C", moduleRoot, "log", "-1", "--format=%cI", "--", "docs/openapi.yaml").Output()
	if err != nil {
		// An unreadable history in a checkout that has one must fail, not
		// skip: dating the document is the check, and a skip here passes a
		// version that stood still through real edits. Only a tree with no
		// git at all (a source export) has nothing to read and keeps its skip.
		if exec.Command("git", "-C", moduleRoot, "rev-parse", "--git-dir").Run() == nil {
			t.Fatalf("cannot read the history of docs/openapi.yaml (%v), so its last change cannot be dated against a release (shallow=%v); unshallow the clone (git fetch --unshallow --tags) rather than skipping the comparison here", err, isShallowRepository(t))
		}
		t.Skipf("no git checkout: cannot read the history of docs/openapi.yaml: %v", err)
	}
	changed := strings.TrimSpace(string(out))
	if len(changed) < 10 {
		if exec.Command("git", "-C", moduleRoot, "rev-parse", "--git-dir").Run() == nil {
			// A shallow clone's HEAD is the file's only commit locally, so
			// log answers with HEAD's date whatever the file's real last
			// change was: the comparison would date the document by the
			// checkout, not by the change it names, and pass a version
			// that stood still through real edits for that reason. The
			// same holds for any empty answer inside a real checkout.
			t.Fatalf("no committed change to docs/openapi.yaml is reachable (%q), so the document cannot be dated against a release (shallow=%v); unshallow the clone (git fetch --unshallow --tags)", changed, isShallowRepository(t))
		}
		t.Skipf("no git checkout: no committed change to docs/openapi.yaml to compare a release against (%q)", changed)
	}
	changed = changed[:10]

	floor := newest
	shipped := false
	for _, r := range releases {
		if r.date >= changed {
			floor = r.version
			shipped = true
			break
		}
	}

	if docVersion.less(floor) {
		if shipped {
			t.Errorf("docs/openapi.yaml info.version is %s; the file last changed on %s, which %s shipped",
				docVersion, changed, floor)
		} else {
			t.Errorf("docs/openapi.yaml info.version is %s; the file last changed on %s, after %s was cut",
				docVersion, changed, newest)
		}
		t.Errorf("  a client generator pins that field, so it has to name the release the served feed is documented as")
		t.Errorf("  set it to the version this change ships as (currently at least %s)", floor)
	}
	if floor.less(docVersion) && newest.less(docVersion) {
		t.Errorf("docs/openapi.yaml info.version is %s, above the newest CHANGELOG.md release (%s)", docVersion, newest)
		t.Errorf("  it has to name a release that exists; a version nothing has been cut under describes nothing")
	}
}

// TestOpenAPISiteVersionNamesTheReleaseItDescribes holds the site Worker's
// document to the same rule above: info.version is the release the document
// describes, not a counter of edits. The site spec shipped in 0.28.0 as
// version "1" and still said "1" after a later commit added the captures'
// 410 answer and the If-Modified-Since pair, so a generated client pinning
// that field could not tell the two documents apart.
func TestOpenAPISiteVersionNamesTheReleaseItDescribes(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "docs", "openapi-site.yaml"))
	if err != nil {
		t.Fatalf("read docs/openapi-site.yaml: %v", err)
	}
	m := openAPIVersionRe.FindSubmatch(raw)
	if m == nil {
		t.Fatal("docs/openapi-site.yaml has no info.version line to read")
	}
	docVersion, ok := parseSemver(string(m[1]))
	if !ok {
		t.Fatalf("docs/openapi-site.yaml info.version is %q, which is not a version", m[1])
	}
	releases := changelogReleases(t)
	if len(releases) == 0 {
		t.Fatalf("CHANGELOG.md carries no dated release section to compare against; date the newest release section (## [x.y.z] - YYYY-MM-DD) so info.version can be held to it")
	}
	newest := releases[0].version
	if docVersion.less(newest) {
		t.Errorf("docs/openapi-site.yaml info.version is %s, below the newest CHANGELOG.md release (%s)", docVersion, newest)
		t.Errorf("  a client generator pins that field, so it has to name the release the served Worker surface is documented as")
	}
	if newest.less(docVersion) {
		t.Errorf("docs/openapi-site.yaml info.version is %s, above the newest CHANGELOG.md release (%s)", docVersion, newest)
		t.Errorf("  it has to name a release that exists; a version nothing has been cut under describes nothing")
	}
}
