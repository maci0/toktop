// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows

package remote

import "os"

// storeDirPrivate reports whether perm is already owner-only, the POSIX
// reading ensureStoreDir tightens toward.
func storeDirPrivate(perm os.FileMode) bool { return perm&^0o700 == 0 }

// tightenStoreDir chmods the store directory to owner-only. POSIX chmod
// sets the permission bits MkdirAll left on a pre-existing directory.
func tightenStoreDir(dir string) error { return os.Chmod(dir, 0o700) }
