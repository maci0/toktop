// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorkflowJobsAreBounded pins the per-job hardening every job in both
// workflows now carries: a timeout-minutes bound, so a hung step cannot
// hold a runner for the six-hour platform default, and
// persist-credentials: false on every checkout, so the job token is not
// left in the git config for a later step (a `go run` tool fetch, a make
// recipe) to read. Both are present today and enforced nowhere: a job
// added beside the existing ones, or a checkout added without the flag,
// merged green and ran unbounded with a credential on disk. The top-level
// permissions: block is the other half: ci.yml grants contents: read and
// release.yml grants nothing at workflow level (the publish job names
// contents: write itself), so a new job starts from the read-only default
// rather than inheriting a write token — a file that loses its top-level
// block silently widens every job in it to the platform default.
func TestWorkflowJobsAreBounded(t *testing.T) {
	persistOff := 0
	for _, path := range workflowFiles(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		text := string(raw)
		name := filepath.Base(path)

		if !strings.Contains(text, "\npermissions:") {
			t.Errorf("%s has no top-level permissions: block; every job in it runs with the platform-default token instead of the least privilege the file names", name)
		}

		// One timeout per job: the workflows carry as many timeout-minutes
		// lines as jobs, and a job that lost its bound is the one line
		// short. Jobs are counted by their two-space keys under jobs:.
		inJobs := false
		jobs := 0
		for _, line := range strings.Split(text, "\n") {
			if line == "jobs:" {
				inJobs = true
				continue
			}
			if inJobs && len(line) > 0 && line[0] != ' ' && line[0] != '#' {
				inJobs = false
			}
			if inJobs && strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") && strings.HasSuffix(strings.TrimSpace(line), ":") {
				jobs++
			}
		}
		timeouts := strings.Count(text, "timeout-minutes:")
		if jobs == 0 {
			t.Fatalf("%s parsed to no jobs; the parser no longer understands the file", name)
		}
		if timeouts != jobs {
			t.Errorf("%s carries %d timeout-minutes lines for %d jobs; a job without one runs to the six-hour platform default, where a hung step holds its runner and its concurrency slot", name, timeouts, jobs)
		}

		checkouts := strings.Count(text, "actions/checkout@")
		off := strings.Count(text, "persist-credentials: false")
		if off != checkouts {
			t.Errorf("%s carries %d persist-credentials: false lines for %d checkouts; a checkout without it leaves the job token in the git config for every later step in the job to read", name, off, checkouts)
		}
		persistOff += off
	}
	if persistOff == 0 {
		t.Fatal("no checkout carried persist-credentials: false; the parser no longer understands the workflows")
	}
}
