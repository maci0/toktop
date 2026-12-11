// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// First contact is the one moment an operator can still judge a host key,
// and the stderr line naming the pin dies with the alt screen. The audit
// log has to carry the same record, host and fingerprint not the key blob,
// so a later question about why this host connects has an answer that
// outlives the run. A remembered key re-presented is not a new pin and
// stays silent.
func TestTOFUPinIsAudited(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "known_hosts")
	old := knownHostsPath
	defer func() { knownHostsPath = old }()
	knownHostsPath = func() string { return path }
	logs := captureAudit(t)

	cb, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	key := fakePublicKey("pin-audit")
	if err := cb("h:22", nil, key); err != nil {
		t.Fatalf("first contact rejected: %v", err)
	}
	pins := linesWith(logs, "host key pinned on first use")
	if len(pins) != 1 {
		t.Fatalf("pin audit lines = %d, want 1: %v", len(pins), pins)
	}
	if !strings.Contains(pins[0], "host=h:22") {
		t.Errorf("pin line does not name the host: %q", pins[0])
	}
	if fp := fingerprintOf("h:22 " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))); !strings.Contains(pins[0], "fingerprint="+fp) {
		t.Errorf("pin line does not carry the key fingerprint %s: %q", fp, pins[0])
	}

	// A remembered key is not a new pin, so a second callback presenting
	// the same key writes no second line.
	cb2, err := tofu()
	if err != nil {
		t.Fatal(err)
	}
	if err := cb2("h:22", nil, key); err != nil {
		t.Fatalf("remembered key rejected: %v", err)
	}
	if got := linesWith(logs, "host key pinned on first use"); len(got) != 1 {
		t.Errorf("remembered key audited as a new pin: %v", got)
	}
}
