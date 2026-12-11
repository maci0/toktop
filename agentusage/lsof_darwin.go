// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build darwin

package agentusage

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"sync"

	"github.com/maci0/toktop/internal/core"
)

// lsofAuditState latches a failing lsof probe (peers, cwd) once per
// distinct error, the indexReadState shape: MatchingEndpoints falls back
// to one Peers call per pid and Discover asks cwdOf once per matched
// agent, so an unlatched warning would be one line per pid per poll for
// a missing or wedged lsof, while a silent miss reads as "process
// exited / not connected" and bills or drops the agent without a word.
// The Linux peers path warns per kernel-table read because one batched
// read covers every pid; the per-pid darwin fallback owes the latch
// instead. Bounded like the index latch.
var lsofAuditState = struct {
	sync.Mutex
	failed map[string]bool
	order  []string
}{failed: map[string]bool{}}

const maxLsofAudits = 16

// lsofOrdinaryMiss reports whether err is lsof's "nothing matched"
// answer: exit code 1 means the pid exited, belongs to another user, or
// holds no such socket, which every caller here already reads as
// "cannot tell" (the Linux socketInodes ReadDir miss is the same
// ordinary case). Anything else (binary missing, timeout kill, output
// past the cap, signal death) is a probe that could not run and must be
// audited. A context timeout surfaces as a kill (ExitCode -1) and is
// checked first so it can never read as the ordinary miss.
func lsofOrdinaryMiss(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	return ee.ExitCode() == 1
}

// auditLsofFailure records a probe that could not run, once per distinct
// error until a probe off the same latch succeeds (noteLsofOK).
func auditLsofFailure(op string, err error) {
	key := op + ": " + err.Error()
	lsofAuditState.Lock()
	if lsofAuditState.failed[key] {
		lsofAuditState.Unlock()
		return
	}
	lsofAuditState.failed[key] = true
	lsofAuditState.order = append(lsofAuditState.order, key)
	for len(lsofAuditState.order) > maxLsofAudits {
		delete(lsofAuditState.failed, lsofAuditState.order[0])
		lsofAuditState.order = slices.Delete(lsofAuditState.order, 0, 1)
	}
	lsofAuditState.Unlock()
	auditLogger().Warn("agent usage: lsof probe failed; peer and working-directory attribution is unknown until it runs again",
		"op", op,
		"error", redactStorePath(core.Snippet([]byte(fmt.Errorf("%s: %w", lsofPathDarwin, err).Error()))))
}

// noteLsofOK clears the latch for op after a probe succeeded, so a
// repaired lsof is distinguishable from one that never failed. A miss
// that is ordinary (lsofOrdinaryMiss) neither arms nor clears it: the
// pid may simply have exited.
func noteLsofOK(op string) {
	lsofAuditState.Lock()
	defer lsofAuditState.Unlock()
	for k := range lsofAuditState.failed {
		if len(k) >= len(op) && k[:len(op)+2] == op+": " {
			delete(lsofAuditState.failed, k)
		}
	}
	lsofAuditState.order = slicesDeletePrefix(lsofAuditState.order, op+": ")
}

func slicesDeletePrefix(in []string, prefix string) []string {
	out := in[:0]
	for _, s := range in {
		if len(s) < len(prefix) || s[:len(prefix)] != prefix {
			out = append(out, s)
		}
	}
	return out
}
