// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/text/unicode/norm"
)

// A host dialed decomposed pins under its NFC spelling: the key is folded
// NFC, and every other reader of the store splits the line on bytes, so an
// NFD host field would name a host no reader was handed.
func TestTOFUPinsHostInNFCSpelling(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	old := knownHostsPath
	defer func() { knownHostsPath = old }()
	knownHostsPath = func() string { return path }
	cb, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	nfd := "café.example:22"
	if err := cb(nfd, nil, testHostKeyPub(t)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line, _, _ := strings.Cut(string(b), "\n")
	host, _, _ := strings.Cut(line, " ")
	if host != norm.NFC.String(nfd) || host == nfd {
		t.Errorf("pinned host field = %q, want NFC %q", host, norm.NFC.String(nfd))
	}
	store, err := readKnownHosts(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store[foldHost("café.example:22")]; !ok {
		t.Errorf("pin does not read back under composed host: %q", string(b))
	}
	_ = ssh.MarshalAuthorizedKey
}
