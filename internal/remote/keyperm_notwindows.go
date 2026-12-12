// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build !windows

package remote

import (
	"fmt"
	"os"
	"path/filepath"
)

// privateKeyMode refuses a key file any bit wider than owner-only, the
// rule OpenSSH enforces: a group- or world-readable private key is a
// credential every local account can take, and loading it silently
// authenticates with a secret that is already shared.
func privateKeyMode(path string, fi os.FileInfo) error {
	if fi.Mode().Perm()&^0o600 != 0 {
		return fmt.Errorf("%s: permissions %#o are too open; chmod 600 it", filepath.Base(path), fi.Mode().Perm())
	}
	return nil
}
