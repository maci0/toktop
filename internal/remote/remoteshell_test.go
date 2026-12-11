// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The three scripts this package sends over ssh run in a peer's login
// shell, on a host toktop does not choose: a Linux box (glibc or musl,
// GNU or BusyBox userland), a macOS box whose /bin/sh is bash 3.2 in POSIX
// mode, or a container whose shell is ash. `make check-shell` analyzes the
// completion scripts `toktop completion` prints and `check-workflow-shell`
// the workflows' run: blocks; neither reads these, and they carried no
// analyzer at all until this test. A bashism here does not fail loudly: it
// fails only on the peer whose shell refuses it, and the poll that called
// it reports zero vitals with no error naming the script.
//
// shellcheck in POSIX-sh mode is the analyzer (`-s sh` rejects a construct
// only POSIX sh cannot parse, rather than warning about one it can), and
// `sh -n` is the parse the fleet's shells share. Both are looked up rather
// than assumed: a host with neither (a Windows dev machine) skips, the way
// internal/repogate's workflow gate skips its `bash -n`. The Linux CI leg
// carries both, so the gate runs where the matrix does.
func TestRemoteScriptsArePOSIXShell(t *testing.T) {
	scripts := map[string]string{
		"vitals":    vitalsScript(),
		"procscan":  procScanScript(),
		"nettcp":    netTCPScript,
		"nettcpalt": netTCPScriptFor("/proc/net/tcp", "/proc/net/tcp6"),
	}
	shellcheck, scErr := exec.LookPath("shellcheck")
	sh, shErr := exec.LookPath("sh")
	if scErr != nil && shErr != nil {
		t.Skipf("shellcheck and sh unavailable: %v; %v", scErr, shErr)
	}
	dir := t.TempDir()
	for name, script := range scripts {
		path := filepath.Join(dir, name+".sh")
		if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
			t.Fatalf("%s: write script: %v", name, err)
		}
		if shErr == nil {
			if out, err := exec.Command(sh, "-n", path).CombinedOutput(); err != nil {
				t.Errorf("%s: %s -n rejects it: %v\n%s", name, sh, err, out)
			}
		}
		if scErr == nil {
			if out, err := exec.Command(shellcheck, "-s", "sh", path).CombinedOutput(); err != nil {
				t.Errorf("%s: shellcheck -s sh rejects it: %v\n%s\nscript:\n%s", name, err, out, script)
			}
		}
	}
}
