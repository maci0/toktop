// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `make install` must install the binary `make build` wrote and must be able
// to replace it on Windows. Two platform breaks hid in that recipe:
//
//   - It copied `$(BINARY)` ("toktop") while `build` writes `$(HOST_BINARY)`
//     ("toktop.exe" on Windows), so the install named a file that does not
//     exist on a claimed platform.
//   - It renamed the staging file straight over the installed name. On
//     Windows a rename cannot replace a running (or scanner-held) image, so
//     the rename fails exactly when the operator reinstalls over a live
//     dashboard — the same failure internal/selfupdate/installDisplacing
//     exists to avoid with its two-rename `.old` dance.
//
// The recipe is text, so this pins the lines that carry those two rules: the
// copy source is HOST_BINARY, and the Windows branch displaces to `.old`
// before the rename-in and restores it on failure. The POSIX rename is the
// last mv in the branch and needs no displacement ancestor.
func TestInstallRecipeNamesHostBinaryAndDisplacesOnWindows(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	mk := string(raw)

	// The copy source is the built host binary, not the bare BINARY name:
	// with OS=Windows_NT, `make -n install` must stage toktop.exe.
	if !strings.Contains(mk, "install -m 0755 $(HOST_BINARY) ") {
		t.Errorf("install recipe does not copy $(HOST_BINARY); on Windows it would name the unbuilt bare name")
	}

	// The Windows branch: clear a stale .old, displace the installed image,
	// rename the staging file in, restore on failure — in that order.
	sequence := []string{
		`rm -f "$$dest.old"`,
		`mv -f "$$dest" "$$dest.old"`,
		`mv -f "$$tmp" "$$dest"`,
		`mv -f "$$dest.old" "$$dest"`,
	}
	prev := -1
	for _, want := range sequence {
		at := strings.Index(mk, want)
		if at < 0 {
			t.Fatalf("install recipe is missing %q", want)
		}
		if at < prev {
			t.Errorf("install recipe spells %q out of order: the Windows displace must clear, displace, rename in, then restore", want)
		}
		prev = at
	}

	// Uninstall clears both the installed name and the displaced copy a
	// Windows install leaves behind.
	if !strings.Contains(mk, `$(INSTALL_NAME).old`) {
		t.Errorf("uninstall recipe does not remove the displaced $(INSTALL_NAME).old a Windows install leaves")
	}
}
