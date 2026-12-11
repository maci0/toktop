// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The backups a pin write leaves beside the store sit in the same
// failure domain: a config reset, a cleanup sweep or a lost disk takes the
// store and its copies together, and the next connect re-trusts on first
// contact. The first-use stderr line is the one moment the operator is
// looking at the pin, so it has to name those copies. Both of them, not only
// the backup: a restore reads the freshest copy that parses
// (copiesByRecency), so a moment when the displaced copy is the only one
// holding a pin is a moment an instruction naming only the backup sends the
// operator out of the directory with the older file. An accepted pin and a
// refused changed key name nothing: there is no new backup to copy out, and
// naming one there would send the operator to copy a store toktop just
// refused to trust.
func TestTOFUPinNamesItsBackupOnFirstUse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "known_hosts")
	old := knownHostsPath
	defer func() { knownHostsPath = old }()
	knownHostsPath = func() string { return path }
	captureAudit(t)
	oldStderr := os.Stderr
	defer func() { os.Stderr = oldStderr }()

	run := func(fn func() error) (string, error) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		os.Stderr = w
		out := make(chan string, 1)
		go func() {
			b, rerr := io.ReadAll(r)
			if rerr != nil {
				out <- ""
				return
			}
			out <- string(b)
		}()
		fnErr := fn()
		w.Close()
		os.Stderr = oldStderr
		s := <-out
		r.Close()
		return s, fnErr
	}
	cb, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	key := fakePublicKey("pin-backup")
	stderr, err := run(func() error { return cb("h:22", nil, key) })
	if err != nil {
		t.Fatalf("first contact rejected: %v", err)
	}
	if !strings.Contains(stderr, backupPath(path)) {
		t.Errorf("first-use line does not name the backup beside the store: %q", stderr)
	}
	if !strings.Contains(stderr, displacedPath(path)) {
		t.Errorf("first-use line does not name the displaced copy beside the store, which a restore reads when it is the freshest copy that parses: %q", stderr)
	}
	if !strings.Contains(stderr, "copy them out") {
		t.Errorf("first-use line does not say the copy shares the store's failure domain: %q", stderr)
	}
	if _, err := os.Stat(backupPath(path)); err != nil {
		t.Fatalf("pin left no backup to copy out: %v", err)
	}

	// A remembered key is not a new pin, so it names no backup.
	cb2, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err = run(func() error { return cb2("h:22", nil, key) })
	if err != nil {
		t.Fatalf("remembered key rejected: %v", err)
	}
	if strings.Contains(stderr, backupPath(path)) {
		t.Errorf("a remembered key named the backup as if a new pin had landed: %q", stderr)
	}

	// A changed key is refused, and the refusal names no backup: the copy
	// still holds the old pin, and sending the operator to restore it would
	// have them put back the key toktop just refused.
	cb3, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err = run(func() error { return cb3("h:22", nil, fakePublicKey("pin-backup-other")) })
	if err == nil {
		t.Fatal("changed key accepted")
	}
	if strings.Contains(stderr, backupPath(path)) {
		t.Errorf("a refused key named the backup to copy out: %q", stderr)
	}
	if !strings.Contains(fmt.Sprint(err), "changed") {
		t.Errorf("changed-key refusal lost its shape: %v", err)
	}
}
