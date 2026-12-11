// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build darwin

package agentusage

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A missing lsof read as "no peers / no cwd" for every agent on every
// sweep: the dashboard shows no agents running while saying nothing,
// the same silent shape auditDiscoverFailure covers for ps. The latch
// reports it once per distinct failure.
func TestLsofFailureIsAuditedOnce(t *testing.T) {
	lines := captureAudit(t)
	lsofAuditState.Lock()
	lsofAuditState.failed = map[string]bool{}
	lsofAuditState.order = nil
	lsofAuditState.Unlock()
	t.Cleanup(func() {
		lsofAuditState.Lock()
		lsofAuditState.failed = map[string]bool{}
		lsofAuditState.order = nil
		lsofAuditState.Unlock()
	})

	err := errors.New("fork/exec /usr/sbin/lsof: no such file or directory")
	auditLsofFailure("peers", err)
	auditLsofFailure("peers", err)
	if n := strings.Count(lines.String(), "lsof probe failed"); n != 1 {
		t.Fatalf("lsof failure lines = %d, want 1 latched line; got:\n%s", n, lines.String())
	}
	if !strings.Contains(lines.String(), "no such file") {
		t.Errorf("audit line drops the cause: %s", lines.String())
	}

	noteLsofOK("peers")
	auditLsofFailure("peers", err)
	if n := strings.Count(lines.String(), "lsof probe failed"); n != 2 {
		t.Errorf("after a success the same failure is newsworthy again; lines = %d, want 2", n)
	}
}

// Exit 1 is lsof's ordinary "pid gone / no match" answer and stays
// silent, while a timeout kill and a missing binary are probe failures.
func TestLsofOrdinaryMiss(t *testing.T) {
	run := func(ctx context.Context, script string) error {
		return exec.CommandContext(ctx, "/bin/sh", "-c", script).Run()
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := run(ctx, "exit 1"); !lsofOrdinaryMiss(ctx, err) {
		t.Error("lsof exit 1 (pid gone / no match) must stay silent")
	}
	if err := run(ctx, "exit 2"); lsofOrdinaryMiss(ctx, err) {
		t.Error("lsof exit 2 is a probe failure, not an ordinary miss")
	}
	if lsofOrdinaryMiss(ctx, errors.New("fork/exec /usr/sbin/lsof: no such file or directory")) {
		t.Error("a missing lsof binary must not read as an ordinary miss")
	}

	// A timeout kill reports ExitCode -1, and the canceled context must
	// keep it out of the ordinary class even if a future lsof exits 1
	// on SIGTERM.
	tctx, tcancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer tcancel()
	if err := run(tctx, "sleep 5"); lsofOrdinaryMiss(tctx, err) {
		t.Error("a timed-out lsof probe must be audited, not read as a miss")
	}
}
