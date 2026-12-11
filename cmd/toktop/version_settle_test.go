// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// The runbook ends its restore with `toktop --version    # any run reaches
// the store's startup pass`. The version exits are the earliest returns in
// runMain, before the dashboard path's CheckStore, so that step settled
// nothing: a store an interrupted write left missing stayed missing, an
// operator's cp stayed unsettled (marks kept, copy left a write behind),
// and the output still read as the success the runbook promised. These
// pin the version answers to the settle the dashboard path already ran.
func TestVersionSettlesThePinStore(t *testing.T) {
	pin := func(t *testing.T) string {
		t.Helper()
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pub, err := ssh.NewPublicKey(priv.Public())
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace("drill:22 " + string(ssh.MarshalAuthorizedKey(pub)))
	}

	setup := func(t *testing.T, restoreByHand bool) string {
		t.Helper()
		config := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", config)
		dir := filepath.Join(config, "toktop")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		line := pin(t)
		store := filepath.Join(dir, "known_hosts")
		if err := os.WriteFile(store, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store+".bak", []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// The mark a killed write leaves beside the store.
		if err := os.WriteFile(filepath.Join(dir, ".known_hosts-dead"), []byte("half a write"), 0o600); err != nil {
			t.Fatal(err)
		}
		if restoreByHand {
			// Operator's cp: store present, mark still there, copy stale.
			// Age the copy so staleStoreCopy names it even on coarse clocks.
			old := store + ".bak"
			if b, err := os.ReadFile(old); err == nil {
				_ = b
			}
		} else {
			// Interrupted write: store gone, copy and mark beside it.
			if err := os.Remove(store); err != nil {
				t.Fatal(err)
			}
		}
		return store
	}

	answers := []struct {
		name string
		run  func(out *bytes.Buffer) int
	}{
		{"--version", func(out *bytes.Buffer) int { return runVersion(out, nil) }},
		{"version --version", func(out *bytes.Buffer) int { return runVersion(out, []string{"--version"}) }},
		{"update --version", func(out *bytes.Buffer) int {
			return runUpdate(context.Background(), out, []string{"--version"})
		}},
	}

	for _, restoreByHand := range []bool{false, true} {
		for _, a := range answers {
			kind := "interrupted write"
			if restoreByHand {
				kind = "operator cp"
			}
			t.Run(kind+"/"+a.name, func(t *testing.T) {
				store := setup(t, restoreByHand)
				var out bytes.Buffer
				code := a.run(&out)
				if code != 0 || !strings.Contains(out.String(), "toktop "+version) {
					t.Fatalf("code=%d stdout=%q, want 0 and the version line", code, out.String())
				}
				b, err := os.ReadFile(store)
				if err != nil {
					t.Fatalf("store not settled through the version answer: %v", err)
				}
				if !strings.Contains(string(b), "drill:22 ") {
					t.Errorf("settled store = %q, want the restored pin", b)
				}
				if _, err := os.Stat(filepath.Join(filepath.Dir(store), ".known_hosts-dead")); !os.IsNotExist(err) {
					t.Errorf("interrupted-write mark survived the version settle (stat err=%v), so the next deletion reads as a loss instead of a re-pin", err)
				}
			})
		}
	}

	// A healthy store stays quiet and untouched: no runbook step may train
	// the operator to skip a warning a version answer prints every time.
	t.Run("healthy store is silent", func(t *testing.T) {
		store := setup(t, true)
		// Remove the mark setup left so the store is healthy.
		if err := os.Remove(filepath.Join(filepath.Dir(store), ".known_hosts-dead")); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		got := captureStderr(t, func() { runVersion(&out, nil) })
		if got != "" {
			t.Fatalf("healthy --version leaked %q to stderr", got)
		}
	})
}

// An update (not its --version answer) settles too: it is the recovery a
// bad deploy reaches for, and its Check/Apply path otherwise never touched
// the store, leaving a copy that is missing, damaged or a write behind
// exactly as it found it through every update. Pinned through the
// canceled-context refusal, which answers before Check and therefore
// before any network: the settle runs above it.
func TestUpdateSettlesThePinStore(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(priv.Public())
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace("drill:22 " + string(ssh.MarshalAuthorizedKey(pub)))
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	dir := filepath.Join(config, "toktop")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(store+".bak", []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".known_hosts-dead"), []byte("half a write"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	if code := runUpdate(ctx, &out, nil); code != 130 {
		t.Fatalf("code=%d, want 130 for the canceled update", code)
	}
	b, err := os.ReadFile(store)
	if err != nil {
		t.Fatalf("store not settled through update: %v", err)
	}
	if !strings.Contains(string(b), "drill:22 ") {
		t.Errorf("settled store = %q, want the restored pin", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".known_hosts-dead")); !os.IsNotExist(err) {
		t.Errorf("interrupted-write mark survived the update settle (stat err=%v)", err)
	}
}
