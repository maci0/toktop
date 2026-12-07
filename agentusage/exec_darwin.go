// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build darwin

package agentusage

import (
	"context"
	"os/exec"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// pipeGrace bounds Output's wait on the command's stdout after the process
// is killed by the context deadline. A grandchild inheriting that pipe
// (nested shells, lsof helpers) would otherwise hold the read end open and
// pin Discover / MatchingEndpoints, which run on a timer for the dashboard
// lifetime.
const pipeGrace = 500 * time.Millisecond

const (
	psPathDarwin   = "/bin/ps"
	lsofPathDarwin = "/usr/sbin/lsof"
)

// maxToolOutput bounds one probe's stdout (lsof/ps). Output would grow
// an internal buffer for whatever the tool printed before its deadline,
// and these probes run on a timer: a wedged or hostile tool on PATH
// printing for the whole window is a memory exhaustion. Past the cap
// the probe fails and callers read it as "cannot tell".
const maxToolOutput = 4 << 20

func commandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = pipeGrace
	core.GroupKill(cmd)
	// Deferred beside the group: Run returns after the wait, and exec never
	// signals the group itself on the WaitDelay path, so a grandchild holding
	// the pipe outlives the probe that started it.
	defer core.KillGroup(cmd)
	out := core.NewCappedWriter(maxToolOutput)
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
