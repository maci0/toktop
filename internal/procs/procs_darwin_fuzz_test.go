//go:build darwin

package procs

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzParseDarwinProcesses drives the macOS ps(1) listing parser with
// arbitrary text. Its input is /bin/ps -axo pid=,%cpu=,rss=,command= output:
// the pid/%cpu/rss columns must land as numbers inside the bounds every
// consumer assumes (positive pid, finite non-negative CPU, saturating RSS),
// every retained row must carry the argv the line spelled, and a --port
// hint read off that argv must stay a dialable port. A broken or hostile
// ps must not panic the sweep, plant an impossible process, or parse the
// same listing two ways on one poll.
func FuzzParseDarwinProcesses(f *testing.F) {
	for _, seed := range []string{
		"123 2.5 4096 /usr/bin/ollama serve --port 11434\n",
		"  123   2.5  4096 /usr/bin/ollama   serve --port 11434  \n",
		"\t123\t2.5\t4096\t/usr/bin/ollama\tserve\t--port\t11434\n",
		"1 0.0 0 /sbin/launchd\n",
		"99999999999999999999 1e999 18446744073709551615 /usr/bin/vllm --port=99999\n",
		"-5 -1 -2 /bin/evil --port -7\n",
		"0 nan inf /bin/x --port=0\n",
		"12 +Inf 100 /bin/x --http-port 65536\n",
		"notapid 2.5 100 /bin/x\n",
		"123 2.5\n",
		"123 2.5 100\n",
		"\n\ninvalid\n",
		"",
		"5 0x10 1_000 /bin/x --port 08080\n",
		"7 3.5 2048 /bin/café --port 11434\n",
		"8 3.5 2048 /bin/\xff\xfe --port 11434\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, out string) {
		list := parseDarwinProcesses(out)
		for i, r := range list {
			if r.pid <= 0 {
				t.Fatalf("row %d: pid %d survived parseDarwinProcesses from %q", i, r.pid, out)
			}
			if len(r.args) < 1 {
				t.Fatalf("row %d: no argv survived: %+v from %q", i, r, out)
			}
			if r.args[0] != r.name {
				t.Fatalf("row %d: name %q is not argv[0] %q from %q", i, r.name, r.args[0], out)
			}
			if r.cpuPercent < 0 || math.IsNaN(r.cpuPercent) || math.IsInf(r.cpuPercent, 0) {
				t.Fatalf("row %d: cpu %v from %q, want finite non-negative", i, r.cpuPercent, out)
			}
			// RSS is the ps KiB column scaled, saturating: never a
			// wrapped small count, so a huge column reports the
			// ceiling rather than a plausible-looking residue.
			if r.rss%bytesPerKiB != 0 && r.rss != math.MaxUint64 {
				t.Fatalf("row %d: rss %d from %q is not a whole KiB count or the saturated maximum", i, r.rss, out)
			}
			if p := ExtractPort(r.args); p != 0 && (p < 1 || p > 65535) {
				t.Fatalf("row %d: ExtractPort(%q) = %d, outside the TCP port range", i, r.args, p)
			}
			if r.port != 0 && (r.port < 1 || r.port > 65535) {
				t.Fatalf("row %d: annotated port %d from %q", i, r.port, out)
			}
			if r.engine != "" && r.defPort != 0 && (r.defPort < 1 || r.defPort > 65535) {
				t.Fatalf("row %d: engine %q default port %d from %q", i, r.engine, r.defPort, out)
			}
		}
		if again := parseDarwinProcesses(out); !slices.EqualFunc(again, list, func(a, b raw) bool {
			return a.pid == b.pid && a.name == b.name && slices.Equal(a.args, b.args) &&
				a.rss == b.rss && a.cpuPercent == b.cpuPercent &&
				a.port == b.port && a.engine == b.engine && a.defPort == b.defPort
		}) {
			t.Fatalf("parseDarwinProcesses(%q) is not deterministic", out)
		}
		// A well-formed row read back through the parser must survive:
		// pid/cpu/rss/name/args re-spelled as a ps line parse to the
		// same retained process (CPU at ps's one-decimal spelling is
		// not asserted bit-exact; pid, name and argv are).
		for i, r := range list {
			if !utf8.ValidString(r.name) || strings.ContainsAny(r.name, " \t\n") {
				t.Fatalf("row %d: name %q from %q is not one valid token", i, r.name, out)
			}
			line := strconv.Itoa(r.pid) + " 0 1 " + strings.Join(r.args, " ")
			back := parseDarwinProcesses(line + "\n")
			if len(back) != 1 || back[0].pid != r.pid || !slices.Equal(back[0].args, r.args) {
				t.Fatalf("row %d: re-spelled %q parsed to %+v, want pid %d args %q", i, line, back, r.pid, r.args)
			}
		}
	})
}
