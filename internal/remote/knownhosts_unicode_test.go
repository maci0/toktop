// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
}

// A hostname carrying a Unicode space at an edge must be refused
// outright: the store reader TrimSpaces each line with the Unicode set,
// so a leading U+00A0 would pin and then read back under a different
// key than the lookup computes — re-pinning on every contact, rotated
// key included, instead of mismatching. The guard therefore rejects
// every Unicode whitespace rune, not only the ASCII four.
func TestTOFURefusesHostnameWithUnicodeWhitespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	old := knownHostsPath
	defer func() { knownHostsPath = old }()
	knownHostsPath = func() string { return path }
	cb, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{
		"\u00a0box.example:22", // leading NO-BREAK SPACE
		"box\u00a0.example:22", // interior NO-BREAK SPACE
		"box.example:22\u2028", // trailing LINE SEPARATOR
		"box\texample:22",      // ASCII tab, refused as before
		"box\n.example:22",     // newline, refused as before
		"box\x00.example:22",   // NUL, refused as before
	} {
		if err := cb(host, nil, testHostKeyPub(t)); err == nil {
			t.Errorf("hostname %q pinned, want refusal", host)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a refused hostname still wrote a store (stat err=%v)", err)
	}
}
