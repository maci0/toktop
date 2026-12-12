// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import "testing"

// A relative home ($HOME, or $USERPROFILE which os.UserHomeDir reads on
// Windows) is the case HomeDir, homeDir and defaultKnownHostsPath refuse:
// joining it would place the named key or transcript root under the working
// directory, where a missing store reads as idle and a present one is
// another project's. ExpandHome must agree: a tilde path names nothing in
// the same environment a home-joined path names nothing, rather than
// quietly following the cwd.
func TestExpandHomeRefusesRelativeHome(t *testing.T) {
	t.Setenv("HOME", "relhome")
	t.Setenv("USERPROFILE", "relhome")
	for _, in := range []string{"~", "~/keys/gpu", `~\keys\gpu`} {
		if got := ExpandHome(in); got != in {
			t.Errorf("ExpandHome(%q) = %q under a relative home, want unchanged %q", in, got, in)
		}
	}
}
