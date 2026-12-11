// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build darwin

package agentusage

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// Discover lists the agent CLIs running on this machine.
//
// On macOS this asks ps(1) for the process table (there is no pure-Go BSD
// process list without cgo) and lsof(8) for each match's working directory;
// macOS exposes no /proc-style cwd symlink to readlink. Only processes that
// name a known agent pay for the second call. A nil result is not an error:
// ps failing and nothing matched both return nil, and callers should surface
// either as no local agents. The ps-failing case is
// audited (auditDiscoverFailure), so a broken ps does not read as no
// agents running.
func Discover() []Process {
	out, err := psTable()
	if err != nil {
		auditDiscoverFailure(err)
		return nil
	}
	noteDiscoverOK()
	known := knownNames()

	var found []Process
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pidField, rest, ok := strings.Cut(line, " ")
		pid, err := strconv.Atoi(strings.TrimSpace(pidField))
		if !ok || err != nil || pid <= 0 {
			continue
		}
		ucomm, cmd, _ := strings.Cut(strings.TrimLeft(rest, " "), " ")
		var argv []string
		if cmd != "" {
			argv = splitASCIISpace(cmd)
		}
		tool := agentName(ucomm, argv, known)
		if tool == "" {
			continue
		}
		dir := cwdOf(pid)
		if dir == "" {
			continue // exited, or another user's process
		}
		found = append(found, Process{PID: pid, Tool: tool, Dir: dir, AllDirs: tool == "dsh" && dshHosts(argv)})
	}
	// ps orders by its own defaults, not by pid, so the documented order is
	// fixed here rather than inherited from the listing it read.
	sortByPID(found)
	return found
}

// psTable returns "pid ucomm command…" for every process, one per line.
// The space-joined command loses quoting, which is acceptable here: matching
// scans whole path components of the first two words only. The separator is
// the ASCII space ps wrote, and only that: a path argument may legally carry
// any other Unicode space (U+00A0, U+3000, U+2028), and splitting on those
// would tear one argument in two and hide the agent behind the fragment.
func psTable() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := commandOutput(ctx, psPathDarwin, "-axo", "pid=,ucomm=,command=")
	if err != nil {
		return "", err
	}
	// ps prints argv bytes as the process wrote them, which need not be
	// valid UTF-8 (a Latin-1 path argument). Decoded raw, the ill-formed
	// bytes would enter the comm/argv the matcher reads, a key no other
	// reader of the same process produces; the /proc walk drops them at
	// its boundary (core.DropIllFormedBytes), and this sweep owes the same
	// decode. Valid
	// output takes the plain conversion inside DropIllFormedBytes.
	return core.DropIllFormedBytes(out), nil
}

// cwdOf reads a process's working directory out of lsof's machine-parseable
// output (-Fn prints one field per line; names carry an "n" prefix), or ""
// when it cannot be determined.
func cwdOf(pid int) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := commandOutput(ctx, lsofPathDarwin, "-a", "-w", "-p", strconv.Itoa(pid),
		"-d", "cwd", "-Fn")
	if err != nil {
		// An ordinary miss (pid exited, another user's process) drops
		// just this agent, the way the Linux cwd readlink miss does. A
		// probe that could not run at all would drop every agent on
		// every sweep while reading as "no agents running", the ps
		// failure Discover already audits: latch it the same way.
		if !lsofOrdinaryMiss(ctx, err) {
			auditLsofFailure("cwd", err)
		}
		return ""
	}
	noteLsofOK("cwd")
	// A directory name need not be valid UTF-8 (the file system permits
	// arbitrary bytes). Decoded raw, an ill-formed byte would enter Dir —
	// the identity every watcher keys on — where no other reader of the
	// same directory produces it; dropping it is the decode the /proc
	// walk applies to comm and cmdline at its boundary
	// (core.DropIllFormedBytes). Valid
	// output takes the plain conversion inside DropIllFormedBytes.
	return parseLsofCwd(core.DropIllFormedBytes(out))
}
