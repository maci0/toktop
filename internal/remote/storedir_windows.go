// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package remote

import "os"

// storeDirPrivate reports whether perm is already owner-only. On Windows
// os.Stat reports ACL-derived modes (0666 by default, deduplicated to the
// read-only bit), so the POSIX perm check never means "private" here and
// the tightening below is a no-op: Go's os.Chmod on Windows manages only
// the inherited read-only flag, and setting 0700 would strip the ACL
// protections inherited from the per-user %AppData% default the store
// directory was created under. The directory is still created by
// MkdirAll with the per-user ACL; privacy on Windows comes from that ACL,
// not from permission bits.
func storeDirPrivate(perm os.FileMode) bool { return true }

// tightenStoreDir is a no-op on Windows for the reason storeDirPrivate
// gives: chmod there cannot tighten an ACL, only clear the read-only bit,
// which would widen rather than narrow access.
func tightenStoreDir(dir string) error { return nil }
