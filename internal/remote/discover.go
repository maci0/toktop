package remote

import (
	"context"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
	"github.com/maci0/toktop/internal/procs"
)

// Discovery is the result of one sweep over a remote host.
type Discovery struct {
	// Listening holds every port answering on the target, read from
	// /proc/net/tcp(+6). A read that fails or yields nothing falls back to
	// actively probing the well-known ports over the shell.
	Listening []int
	// EnginePorts holds ports inferred from engine-looking processes: their
	// --port flag when present, otherwise the engine's default. These catch
	// engines bound to custom ports the well-known list misses.
	EnginePorts []int
}

// Discover sweeps a remote host for inference engines over an established
// connection.
func Discover(ctx context.Context, c *Client, wellKnown []int) (*Discovery, error) {
	d := &Discovery{}

	// A sweep that could not read /proc/net/tcp is not fatal: hardened kernels
	// hide it from unprivileged readers and the active probe below covers the
	// gap, as it does on a remote with no /proc at all (macOS, *BSD), which
	// the script marks separately so the log names the missing platform
	// rather than an unreadable table. The reason is still logged: without
	// it, a sweep that never read a listening port is indistinguishable
	// from a host that has none.
	//
	// The script ends in `true` so a host with no /proc/net/tcp6 still exits
	// 0, which means its exit status cannot report the failure this line
	// exists to name. The script marks the unreadable case on stdout instead.
	//
	// The target rides every line here, the way it rides the connect, tunnel
	// and vitals lines in this package. Discovery runs per ssh:// target and
	// the sweep below is optional on both counts, so an operator watching
	// several boxes sees the same "remote engine scan failed" on whichever of
	// them hid its /proc/net/tcp, with nothing on the line saying which. That
	// is the whole diagnosis: the port to go and look at.
	if out, err := c.Run(ctx, netTCPScript); err != nil {
		audit().Warn("toktop: remote listening-port sweep failed, falling back to an active probe",
			"target", logcfg.RedactedField(c.Target.LogHost(), logcfg.FieldCap),
			"port", c.Target.Port,
			"error", logcfg.RedactedField(c.Target.RedactUser(core.RedactHome(core.Snippet([]byte(err.Error())))), logcfg.FieldCap))
	} else if strings.Contains(out, noProcMarker) {
		audit().Warn("toktop: remote listening-port sweep found no /proc, falling back to an active probe",
			"target", logcfg.RedactedField(c.Target.LogHost(), logcfg.FieldCap),
			"port", c.Target.Port)
	} else if strings.Contains(out, noProcNetTCPMarker) {
		audit().Warn("toktop: remote listening-port sweep could not read /proc/net/tcp, falling back to an active probe",
			"target", logcfg.RedactedField(c.Target.LogHost(), logcfg.FieldCap),
			"port", c.Target.Port)
	} else {
		d.Listening = parseNetTCP(out)
	}
	if len(d.Listening) == 0 {
		// The probe dials through c.conn, so a connection that no longer
		// answers fails every dial alike and reads as "no engine
		// listening" — the same empty picture a live host with no engine
		// gives. That conflation was the shell probe's error return, and
		// losing it makes a dead peer indistinguishable from an idle one.
		// Round-trip one dial first: if the connection itself is gone,
		// every dial fails for that reason, and Discover can say so the
		// way Run's failure did — the unreachable host gets no tunnel
		// either way, so failing here is honest where empty was not.
		probe, perr := c.probeListeningE(ctx, wellKnown)
		if perr != nil {
			return nil, fmt.Errorf("port probe failed: %w", perr) // unreachable host: nothing else will work either
		}
		d.Listening = probe
	}

	// Engine-port hints are optional: a failing or missing cmdline sweep just
	// means custom-port engines are not pre-discovered; the listening-port
	// sweep above still drives the tunnel. Logged, because an engine bound
	// to a custom port then never appears and the only symptom is its
	// absence from the dashboard.
	if out, err := c.Run(ctx, procScanScript()); err != nil {
		audit().Warn("toktop: remote engine scan failed; engines on custom ports will not be discovered",
			"target", logcfg.RedactedField(c.Target.LogHost(), logcfg.FieldCap),
			"port", c.Target.Port,
			"error", logcfg.RedactedField(c.Target.RedactUser(core.RedactHome(core.Snippet([]byte(err.Error())))), logcfg.FieldCap))
	} else {
		d.EnginePorts = enginePorts(parseProcScan(out))
	}
	return d, nil
}

// ForwardSet returns the ports worth tunneling: engine hints always, plus
// well-known-candidate ports that are actually listening. Random other
// listeners (sshd, printers) are ignored.
func (d *Discovery) ForwardSet(wellKnown []int) []int {
	seen := map[int]bool{}
	var out []int
	add := func(p int) {
		if p > 0 && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range d.EnginePorts {
		add(p)
	}
	wk := map[int]bool{}
	for _, p := range wellKnown {
		wk[p] = true
	}
	for _, p := range d.Listening {
		if wk[p] {
			add(p)
		}
	}
	slices.Sort(out)
	return out
}

// noProcNetTCPMarker is printed by netTCPScript when /proc/net/tcp could not
// be read at all. A line of its own, so parseNetTCP skips it: it is neither a
// header nor a socket row.
const noProcNetTCPMarker = "__no_proc_net_tcp__"

// noProcMarker is printed instead when the remote has no /proc at all
// (macOS, *BSD): the sweep is not unreadable there, it does not exist, and
// the fallback probe is the only discovery path, so the log line has to say
// "no procfs" rather than send the operator looking for a hardened kernel
// on a host that never had one.
const noProcMarker = "__no_proc__"

// netTCPScriptFor dumps the kernel's TCP tables at the given paths. It ends in
// `true` so a host with no /proc/net/tcp6 (or with one this account may not
// read) still exits 0 and the sibling sweep is not lost with it, so the exit
// status carries no information about whether the sweep worked at all. The
// marker carries it instead: without it, a hardened kernel that hides
// /proc/net/tcp from unprivileged readers produces empty output and a success,
// and the run continues as if the host had no listening port. A host with no
// /proc directory at all gets the second marker for the same reason: both
// cats fail there, and reporting that as an unreadable table misnames it.
func netTCPScriptFor(tcp, tcp6 string) string {
	proc := tcp
	if i := strings.Index(tcp, "/net/tcp"); i >= 0 {
		proc = tcp[:i]
	}
	return `(r=0; cat ` + tcp + ` 2>/dev/null || r=1; cat ` + tcp6 + ` 2>/dev/null; if [ "$r" = 1 ]; then if [ -d ` + proc + ` ]; then echo ` + noProcNetTCPMarker + `; else echo ` + noProcMarker + `; fi; fi; true)`
}

var netTCPScript = netTCPScriptFor("/proc/net/tcp", "/proc/net/tcp6")

// parseNetTCP extracts listening ports (state 0A) from /proc/net/tcp text.
// The local address column is hex like 0100007F:2CA6. Ports are parsed as
// 16-bit: a wider reading would let a hostile remote plant impossible
// listeners that later drive the tunnel set.
func parseNetTCP(out string) []int {
	seen := map[int]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || !strings.HasSuffix(f[0], ":") {
			continue // header
		}
		if f[3] != "0A" { // TCP_LISTEN
			continue
		}
		_, hexPort, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		p, err := strconv.ParseUint(hexPort, 16, 16)
		if err != nil {
			continue
		}
		if port := usablePort(int(p)); port != 0 {
			seen[port] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// usablePort maps a parsed number onto the port it can be, collapsing
// everything that is not a bindable port onto 0 so the callers' single entry
// drops it. Port 0 is not a listener anything can reach, and 65535 is the top
// of the TCP range: a wider reading would let a hostile remote plant
// impossible listeners that later drive the tunnel set and the local dial.
func usablePort(p int) int {
	if p < 1 || p > 65535 {
		return 0
	}
	return p
}

// probeListeningE runs the active-probe fallback locally over the ssh
// connection itself: one direct-tcpip dial per candidate port, from this
// process, to 127.0.0.1:<port> on the peer. A successful dial means the
// peer answered on that port.
//
// This replaces a shell script that needed bash's /dev/tcp or an nc(1) on
// the peer. The remote side runs under the login shell of whatever account
// the key belongs to, which is only bash on some machines (dash and zsh are
// the common alternatives); /dev/tcp is a bash extension, so the nc branch
// was the only path there, and nc is absent on minimal remotes (Alpine
// without netcat-openbsd, containers, hardened macOS). On such a host the
// script printed nothing and exited 0, so Discover reported no listening
// ports on a host with engines running — indistinguishable from a host
// with none. The dial needs nothing on the peer beyond sshd's
// direct-tcpip, which the forwarding path already depends on, and no shell
// at all: a Windows OpenSSH remote, whose shell has neither /dev/tcp nor
// nc, probes the same way.
//
// Each dial is bounded by probeDialTimeout and the ports are tried
// concurrently bounded by probeConcurrency, so a filtered port (a firewall
// that drops SYNs rather than refusing them) costs one timeout, not one
// per port in sequence. A dial that fails for any reason — refused,
// timed out, channel rejected — is simply "not listening": every failure
// mode of a closed port looks the same from here, and reporting a dead
// engine's port as listening would put a dead forward on the dashboard.
// probeListeningE dials each candidate port and reports the connection's
// own health: a dial that fails because the ssh connection is dead (closed,
// never established) is not evidence about the port, and the caller that
// treats "nothing listening" as a finding needs the distinction. A refused
// or timed-out dial to a port on a live connection is evidence and reports
// no error.
func (c *Client) probeListeningE(ctx context.Context, ports []int) ([]int, error) {
	if c.conn == nil {
		return nil, fmt.Errorf("ssh connection is not established")
	}
	// One round-trip dial decides connection health before the sweep: a
	// closed connection fails it outright, a live one fails it only if the
	// loopback port is closed — which is the same answer the sweep would
	// give for that port, so the health answer is read off the error
	// alone, never off whether the dial succeeded.
	healthCtx, cancel := context.WithTimeout(ctx, probeDialTimeout)
	probe, herr := c.conn.DialContext(healthCtx, "tcp", net.JoinHostPort("127.0.0.1", "1"))
	cancel()
	if herr != nil && ctx.Err() == nil && isConnDead(herr) {
		return nil, herr
	}
	if herr == nil {
		probe.Close()
	}
	var candidates []int
	for _, p := range ports {
		if p = usablePort(p); p != 0 {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	type result struct{ port int }
	results := make(chan result, len(candidates))
	sem := make(chan struct{}, probeConcurrency)
	var wg sync.WaitGroup
	// collect is the one drain every exit goes through: join the spawned
	// probers, then read what they found. results is buffered per
	// candidate, so no prober blocks on the send while the caller waits.
	collect := func() []int {
		wg.Wait()
		close(results)
		var out []int
		for r := range results {
			out = append(out, r.port)
		}
		out = slices.Sorted(slices.Values(out))
		return slices.Compact(out)
	}
	for _, p := range candidates {
		// Acquire with the caller's context: a bare send parks the sweep
		// (and, through Discover, the reconnect loop) on the in-flight
		// dials. Those dials inherit the same ctx, so once it is done
		// they fail fast — but a dial wedged despite its timeout would
		// hold its slot and park every remaining candidate past any
		// escape. On cancellation, abandon the unspawned candidates and
		// join only what is already running, whose dials see the same
		// done context and exit at once; the sweep reports what the
		// completed probers found alongside the cancellation.
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return collect(), ctx.Err()
		}
		wg.Add(1)
		go func(port int) {
			defer wg.Done()
			defer func() { <-sem }()
			dctx, cancel := context.WithTimeout(ctx, probeDialTimeout)
			defer cancel()
			conn, err := c.conn.DialContext(dctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			if err != nil {
				return
			}
			conn.Close()
			results <- result{port: port}
		}(p)
	}
	return collect(), nil
}

// isConnDead reports whether a direct-tcpip dial failed because the ssh
// connection itself is gone — the error x/crypto/ssh returns for a dial on
// a closed ClientConn — as opposed to the peer refusing or ignoring the
// TCP connect to a closed or filtered loopback port. Only the former
// carries no information about the port.
func isConnDead(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "connection closed") ||
		strings.Contains(msg, "ssh: client not connected") ||
		strings.Contains(msg, "EOF")
}

// probeDialTimeout bounds one candidate dial. Loopback connects to a
// listening or refused port answer in milliseconds; the timeout only has
// to cover a port a firewall drops, and one second is already generous
// for that on a loopback. Var so tests can shrink it.
var probeDialTimeout = time.Second

// probeConcurrency bounds in-flight probe dials. The well-known list is a
// few dozen ports; unbounded would open that many ssh channels at once,
// bounded at one would pay the timeout per filtered port.
const probeConcurrency = 16

// procScanScript dumps "pid argv..." for every readable /proc/PID/cmdline,
// control characters flattened to spaces so each process is one line.
// Matching happens locally in Go; the remote side stays generic POSIX.
// Each command line is cut to procs.CmdlinePrefix bytes: a match cannot
// read past that (see procs.CmdlinePrefix), while the tail is exactly where
// an agent's inline prompt, a home directory or a credential on the command
// line sits. Nothing after the cut crosses the ssh connection. A --port
// beyond the cut is not seen, which costs the same engine hint a failed
// cmdline sweep already costs. The trailing exit 0 keeps a vanished/empty
// final cmdline (kernel threads race constantly) from failing the whole
// command despite good output.
//
// LC_ALL=C is what makes that bound bytes rather than characters. POSIX cut -c
// counts characters, so under the login locale of a UTF-8 peer a command line
// of 4096 emoji keeps all 4096 of them and ships 16 KiB per process, four
// times the documented budget, for every process in the table. The C locale
// also makes the tr range below a byte range, which is the only reading of
// '\000-\037' that does not mangle the continuation bytes of a multi-byte
// character.
func procScanScript() string {
	return `LC_ALL=C; export LC_ALL
for d in /proc/[0-9]*; do
  p=${d#/proc/}
  [ "$p" = "$$" ] && continue
  c=$(tr '\000-\037\177' '   ' <"$d/cmdline" 2>/dev/null | cut -c 1-` + strconv.Itoa(procs.CmdlinePrefix) + `) || continue
  [ -n "$c" ] && printf '%s %s\n' "$p" "$c"
done
exit 0`
}

// parseProcScan turns procScanScript output into Infos. Argv splitting by
// spaces is lossy for quoted arguments, which is acceptable: both consumers
// (engine matching, --port extraction) scan tokens rather than exact paths.
// The sweep already cut every line, so the clip here is the same bound in
// bytes rather than characters: an Info retains the prefix and nothing past
// it, exactly as a local listing holds one.
func parseProcScan(out string) []procs.Info {
	var infos []procs.Info
	for raw := range strings.SplitSeq(out, "\n") {
		// The sweep's cut is a byte cut (procScanScript pins LC_ALL=C), so
		// the last character of a clipped command line can be the leading
		// bytes of a multi-byte one: a process whose argument past
		// CmdlinePrefix starts with an emoji, a CJK word or a combining
		// mark ships a line ending in half a character. Every other text
		// field in this program is valid UTF-8 before anything reads it
		// (core.SanitizeText drops ill-formed bytes for the same reason),
		// and a half a character is not one: a fold that walks runes
		// rewrites it to U+FFFD, so the same process is matched under a
		// different spelling on the far side of a fold than this side.
		// The script joins argv with ASCII space (control bytes flattened
		// to it), so only ASCII space and tab separate fields here.
		// strings.Fields also splits on every rune Unicode calls a space
		// (U+00A0, U+3000, ...), and an argument may legally carry one:
		// the tr flattening leaves its bytes alone, and splitting there
		// tears one argument in two — the same split the local ps
		// parsers refuse (see procs' darwin listing).
		fields := splitASCIIWS(strings.ToValidUTF8(raw, ""))
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		infos = append(infos, procs.Info{PID: pid, Name: fields[1], Args: procs.ClipArgs(fields[1:])})
	}
	return infos
}

// splitASCIIWS splits s on runs of ASCII space and tab only, dropping the
// empty words padding produces. See parseProcScan for why Unicode spaces
// must not separate: the sweep wrote ASCII separators, and the text between
// them may itself carry a Unicode space it printed verbatim.
func splitASCIIWS(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' })
}

// enginePorts maps engine-matched processes to their listen ports.
func enginePorts(infos []procs.Info) []int {
	seen := map[int]bool{}
	var out []int
	for _, i := range infos {
		_, def, ok := procs.MatchEngine(i)
		if !ok {
			continue
		}
		port := procs.ExtractPort(i.Args)
		if port == 0 {
			port = def
		}
		if port > 0 && !seen[port] {
			seen[port] = true
			out = append(out, port)
		}
	}
	slices.Sort(out)
	return out
}
