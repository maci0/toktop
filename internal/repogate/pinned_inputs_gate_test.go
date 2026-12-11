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

// TestReleaseRefusesPinnedInputsFromCommandLine pins the release path's
// refusal of a pinned build input spelled on the make command line. The
// Makefile clears GOFLAGS, GOEXPERIMENT, GODEBUG, GOTOOLCHAIN and the rest
// of the pinned set for ambient shell values, but a command-line assignment
// (`make release GOEXPERIMENT=loopvar`) overrides the Makefile's assignment
// and reaches the go command, while buildinfo goes on recording the pinned
// values — so the published bytes would match no recorded build (measured:
// GOEXPERIMENT=loopvar changes the sha256 of `make build` outright, with
// `-buildid=` still suppressing the linker's own stamp). test-dist is the
// one build every release asset is reached through, so it refuses before a
// single artifact is written; `make build` keeps accepting the spelling,
// because a debugging loop may legitimately want it and no figure or
// shipped byte rides on that run.
func TestReleaseRefusesPinnedInputsFromCommandLine(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	// The refusal is driven through the real recipe, with the command-line
	// spelling the Makefile comment names. GOEXPERIMENT is the measured
	// case: it changes the emitted bytes, unlike a spelling the go command
	// happens to ignore.
	refuse := exec.Command("make", "--no-print-directory", "test-dist", "VERSION=repogate-probe", "GOEXPERIMENT=loopvar")
	refuse.Dir = moduleRoot
	out, err := refuse.CombinedOutput()
	if err == nil {
		t.Fatalf("make test-dist GOEXPERIMENT=loopvar passed; a pinned input on the command line reaches the compiler while buildinfo records the pin:\n%s", out)
	}
	if !strings.Contains(string(out), "pinned build inputs spelled on the make command line") || !strings.Contains(string(out), "GOEXPERIMENT") {
		t.Errorf("refusal does not name the command-line spelling and the input as the cause:\n%s", out)
	}
	// A bare invocation still builds: the guard must not refuse the pinned
	// build it exists to protect. test-dist is the full cross-build, so one
	// platform through PLATFORMS keeps this test inside the loop budget
	// while running the same recipe and flags.
	build := exec.Command("make", "--no-print-directory", "test-dist", "VERSION=repogate-probe", "PLATFORMS=linux/amd64")
	build.Dir = moduleRoot
	out, err = build.CombinedOutput()
	if err != nil {
		t.Fatalf("make test-dist refused the pinned build: %v\n%s", err, out)
	}
	// Makefile is the file this test drives; a missing one is a checkout
	// that cannot run the gate at all, not a pass.
	if _, err := os.Stat(filepath.Join(moduleRoot, "Makefile")); err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
}
