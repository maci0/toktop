//go:build darwin

package procs

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"

	"github.com/maci0/toktop/internal/core"
)

const bytesPerKiB uint64 = 1 << 10 // unit of the ps(1) rss column

// psPath is /bin/ps absolute: a bare name resolves through PATH, and a
// planted ps earlier on PATH would be run on every sweep instead.
const psPath = "/bin/ps"

func init() {
	platformList = listDarwin
}

// listDarwin shells out to ps(1): there is no pure-Go API for the BSD process
// table without cgo. One call yields pid, %cpu, RSS(kB) and full command.
func listDarwin() ([]raw, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, psPath, "-axo", "pid=,%cpu=,rss=,command=")
	cmd.WaitDelay = listPipeGrace
	core.GroupKill(cmd)
	// Deferred beside the group: ps is polled on a timer, and a helper it
	// spawned that outlives it would be one more process per sweep.
	defer core.KillGroup(cmd)
	out := core.NewCappedWriter(maxListOutput)
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ps -axo pid=,%%cpu=,rss=,command=: %w", err)
	}
	return parseDarwinProcesses(procText(out.Bytes())), nil
}

func parseDarwinProcesses(out string) []raw {
	var list []raw
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// ps joins argv with ASCII space, so only ASCII space and tab
		// separate fields here. strings.Fields also splits on every rune
		// Unicode calls a space (U+00A0, U+3000, ...), and an executable
		// path or argument may legally contain one: "/opt/My\u00a0Agents/ollama"
		// would be torn at the NBSP, argv[0] would name a fragment no
		// matcher reads, and the engine would vanish from the sweep —
		// the same split splitASCIISpace refuses in agentusage's own
		// darwin ps parser.
		fields := splitASCIIWS(line)
		if len(fields) < 4 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue // not a process row
		}
		cpu, _ := strconv.ParseFloat(fields[1], 64)
		if !(cpu >= 0) || math.IsInf(cpu, 0) {
			cpu = 0
		}
		rssKB, _ := strconv.ParseUint(fields[2], 10, 64)

		r := raw{
			pid:        pid,
			name:       fields[3],
			args:       fields[3:],
			rss:        core.MulSatU64(rssKB, bytesPerKiB),
			cpuPercent: cpu,
		}
		annotate(&r)
		list = append(list, r)
	}
	return list
}

// splitASCIIWS splits s on runs of ASCII space and tab only, dropping the
// empty words padding produces. See parseDarwinProcesses for why Unicode
// spaces must not separate: ps wrote ASCII separators, and the text between
// them may itself carry a Unicode space ps printed verbatim.
func splitASCIIWS(s string) []string {
	var out []string
	start := -1
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}
