// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build windows

package remote

import "os"

// privateKeyMode is a no-op on Windows: os.Stat reports ACL-derived modes,
// so a perm check there never means "too open" and privacy comes from the
// per-user ACL, as with the known-hosts store directory.
func privateKeyMode(path string, fi os.FileInfo) error { return nil }
