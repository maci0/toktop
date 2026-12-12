// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"golang.org/x/crypto/ssh"
)

// A private key readable by group/other must be refused on POSIX, the rule
// OpenSSH enforces: a world-readable key is a credential every local
// account can take, and loading it silently authenticates with a secret
// that is no longer secret.
func TestLoadSignerRefusesLooseKey(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes only")
	}
	dir := t.TempDir()
	good := filepath.Join(dir, "id_good")
	bad := filepath.Join(dir, "id_bad")
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(block)
	for _, p := range []string{good, bad} {
		if err := os.WriteFile(p, pemBytes, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSigner(good); err != nil {
		t.Skipf("fixture key does not parse: %v", err)
	}
	if _, err := loadSigner(bad); err == nil {
		t.Fatal("world-readable key loaded")
	}
}
