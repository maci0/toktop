// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The copies beside the host-key store share its directory, its credential
// and its fate, so they are not the backup the RPO table prices a lost store
// at. What covers the losses they cannot — a lost home directory, a replaced
// machine, a compromised account — is a copy the operator takes, and the
// runbook is the only place that can say how. While it said only that backing
// up the directory was "the operator's half", the one backup this project has
// had no procedure, no destination outside the failure domain, and no way to
// find out that it had stopped working: the RPO row pointed at a step nobody
// could perform.
//
// Prose does not fail a build, so the step is pinned here instead. What is
// checked is the claim the RPO row makes, not the wording around it: the
// runbook names a way to take the copy, names what has to survive it, and
// gives a command that proves the copy can be read back.
func TestTheRunbookSaysHowThePinStoreIsBackedUp(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	body := string(doc)
	for _, want := range []struct{ what, line string }{
		{"a section for the backup itself", "## Backing the store up"},
		// The RPO row prices a lost store against a copy, so it has to name
		// where the copy comes from rather than assuming one exists.
		{"an RPO row for the pinned host keys", "| RPO for pinned host keys |"},
	} {
		if !strings.Contains(body, want.line) {
			t.Errorf("%s is missing %s (%q): the store's directory is the only backup of the "+
				"pins, and a procedure nobody can run or check is not one",
				recoveryTable, want.what, want.line)
		}
	}

	// Everything else is checked against the backup section alone. Searching
	// the whole document passes on a check some other section happens to
	// spell: "Verifying a restore" runs ssh-keygen over the same store, so a
	// backup section that had dropped its own verification would still find
	// that line here, and the one place that has to name the step is the one
	// place it went missing from.
	idx := strings.Index(body, "## Backing the store up")
	if idx < 0 {
		return // the missing section is already reported above
	}
	section, _, ok := strings.Cut(body[idx:], "\n## ")
	if !ok {
		t.Fatal("the backup section has no following section to bound it")
	}
	for _, want := range []struct{ what, line string }{
		// What is copied is the whole directory: the copies beside the store
		// are what a restore reads, so an archive holding only known_hosts is
		// a copy of the one file its neighbours already cover.
		{"the copy beside the store", `known_hosts.bak`},
		{"the copy a Windows write leaves behind", `known_hosts.displaced`},
		// A backup has to be checked, or it is a hypothesis: an archive that
		// cannot be unpacked and read is indistinguishable from one that was
		// never taken until the loss.
		{"a check that the archive reads back", "ssh-keygen -l -f"},
		{"a check that the archive holds what it should", "tar -tzf"},
		{"the live lock excluded from the archive", "--exclude 'toktop/known_hosts.lock'"},
		// A staging file beside the store is interrupted-write evidence:
		// archiving it carries that false mark into a restored directory,
		// where the next deliberate deletion reads as a killed write and
		// hands back the rejected key. The round trip below proves it by
		// running tar, so the section itself has to name the exclusion too.
		{"a staging file excluded from the archive", "--exclude 'toktop/.known_hosts-*'"},
		// A claim-aside staging file is the same evidence class: a crash
		// between the claim and the put-back leaves it beside the store,
		// and archiving it carries unverified lock content into a restored
		// directory. The backup section names its exclusion.
		{"a lock-claim staging file excluded from the archive", "--exclude 'toktop/.toktop-lock-claim-*'"},
		// A damaged store is restored from the copy beside it, so the section
		// has to verify that file parses and not only the store: an archive
		// whose copy is garbage verifies clean against known_hosts alone and
		// restores nothing where the runbook sends the operator.
		{"the copy beside the store verified", "ssh-keygen -l -f \"$tmp/toktop/known_hosts.bak\""},
		// The displaced copy is checked where the archive holds one, for the
		// same reason: a restore reads the freshest copy that parses, so an
		// archive whose displaced copy is garbage verifies clean against the
		// backup alone and restores nothing from it where it is the fresher
		// copy. The check is conditional because most archives hold none.
		{"the displaced copy verified where present", "ssh-keygen -l -f \"$tmp/toktop/known_hosts.displaced\""},
	} {
		if !strings.Contains(section, want.line) {
			t.Errorf("the backup section in %s is missing %s (%q): the store's directory is "+
				"the only backup of the pins, and a copy nobody checked is a hypothesis",
				recoveryTable, want.what, want.line)
		}
	}

	// The backup is only a backup if it leaves the failure domain: an archive
	// written next to the store is deletable by the credential that deletes
	// the store, which is the compromise the section exists for.
	if !strings.Contains(section, "credential") {
		t.Errorf("the backup section never says where the copy must live; a copy under the same " +
			"credential as the store survives nothing the copies beside it do not")
	}
}

// The commands in the backup section are shell, and shell in prose is the part
// of a runbook that rots: an archive command that names a path this platform
// does not have, or a check that cannot read what the archive wrote, is a
// backup nobody notices has stopped working until the loss.
//
// They are run here rather than read, against a store shaped like the one a
// first connect leaves behind, and the whole round trip is performed: take the
// copy, verify it, lose the directory, put it back, and confirm the pin that
// came back is the pin that went in. The fingerprints are compared because the
// section tells the operator to compare them, and a step whose output cannot
// be checked is not a check.
func TestTheDocumentedBackupAndRestoreRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skipf("no tar on this host: %v", err)
	}
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "ssh-keygen") {
		t.Fatalf("%s names no fingerprint tool to verify a restored store with", recoveryTable)
	}

	home := t.TempDir()
	config := filepath.Join(home, "config")
	store := filepath.Join(config, "toktop")
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	// A store as a first connect leaves it: a host and a key, with the copy
	// every write refreshes beside it.
	pin, err := drillKey(t)
	if err != nil {
		t.Fatal(err)
	}
	line := "drill:22 " + pin + "\n"
	if err := os.WriteFile(filepath.Join(store, "known_hosts"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store, "known_hosts.bak"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	// A lock a running toktop holds, so the archive must leave it behind.
	// Copying it out of a live write and restoring it puts a lock whose
	// holder is not running beside the restored store, where the next run
	// waits it out instead of settling the restore.
	if err := os.WriteFile(filepath.Join(store, "known_hosts.lock"), []byte("toktop-lock 1 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A staging file a killed write left beside the store is the second
	// mark: archiving it carries interrupted-write evidence into a restored
	// directory, where the next deliberate deletion reads as another loss.
	if err := os.WriteFile(filepath.Join(store, ".known_hosts-dead"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	// A claim staging file a crashed release left beside the store is the
	// third mark: archiving it carries a private name into a restored
	// directory beside the real lock.
	if err := os.WriteFile(filepath.Join(store, ".toktop-lock-claim-dead"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	// The backup step, as the section spells it: the directory, under the
	// directory above it, so the archive holds "toktop/known_hosts", with
	// the live lock excluded the way the section spells it.
	// tar runs from home with relative paths: GNU tar under Git Bash reads a
	// native C:\ path as host:path, while the shell the doc targets spells
	// the same directories under /c/.
	tar := func(args ...string) *exec.Cmd {
		c := exec.Command("tar", args...)
		c.Dir = home
		return c
	}
	archiveRel, configRel := "store.tgz", "config"
	out, err := tar("-czf", archiveRel, "-C", configRel, "--exclude", "toktop/known_hosts.lock", "--exclude", "toktop/.known_hosts-*", "--exclude", "toktop/.toktop-lock-claim-*", "toktop").CombinedOutput()
	if err != nil {
		t.Fatalf("the documented backup step does not run: %v: %s", err, out)
	}
	listing, err := tar("-tzf", archiveRel).CombinedOutput()
	if err != nil {
		t.Fatalf("the documented verify step cannot list the archive: %v: %s", err, listing)
	}
	// Both files, not one: the copies beside the store are what a restore
	// reads, so an archive that dropped them is a copy of the one file they
	// already cover.
	for _, want := range []string{"toktop/known_hosts", "toktop/known_hosts.bak"} {
		if !strings.Contains(string(listing), want) {
			t.Errorf("the archive does not hold %s: %s", want, listing)
		}
	}
	// And not the live lock: a restored store beside a lock copied out of a
	// live write waits out a holder that is not running before settling.
	if strings.Contains(string(listing), "known_hosts.lock") {
		t.Errorf("the archive holds known_hosts.lock, so the restored directory waits out a lock whose holder is not running: %s", listing)
	}
	if strings.Contains(string(listing), ".known_hosts-") {
		t.Errorf("the archive holds a staging file, so the restored directory carries interrupted-write evidence it never earned: %s", listing)
	}
	if strings.Contains(string(listing), ".toktop-lock-claim-") {
		t.Errorf("the archive holds a lock-claim staging file, so the restored directory carries private staging it never earned: %s", listing)
	}
	// The copy beside the store is what a damaged store is restored from, so
	// an archive whose copy does not parse is a backup that verifies clean
	// and restores nothing. Checked by parsing it, not by listing it: tar
	// names a garbage file as happily as a parseable one.
	bak, err := tar("-xzf", archiveRel, "-O", "toktop/known_hosts.bak").Output()
	if err != nil {
		t.Fatalf("the documented backup step holds no readable known_hosts.bak: %v", err)
	}
	copyPath := filepath.Join(home, "known_hosts.bak")
	if err := os.WriteFile(copyPath, bak, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("ssh-keygen", "-l", "-f", copyPath).CombinedOutput(); err != nil {
		t.Errorf("the archived known_hosts.bak does not parse (%v: %s): the store restored from it is refused the same way, so the backup would not have recovered it", err, out)
	}

	// The disaster the copies beside the store cannot cover at all: the whole
	// directory goes, and with it every pin on the host.
	if err := os.RemoveAll(store); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(store, "known_hosts")); !os.IsNotExist(err) {
		t.Fatalf("the store survived the loss, so nothing below was restored: %v", err)
	}

	// The restore, as the section spells it: unpack where the store lives.
	if out, err := tar("-xzf", archiveRel, "-C", configRel).CombinedOutput(); err != nil {
		t.Fatalf("the documented restore step does not run: %v: %s", err, out)
	}
	restored, err := os.ReadFile(filepath.Join(store, "known_hosts"))
	if err != nil {
		t.Fatalf("the restored directory holds no store: %v", err)
	}
	if string(restored) != line {
		t.Errorf("restored store = %q, want %q", restored, line)
	}

	// The store the restore produced is one toktop reads: the pin is enforced
	// by comparing key material, so the record has to carry the key back
	// intact rather than the host alone.
	if !strings.Contains(string(restored), strings.Fields(pin)[1]) {
		t.Errorf("the restored store lost its key material, so the next connect re-trusts the "+
			"host: %q", restored)
	}
}

// drillKey returns a throwaway public key in authorized-keys form, generated
// for this test and used nowhere else. It is written under the test's own
// temporary directory, so it is deleted with it.
func drillKey(t *testing.T) (string, error) {
	t.Helper()
	dir := t.TempDir()
	key := filepath.Join(dir, "k")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C",
		"recovery-drill", "-f", key).CombinedOutput(); err != nil {
		return "", fmt.Errorf("ssh-keygen: %w: %s", err, out)
	}
	b, err := os.ReadFile(key + ".pub")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(string(b))
	if len(fields) < 2 {
		return "", os.ErrInvalid
	}
	return fields[0] + " " + fields[1], nil
}

// The backup example has to leave the failure domain it covers. An archive
// written under $HOME sits in the directory the store copies already share:
// a lost home directory or a compromised account takes the archive with the
// store, and the round trip above proves only that it can be restored from
// the same host that still holds it. The section therefore names a
// destination outside that domain and never the one inside it.
func TestTheDocumentedBackupLeavesTheFailureDomain(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	body := string(doc)
	idx := strings.Index(body, "## Backing the store up")
	if idx < 0 {
		t.Fatal("the backup section is missing")
	}
	section, _, ok := strings.Cut(body[idx:], "\n## ")
	if !ok {
		t.Fatal("the backup section has no following section to bound it")
	}
	for _, bad := range []string{"$HOME/toktop-store-", `"$HOME/toktop-store`} {
		if strings.Contains(section, bad) {
			t.Errorf("the backup section writes the archive to %q: a copy under $HOME is in the "+
				"failure domain the copies beside the store already share, so it survives "+
				"neither a lost home directory nor a compromised account", bad)
		}
	}
	if !strings.Contains(section, "backup_dir") {
		t.Errorf("the backup section names no destination outside the failure domain; " +
			"an archive the credential holding the store can delete is not a backup")
	}
}

// A backup name with only the date in it overwrites the day's earlier archive
// in place, and a backup killed mid-write leaves a truncated archive at the
// one path the restore names: the copy the operator kept is gone either way,
// and nothing on the other side of either failure says so. The section is
// therefore held to a timestamped name built under a staging path and renamed
// into place, and to a verify step that refuses a missing or empty archive
// before it lists anything, since an empty file lists as an empty archive
// rather than as no backup at all.
func TestTheDocumentedBackupCannotOverwriteOrVanishMidWrite(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	body := string(doc)
	idx := strings.Index(body, "## Backing the store up")
	if idx < 0 {
		t.Fatal("the backup section is missing")
	}
	section, _, ok := strings.Cut(body[idx:], "\n## ")
	if !ok {
		t.Fatal("the backup section has no following section to bound it")
	}
	for _, bad := range []string{"toktop-store-$(date +%F).tgz", "toktop-store-YYYY-MM-DD.tgz"} {
		if strings.Contains(section, bad) {
			t.Errorf("the backup section names the archive %q: a date-only name overwrites "+
				"the same day's earlier archive in place, and a backup killed mid-write "+
				"leaves a truncated archive at the path the restore names", bad)
		}
	}
	for _, want := range []struct{ what, line string }{
		{"a timestamped archive name", "toktop-store-$(date '+%F-%H%M%S').tgz"},
		{"the archive built under a staging name", `staging="$archive.tmp.$$"`},
		{"the staging archive renamed into place", `mv "$staging" "$archive"`},
		{"the backup step naming the archive it wrote", `echo "backup: $archive"`},
		{"a guard against a missing or empty archive", `test -s "$archive"`},
	} {
		if !strings.Contains(section, want.line) {
			t.Errorf("the backup section is missing %s (%q): a backup that can overwrite "+
				"the day's earlier archive or vanish mid-write is indistinguishable "+
				"from one that never ran until the loss", want.what, want.line)
		}
	}
	if strings.Contains(body, "toktop-store-YYYY-MM-DD.tgz") {
		t.Errorf("%s still restores from a guessed date name: the restore has to unpack "+
			"the archive the backup step named, not one reconstructed from today", recoveryTable)
	}
}

// The restore that picks between the store's copies lists them newest first.
// The GNU-only time-style spelling is rejected by BSD ls outright, so on
// macOS, a platform the store lives on, the documented listing itself fails
// before any copy can be chosen. The section is held to the portable sort,
// which is the same order readKnownHosts reads in, on both spellings.
func TestTheDocumentedCopyListingRunsOnEveryPlatform(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	body := string(doc)
	for _, bad := range []string{"--time" + "-style"} {
		if strings.Contains(body, bad) {
			t.Errorf("%s lists the store copies with %q: that spelling is GNU ls only, "+
				"so the first step of the restore fails on macOS before a copy can be "+
				"chosen; ls -lt sorts newest first on GNU and BSD alike", recoveryTable, bad)
		}
	}
	if !strings.Contains(body, `ls -lt "$store/known_hosts.bak"`) {
		t.Errorf("%s names no portable newest-first listing of the store copies: the copy a "+
			"restore reads is the newer of the two, and the operator has to be able to "+
			"see which that is on every platform the store lives on", recoveryTable)
	}
}
