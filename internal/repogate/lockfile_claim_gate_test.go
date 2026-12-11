// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The rename-claim in internal/lockfile must flush its new name before
// acting on it, exactly as the store writes and the self-update install
// flush theirs: unflushed, a crash between the claim rename and the
// remove/put-back can resurrect the lock path beside the claim name, so
// a release reads as never having happened and the next caller waits
// out a lock no holder owns. This pins the SyncDir call in claimAside
// so the leg cannot silently stop being flushed.
func TestLockfileClaimRenameIsFlushed(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(moduleRoot, "internal", "lockfile", "unlink.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	start := strings.Index(src, "func claimAside(")
	if start < 0 {
		t.Fatal("claimAside not found in internal/lockfile/unlink.go")
	}
	body := src[start:]
	end := strings.Index(body, "\n}\n")
	if end < 0 {
		t.Fatal("claimAside body not terminated")
	}
	body = body[:end]
	if !strings.Contains(body, "core.SyncDir(filepath.Dir(path))") {
		t.Errorf("claimAside does not flush its rename through core.SyncDir; a crash can resurrect the lock beside its claim")
	}
	if !strings.Contains(body, "os.Rename(path, aside)") {
		t.Errorf("claimAside no longer renames path aside; the claim this gate pins is gone")
	}
}
