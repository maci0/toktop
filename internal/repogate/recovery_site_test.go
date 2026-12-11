// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The site deploy state is the one piece of recovery state no Go package
// writes: the Makefile creates it (SITE_DEPLOYED, SITE_ROLLED_BACK,
// SITE_LOCK under .toktop-site/), so the inventory gate in
// recovery_test.go, which walks Go os calls, never sees it. A marker a
// clean can take, or a state a second rollback keys on, with no row
// naming where it lives or what losing it costs, is state added after
// the table was written — exactly what the gate exists to catch, in the
// one place it cannot reach. So the Makefile's own definitions are the
// evidence here: every SITE_* path the Makefile names has to appear in
// the inventory and in an RPO row, or the marker silently stops being
// the record a rollback needs.
func TestTheSiteDeployMarkersAreInTheRecoveryTable(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(recoveryTable)))
	if err != nil {
		t.Fatal(err)
	}
	body := string(doc)
	makefile, err := os.ReadFile(filepath.Join(moduleRoot, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SITE_STATE", "SITE_LOCK", "SITE_DEPLOYED", "SITE_ROLLED_BACK"} {
		if !strings.Contains(string(makefile), want) {
			t.Errorf("the Makefile no longer defines %s, so this gate is checking a marker that is gone; remove the name here with the definition", want)
		}
		if !strings.Contains(body, want) {
			t.Errorf("%s names no %s, which the Makefile creates, moves or removes; "+
				"add it to the state inventory with where it lives and what losing it costs",
				recoveryTable, want)
		}
	}
	for _, want := range []struct {
		what, row string
	}{
		{"the state inventory row for the live deploy record", "| the record that a deploy from this checkout is live |"},
		{"an RPO row for a bad site deploy", "| RPO for a bad site deploy |"},
		{"an RTO row for a bad site deploy", "| RTO for a bad site deploy |"},
	} {
		if !strings.Contains(body, want.row) {
			t.Errorf("%s carries no %s: the deploy marker is per checkout and unbacked, so what losing it costs belongs beside what losing the pin store costs",
				recoveryTable, want.what)
		}
	}
	if !strings.Contains(body, ".toktop-site/site.deployed/") {
		t.Errorf("%s never names .toktop-site/site.deployed/ as the deploy record's path; "+
			"an inventory that does not say where the record lives cannot say what a sweep may take",
			recoveryTable)
	}
}
