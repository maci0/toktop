package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/maci0/toktop/agentusage"
	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
	"github.com/maci0/toktop/internal/remote"
	"github.com/maci0/toktop/internal/selfupdate"
	"github.com/maci0/toktop/internal/ui"
)

type failedOutput struct{}

func (failedOutput) Write([]byte) (int, error) {
	return 0, errors.New("output unavailable")
}

func TestOutputFailures(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(io.Writer) int
	}{
		{"help", func(w io.Writer) int { return runHelp(w, nil) }},
		{"version help", func(w io.Writer) int { return runVersion(w, []string{"--help"}) }},
		{"version", func(w io.Writer) int { return runVersion(w, nil) }},
		{"update help", func(w io.Writer) int { return runUpdate(context.Background(), w, []string{"--help"}) }},
		{"update version", func(w io.Writer) int { return runUpdate(context.Background(), w, []string{"--version"}) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var code int
			stderr := captureStderr(t, func() { code = tt.run(failedOutput{}) })
			if code != 1 || !strings.Contains(stderr, "write stdout: output unavailable") {
				t.Fatalf("code = %d, stderr = %q; want 1 and output error", code, stderr)
			}
		})
	}
}

// The help screen promises exit 0 "including a reader such as head closing
// stdout early". Go's runtime re-raises SIGPIPE with its default disposition
// for a write to stdout, so a reader that exits before the write returned
// killed toktop with signal 13 (141 to a shell) and the documented contract
// never held. This drives the real binary through a shell pipeline, which is
// the only way to observe the signal.
func TestPipingToAnEarlyExitingReaderExitsZero(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no /bin/true to close the pipe early on Windows")
	}
	bin := filepath.Join(t.TempDir(), "toktop")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	for _, args := range [][]string{
		{"version"},
		{"--help"},
		{"--version"},
		{"update", "--help"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			// PIPESTATUS[0] is toktop's status; a bare pipeline would report
			// the reader's, which is always 0 and would prove nothing.
			script := `"` + bin + `" ` + strings.Join(args, " ") + ` | true; exit ${PIPESTATUS[0]}`
			out, err := exec.Command("bash", "-c", script).CombinedOutput()
			if err != nil {
				t.Fatalf("%s | true = %v, want exit 0\n%s", script, err, out)
			}
		})
	}
}

// A --help/--version beside an unknown flag answers in the caller's
// format: with -o json a failed write to that screen is the JSON failure
// envelope as the last stderr line, exactly as the plain spelled-out
// rescue answers without one.
func TestExplicitHelpWriteFailureUsesCallerFormat(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "toktop")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	// A read end of a pipe as stdout: every write fails EBADF, so each
	// spelling reaches its write-failure report.
	bad, otherEnd, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer bad.Close()
	defer otherEnd.Close()
	for _, args := range [][]string{
		{"-o", "json", "--help", "--bogus"},
		{"-o", "json", "--bogus", "--version"},
		{"-o", "json", "snapshot", "--help", "--bogus"},
	} {
		cmd := exec.Command(bin, args...)
		cmd.Stdout = bad
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != exitFailure {
			t.Fatalf("%v exit = %v, want %d\nstderr: %s", args, err, exitFailure, stderr.String())
		}
		var doc struct {
			Error struct {
				Kind string `json:"kind"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(lastLine(stderr.String())), &doc); err != nil {
			t.Fatalf("%v last stderr line is not the envelope: %v\n%s", args, err, stderr.String())
		}
		if doc.Error.Kind != "failure" {
			t.Errorf("%v kind = %q, want failure", args, doc.Error.Kind)
		}
	}
}

func TestOutputStatusBrokenPipe(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"epipe", syscall.EPIPE},
		{"closed pipe", io.ErrClosedPipe},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var code int
			stderr := captureStderr(t, func() { code = outputStatus(tt.err) })
			if code != 0 || stderr != "" {
				t.Fatalf("code = %d, stderr = %q; want 0 and no stderr", code, stderr)
			}
		})
	}
}

func TestUpdateErrorOmitsHomeDirectory(t *testing.T) {
	home := filepath.Join(t.TempDir(), "private-user")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("home", home)
	self := filepath.Join(home, "bin", "toktop")
	tmp := filepath.Join(home, "bin", ".toktop-update-123")
	for _, tc := range []struct {
		name string
		err  error
		want string
		code int
	}{
		{"create", fmt.Errorf("cannot write next to %s: %w", self,
			&os.PathError{Op: "open", Path: tmp, Err: os.ErrPermission}),
			"cannot write next to " + filepath.Join("~", "bin", "toktop") + ": open " + filepath.Join("~", "bin", ".toktop-update-123") + ": permission denied", 1},
		{"rename", fmt.Errorf("cannot replace %s: %w", self,
			&os.LinkError{Op: "rename", Old: tmp, New: self, Err: os.ErrPermission}),
			"cannot replace " + filepath.Join("~", "bin", "toktop") + ": rename " + filepath.Join("~", "bin", ".toktop-update-123") + " " + filepath.Join("~", "bin", "toktop") + ": permission denied", 1},
		{"ordinary", errors.New("checksum mismatch"), "checksum mismatch", 1},
		{"canceled", fmt.Errorf("download: %w", context.Canceled), "interrupted", 130},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			got := captureStderr(t, func() { code = updateErrMode("text", "update failed", tc.err) })
			if code != tc.code || !strings.Contains(got, tc.want) {
				t.Errorf("code = %d, stderr = %q; want %d and %q", code, got, tc.code, tc.want)
			}
			if strings.Contains(got, home) || strings.Contains(got, "private-user") {
				t.Errorf("update diagnostic contains home directory: %q", got)
			}
		})
	}
}

func TestRunOnceOutput(t *testing.T) {
	t.Setenv("TOKTOP_COLUMNS", "120")
	t.Setenv("TOKTOP_LINES", "38")
	for _, plain := range []bool{false, true} {
		t.Run(strconv.FormatBool(plain), func(t *testing.T) {
			cfg := ui.Config{Version: "test", PollEvery: time.Second}
			snap := core.Snapshot{Uptime: 7 * time.Second}
			var out bytes.Buffer
			for _, w := range []io.Writer{&out, failedOutput{}} {
				ch := make(chan core.Snapshot, 1)
				ch <- snap
				var code int
				stderr := captureStderr(t, func() {
					code = runOnce(context.Background(), w, cfg, ch, 1, plain, false)
				})
				if w == &out {
					if code != 0 || stderr != "" {
						t.Fatalf("code = %d, stderr = %q; want 0 and silence", code, stderr)
					}
					// What runOnce owes this test is a rendered frame, a write
					// that fits the columns, and the newline terminating it.
					// The frame body is the ui package's, covered there.
					got := out.String()
					if !strings.HasSuffix(got, "\n") {
						t.Fatalf("stdout = %q, want the frame and a trailing newline", got)
					}
					frame := strings.TrimSuffix(got, "\n")
					if strings.TrimSpace(frame) == "" {
						t.Fatalf("stdout = %q, want a rendered frame", got)
					}
					for i, line := range strings.Split(frame, "\n") {
						// Cells, not runes: every cap in the plain report is
						// stated in cells (ui.shorten counts visible cells and
						// gives CJK and emoji their real width), so a rune
						// count both waved a wide line past this assertion and
						// disagreed with the frame about the contract itself.
						if n := lipgloss.Width(line); n > 120 {
							t.Errorf("stdout line %d is %d columns, want at most 120", i+1, n)
						}
					}
				} else if code != 1 || !strings.Contains(stderr, "write stdout: output unavailable") {
					t.Fatalf("code = %d, stderr = %q; want 1 and output error", code, stderr)
				}
			}
		})
	}
}

// --json replaces the frame with the snapshot itself, and what lands on
// stdout has to parse: the mode exists for a script reading it, so a valid
// object (and nothing else) is the contract.
func TestRunOnceJSON(t *testing.T) {
	cfg := ui.Config{Version: "test", PollEvery: time.Second}
	snap := core.Snapshot{
		Uptime: 7 * time.Second,
		Providers: []core.ProviderSnapshot{
			{Label: "engine-a", Addr: "127.0.0.1:8000", OK: true, OutTokPS: 12.5},
			{Label: "engine-b", Addr: "127.0.0.1:8001"},
		},
	}
	ch := make(chan core.Snapshot, 1)
	ch <- snap
	var out bytes.Buffer
	var code int
	stderr := captureStderr(t, func() {
		code = runOnce(context.Background(), &out, cfg, ch, 1, false, true)
	})
	if code != 0 || stderr != "" {
		t.Fatalf("code = %d, stderr = %q; want 0 and silence", code, stderr)
	}
	var got struct {
		Version   string `json:"version"`
		EnginesUp int    `json:"engines_up"`
		Engines   []struct {
			Label    string  `json:"label"`
			OK       bool    `json:"ok"`
			OutTokPS float64 `json:"out_tok_per_s"`
		} `json:"engines"`
		Agents []any `json:"agents"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\n%s", err, out.String())
	}
	if got.Version != "test" || got.EnginesUp != 1 || len(got.Engines) != 2 {
		t.Fatalf("decoded %+v, want version test, 1 engine up and 2 engines", got)
	}
	if got.Engines[0].Label != "engine-a" || !got.Engines[0].OK || got.Engines[0].OutTokPS != 12.5 {
		t.Fatalf("decoded engine[0] = %+v, want engine-a up at 12.5 tok/s", got.Engines[0])
	}
	if got.Agents == nil || len(got.Agents) != 0 {
		t.Errorf("agents = %v, want an empty list so jq '.agents[]' does not fail", got.Agents)
	}
}

func TestResolveVersion(t *testing.T) {
	tests := []struct {
		stamped, module, want string
	}{
		{stamped: "0.5.0", module: "v9.9.9", want: "0.5.0"}, // release ldflags
		{stamped: "v0.5.0", module: "", want: "0.5.0"},      // tag spelling
		{stamped: "dev", module: "v0.5.0", want: "dev"},     // make build
		{stamped: "dev", module: "(devel)", want: "dev"},
		{stamped: "", module: "v0.5.0", want: "0.5.0"}, // go install @v0.5.0
		{stamped: "", module: "(devel)", want: "dev"},  // go build, no vcs version
		{stamped: "", module: "", want: "dev"},
	}
	for _, tt := range tests {
		if got := resolveVersion(tt.stamped, tt.module); got != tt.want {
			t.Errorf("resolveVersion(%q, %q) = %q, want %q", tt.stamped, tt.module, got, tt.want)
		}
	}
}

// Unstamped binaries used to report 0.1.0, which is a real tag. go test of
// this tree must not impersonate that release.
func TestVersionIsNotTheFirstReleaseTag(t *testing.T) {
	if version == "0.1.0" {
		t.Fatalf("version = %q; unstamped builds must not report the v0.1.0 tag", version)
	}
}

func TestValidateFlags(t *testing.T) {
	tests := []struct {
		name      string
		once      bool
		interval  time.Duration
		probeSecs int
		frames    int
		wantErr   string
	}{
		{name: "defaults are valid", interval: time.Second, frames: 2},
		{name: "probe off is zero, not negative", interval: time.Second, probeSecs: 0},
		{name: "negative interval rejected", interval: -time.Second, wantErr: "--interval"},
		{name: "zero interval rejected", interval: 0, wantErr: "--interval"},
		{name: "bare-number nanoseconds rejected", interval: time.Nanosecond, wantErr: "nanoseconds"},
		{name: "below floor rejected", interval: intervalMin - time.Millisecond, wantErr: "--interval"},
		{name: "floor accepted", interval: intervalMin},
		{name: "cap accepted", interval: intervalMax},
		{name: "above cap rejected", interval: intervalMax + time.Second, wantErr: "--interval"},
		{name: "negative probe rejected", interval: time.Second, probeSecs: -5, wantErr: "--probe"},
		{name: "probe at cap accepted", interval: time.Second, probeSecs: probeSecsMax},
		{name: "probe above cap rejected", interval: time.Second, probeSecs: probeSecsMax + 1, wantErr: "--probe"},
		{name: "frames unchecked without --once", interval: time.Second, frames: 0},
		{name: "zero frames with --once rejected", once: true, interval: time.Second, frames: 0, wantErr: "--frames"},
		{name: "negative frames with --once rejected", once: true, interval: time.Second, frames: -1, wantErr: "--frames"},
		{name: "frames at history length accepted", once: true, interval: time.Second, frames: core.HistoryLen},
		{name: "frames above history length rejected", once: true, interval: time.Second, frames: core.HistoryLen + 1, wantErr: "--frames"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateFlags(tt.once, tt.interval, tt.probeSecs, tt.frames)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateFlags() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateFlags() = %v, want error mentioning %q", err, tt.wantErr)
			}
		})
	}
}

// captureStderr runs f with stderr redirected and returns what it printed.
func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = old }()
	// The pipe holds roughly 64 KiB. Reading only after f returns wedges the
	// whole suite on any help screen that outgrows the buffer, so drain it
	// concurrently.
	out := make(chan string, 1)
	go func() {
		b, err := io.ReadAll(r)
		if err != nil {
			out <- ""
			return
		}
		out <- string(b)
	}()
	f()
	w.Close()
	s := <-out
	r.Close()
	return s
}

func captureWarnUnknownEnv(t *testing.T) string {
	t.Helper()
	return captureStderr(t, warnUnknownEnv)
}

// isolateToktopEnv unsets every TOKTOP_* variable so silence assertions do
// not depend on the caller's environment.
func isolateToktopEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, val, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, "TOKTOP_") {
			continue
		}
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Setenv(name, val) })
	}
}

func TestWarnUnknownEnv(t *testing.T) {
	isolateToktopEnv(t)
	t.Run("known variables pass silently", func(t *testing.T) {
		t.Setenv("TOKTOP_BEARER", "x")
		t.Setenv("TOKTOP_SSH_PASSWORD", "x")
		t.Setenv("TOKTOP_COLUMNS", "80")
		t.Setenv("TOKTOP_LINES", "24")
		t.Setenv("TOKTOP_LOG_LEVEL", "warn")
		t.Setenv("TOKTOP_SCREENSHOT_FONT", "/tmp/Meslo.ttf")
		if got := captureWarnUnknownEnv(t); got != "" {
			t.Fatalf("warnUnknownEnv() printed %q, want silence", got)
		}
	})
	t.Run("misspelled variable is named", func(t *testing.T) {
		t.Setenv("TOKTOP_BEARE", "x") // typo: must not be swallowed
		got := captureWarnUnknownEnv(t)
		if !strings.Contains(got, "TOKTOP_BEARE") {
			t.Fatalf("warnUnknownEnv() printed %q, want mention of TOKTOP_BEARE", got)
		}
	})
	t.Run("unrelated variables ignored", func(t *testing.T) {
		t.Setenv("OTHER_VAR", "x")
		if got := captureWarnUnknownEnv(t); got != "" {
			t.Fatalf("warnUnknownEnv() printed %q, want silence", got)
		}
	})
	t.Run("several names come out sorted", func(t *testing.T) {
		t.Setenv("TOKTOP_ZULU", "x")
		t.Setenv("TOKTOP_ALPHA", "x")
		got := captureWarnUnknownEnv(t)
		want := "TOKTOP_ALPHA, TOKTOP_ZULU"
		if !strings.Contains(got, want) {
			t.Fatalf("warnUnknownEnv() printed %q, want %q in that order", got, want)
		}
	})
}

func TestWarnMisspelledEnv(t *testing.T) {
	isolateToktopEnv(t)
	t.Run("a dropped character is named with the variable it should have been", func(t *testing.T) {
		t.Setenv("GAUNTLET_HOM", "/srv/gauntlet")
		got := captureWarnUnknownEnv(t)
		want := "$GAUNTLET_HOM is not read; did you mean $GAUNTLET_HOME?"
		if !strings.Contains(got, want) {
			t.Fatalf("warnUnknownEnv() printed %q, want %q", got, want)
		}
	})
	t.Run("a transposed pair is named", func(t *testing.T) {
		t.Setenv("XDG_DATA_HMOE", "/data")
		got := captureWarnUnknownEnv(t)
		if !strings.Contains(got, "$XDG_DATA_HMOE is not read; did you mean $XDG_DATA_HOME?") {
			t.Fatalf("warnUnknownEnv() printed %q, want the XDG_DATA_HOME suggestion", got)
		}
	})
	t.Run("a secret read by another program is named too", func(t *testing.T) {
		t.Setenv("OMNIROUTE_API_KY", "secret")
		got := captureWarnUnknownEnv(t)
		// The suggestion names the variable, never the value: this is a line
		// read over a stranger's shoulder and pasted into an issue.
		if !strings.Contains(got, "$OMNIROUTE_API_KY is not read; did you mean $OMNIROUTE_API_KEY?") {
			t.Fatalf("warnUnknownEnv() printed %q, want the OMNIROUTE_API_KEY suggestion", got)
		}
		if strings.Contains(got, "secret") {
			t.Fatalf("warnUnknownEnv() printed %q, which carries the token's value", got)
		}
	})
	t.Run("every variable this build reads passes silently", func(t *testing.T) {
		for _, name := range nearMissNames() {
			t.Setenv(name, "x")
		}
		if got := captureWarnUnknownEnv(t); got != "" {
			t.Fatalf("warnUnknownEnv() printed %q, want silence", got)
		}
	})
	t.Run("unrelated names are left to the program that reads them", func(t *testing.T) {
		// The names a shell, a CI runner or a desktop session exports. A
		// near-miss rule that reached any of them would train an operator to
		// ignore the line that names a real misspelling.
		for _, name := range []string{
			"PATH", "HOME", "EDITOR", "TERM", "LANG", "PWD", "USER", "SHELL",
			"CI", "GITHUB_ACTIONS", "GITHUB_WORKFLOW", "GITHUB_RUN_ID",
			"SSH_AGENT_PID", "SSH_CONNECTION", "COLUMNS", "LINES",
			"XDG_SESSION_TYPE", "XDG_RUNTIME_DIR", "XDG_CURRENT_DESKTOP",
			"LD_LIBRARY_PATH", "NO_PROXY", "HTTP_PROXY", "GIT_COMMITTER_NAME",
		} {
			t.Setenv(name, "x")
		}
		if got := captureWarnUnknownEnv(t); got != "" {
			t.Fatalf("warnUnknownEnv() printed %q, want silence", got)
		}
	})
	t.Run("a short multibyte name does not reach the pass on byte length", func(t *testing.T) {
		// Four runes behind eight bytes: the gate is runes, the unit
		// editDistance counts in, so a two-byte-letter name of four
		// characters stays out of an eight-character pass.
		t.Setenv("\u00e9\u00e9\u00e9\u00e9", "x")
		if got := captureWarnUnknownEnv(t); got != "" {
			t.Fatalf("warnUnknownEnv() printed %q for a four-rune name, want silence", got)
		}
	})
	t.Run("a name equally close to two variables is not guessed at", func(t *testing.T) {
		// ALPHA and ALHPA differ from both names below by one edit, so there
		// is no single variable the name is a misspelling of.
		if got, ok := nearestName("ALHPA", []string{"ALPHA", "ALHHA"}); ok {
			t.Fatalf("nearestName() = %q, true; want no name for an ambiguous near-miss", got)
		}
	})
	t.Run("the closest of several candidates wins", func(t *testing.T) {
		got, ok := nearestName("GITHUB_TOKE", []string{"GITHUB_TOKEN", "TOKTOP_BEARER"})
		if !ok || got != "GITHUB_TOKEN" {
			t.Fatalf("nearestName() = %q, %t; want GITHUB_TOKEN, true", got, ok)
		}
		if _, ok := nearestName("SOMETHING_ELSE", []string{"GITHUB_TOKEN"}); ok {
			t.Fatal("nearestName() reported a near-miss for an unrelated name")
		}
	})
}

func TestEditDistance(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want int
	}{
		{a: "XDG_DATA_HOME", b: "XDG_DATA_HOME", want: 0},
		{a: "GAUNTLET_HOME", b: "GAUNTLET_HOM", want: 1},
		{a: "XDG_DATA_HOME", b: "XDG_DATA_HMOE", want: 1}, // transposition is one edit
		{a: "XDG_DATA_HOME", b: "XDG_DATAHOM", want: 2},   // two dropped characters
		{a: "XDG_DATA_HOME", b: "XDG_DAT_HOME", want: 1},
		{a: "GITHUB_TOKEN", b: "GITHUB_TOKN", want: 1},
		{a: "GITHUB_TOKEN", b: "GITHUB_TOKENN", want: 1},
		{a: "GITHUB_TOKEN", b: "GITHUB_TOKE", want: 1},
		{a: "", b: "ABC", want: 3},
		{a: "ABC", b: "", want: 3},
	} {
		if got := editDistance(tt.a, tt.b); got != tt.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestFrameEnv(t *testing.T) {
	t.Run("trimmed value is used", func(t *testing.T) {
		t.Setenv("TOKTOP_COLUMNS", " 120 ")
		n, set, err := frameEnv("TOKTOP_COLUMNS", frameColumnsMin, frameColumnsMax)
		if err != nil || !set || n != 120 {
			t.Fatalf("frameEnv() = %d, %v, %v, want 120, true, nil", n, set, err)
		}
	})
	t.Run("unset is not set", func(t *testing.T) {
		t.Setenv("TOKTOP_COLUMNS", "")
		n, set, err := frameEnv("TOKTOP_COLUMNS", frameColumnsMin, frameColumnsMax)
		if err != nil || set || n != 0 {
			t.Fatalf("frameEnv() = %d, %v, %v, want 0, false, nil", n, set, err)
		}
	})
}

func TestValidateOnceEnv(t *testing.T) {
	tests := []struct {
		name    string
		columns string
		lines   string
		wantErr string // empty means silence expected
	}{
		{name: "unset passes"},
		{name: "empty means unset", columns: "", lines: ""},
		{name: "whitespace only means unset", columns: "  ", lines: "\t"},
		{name: "typical values pass", columns: "120", lines: "38"},
		{name: "floors accepted", columns: "41", lines: "21"},
		{name: "caps accepted", columns: strconv.Itoa(frameColumnsMax), lines: strconv.Itoa(frameLinesMax)},
		{name: "whitespace trimmed", columns: " 120 ", lines: " 38 "},
		{name: "below floor rejected", columns: "40", wantErr: "TOKTOP_COLUMNS"},
		{name: "above cap rejected", columns: strconv.Itoa(frameColumnsMax + 1), wantErr: "TOKTOP_COLUMNS"},
		{name: "lines above cap rejected", lines: strconv.Itoa(frameLinesMax + 1), wantErr: "TOKTOP_LINES"},
		{name: "not a number rejected", lines: "full-hd", wantErr: "TOKTOP_LINES"},
		{name: "negative rejected", columns: "-1", wantErr: "TOKTOP_COLUMNS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TOKTOP_COLUMNS", tt.columns)
			t.Setenv("TOKTOP_LINES", tt.lines)
			err := validateOnceEnv()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateOnceEnv() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateOnceEnv() = %v, want error mentioning %q", err, tt.wantErr)
			}
		})
	}
}

// A GAUNTLET_HOME that cannot be used is named at startup under --agents:
// nothing else would report it, and the agents.json it names is never read.
func TestWarnIgnoredGauntletHome(t *testing.T) {
	// t.TempDir is absolute on every platform; a hand-built "/srv/gauntlet"
	// is drive-relative on Windows, where the warning is then correct.
	populated := t.TempDir()
	if err := os.WriteFile(filepath.Join(populated, "agents.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		agents     bool
		gauntlet   string
		wantStderr string
	}{
		{name: "unset passes", agents: true},
		{name: "absolute with definitions passes", agents: true, gauntlet: populated},
		{name: "absolute without definitions is named", agents: true, gauntlet: t.TempDir(), wantStderr: "no agent definitions"},
		{name: "relative is named", agents: true, gauntlet: "gauntlet", wantStderr: "$GAUNTLET_HOME"},
		{name: "not read without agents", gauntlet: "gauntlet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("GAUNTLET_HOME", tt.gauntlet)
			got := captureStderr(t, func() { warnIgnoredGauntletHome(tt.agents) })
			if tt.wantStderr == "" {
				if got != "" {
					t.Fatalf("warnIgnoredGauntletHome() printed %q, want silence", got)
				}
				return
			}
			if !strings.Contains(got, tt.wantStderr) {
				t.Fatalf("warnIgnoredGauntletHome() printed %q, want mention of %q", got, tt.wantStderr)
			}
		})
	}
}

// An XDG base directory that cannot be used is named at startup wherever it
// would have been read: the same rule GAUNTLET_HOME follows, applied to the
// variables that otherwise fall back to a default directory in silence.
func TestWarnIgnoredXDGHome(t *testing.T) {
	// t.TempDir is absolute on every platform; a hand-built "/srv/xdg" is
	// drive-relative on Windows, where the warning is then correct.
	abs := t.TempDir()
	kimiHome := t.TempDir()
	if err := os.Mkdir(filepath.Join(kimiHome, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		opencodeDB bool
		sshTarget  bool
		agents     bool
		dataHome   string
		dbPath     string
		configHome string
		kimiHome   string
		wantStderr []string
	}{
		{name: "unset passes", opencodeDB: true, sshTarget: true, agents: true},
		{name: "absolute passes", opencodeDB: true, sshTarget: true, agents: true, dataHome: abs, configHome: abs, kimiHome: kimiHome},
		{name: "relative data home is named", opencodeDB: true, dataHome: "share", wantStderr: []string{"$XDG_DATA_HOME", "each agent's working directory"}},
		{name: "absolute database bypasses data home", opencodeDB: true, dataHome: "share", dbPath: filepath.Join(abs, "custom.db"), wantStderr: []string{"$OPENCODE_DB", "$XDG_DATA_HOME", "not read"}},
		{name: "absolute database with absolute data home names data home unread", opencodeDB: true, dataHome: abs, dbPath: filepath.Join(abs, "custom.db"), wantStderr: []string{"$OPENCODE_DB", "$XDG_DATA_HOME", "not read"}},
		{name: "memory database bypasses data home and is named", opencodeDB: true, dataHome: "share", dbPath: ":memory:", wantStderr: []string{"$OPENCODE_DB", ":memory:"}},
		{name: "relative config home is named", sshTarget: true, configHome: "cfg", wantStderr: []string{"$XDG_CONFIG_HOME"}},
		{name: "relative kimi home is named", agents: true, kimiHome: "kimi", wantStderr: []string{"$KIMI_CODE_HOME"}},
		{
			name: "both are named", opencodeDB: true, sshTarget: true,
			dataHome: "share", configHome: "cfg", wantStderr: []string{"$XDG_DATA_HOME", "$XDG_CONFIG_HOME"},
		},
		// Readers trim ASCII only: a U+2003-only XDG_DATA_HOME is set
		// (relative), so the Windows data-dir probe is not consulted and
		// the probe warning must stay silent on every platform.
		{name: "unicode-space data home is set, not the probe fallback", opencodeDB: true, dataHome: "\u2003", wantStderr: []string{"$XDG_DATA_HOME", "each agent's working directory"}},
		{name: "data home unread without the opencode database", sshTarget: true, dataHome: "share"},
		{name: "config home unread without an ssh target", opencodeDB: true, configHome: "cfg"},
		{name: "kimi home unread without --agents", kimiHome: "kimi"},
		// An absolute home with no sessions under it is named the way
		// GAUNTLET_HOME names a missing agents.json: kimi never ran there, and
		// every session would read as an agent producing no tokens. t.TempDir
		// is absolute on every platform and exists with no sessions, so it is
		// the missing-store case without a hand-built path.
		{name: "absolute kimi home with no store is named", agents: true, kimiHome: abs, wantStderr: []string{"$KIMI_CODE_HOME"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", tt.dataHome)
			t.Setenv("OPENCODE_DB", tt.dbPath)
			t.Setenv("XDG_CONFIG_HOME", tt.configHome)
			t.Setenv("KIMI_CODE_HOME", tt.kimiHome)
			got := captureStderr(t, func() { warnIgnoredXDGHome(tt.opencodeDB, tt.sshTarget, tt.agents) })
			if len(tt.wantStderr) == 0 {
				if got != "" {
					t.Fatalf("warnIgnoredXDGHome() printed %q, want silence", got)
				}
				return
			}
			for _, want := range tt.wantStderr {
				if !strings.Contains(got, want) {
					t.Fatalf("warnIgnoredXDGHome() printed %q, want mention of %q", got, want)
				}
			}
		})
	}
}

// The warning a relative XDG_CONFIG_HOME prints has to name the consequence
// that follows on this platform. A store with a home to fall back to reads one;
// the host-key store resolves through os.UserConfigDir, which refuses a
// relative XDG_CONFIG_HOME outright on Linux, so there is no store at all and
// every connect fails. Promising a default directory that does not exist sends
// the operator after a directory nothing will ever read.
func TestWarnIgnoredXDGHomeNamesTheConsequence(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("KIMI_CODE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "cfg")
	got := captureStderr(t, func() { warnIgnoredXDGHome(false, true, false) })
	if store := remote.HostKeyStorePath(); store == "" {
		if !strings.Contains(got, "names no host-key store") {
			t.Fatalf("warnIgnoredXDGHome() printed %q, want the no-store consequence the platform actually has", got)
		}
		if strings.Contains(got, "default directory") {
			t.Fatalf("warnIgnoredXDGHome() printed %q, promising a default directory this platform cannot resolve", got)
		}
		return
	}
	if !strings.Contains(got, "default directory") {
		t.Fatalf("warnIgnoredXDGHome() printed %q, want the fallback the platform actually takes", got)
	}
}

// A home the built-in stores cannot be built from is named at startup, next to
// the definitions file that did resolve: without it every compiled-in agent
// reports no tokens and nothing else says why.
func TestWarnIgnoredUserHome(t *testing.T) {
	t.Run("absolute home is silent", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home) // os.UserHomeDir on windows
		if got := captureStderr(t, func() { warnIgnoredUserHome() }); got != "" {
			t.Fatalf("warnIgnoredUserHome() printed %q, want silence", got)
		}
	})

	t.Run("relative home is named", func(t *testing.T) {
		t.Setenv("HOME", filepath.Join("relative", "home"))
		t.Setenv("USERPROFILE", filepath.Join("relative", "home"))
		got := captureStderr(t, func() { warnIgnoredUserHome() })
		if !strings.Contains(got, "not an absolute path") || !strings.Contains(got, "default home-based agent stores") {
			t.Fatalf("warnIgnoredUserHome() printed %q, want the relative home named", got)
		}
	})

	t.Run("unlocatable home is named", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		got := captureStderr(t, func() { warnIgnoredUserHome() })
		if !strings.Contains(got, "cannot be located") {
			t.Fatalf("warnIgnoredUserHome() printed %q, want the cause named", got)
		}
	})
}

// writeAgentsJSON points GAUNTLET_HOME at a temp dir holding the given file
// body ("" writes nothing, leaving agents.json absent).
func writeAgentsJSON(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		path := filepath.Join(dir, "agents.json")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadAgentDefs(t *testing.T) {
	// The registry is process-wide, so a definition loaded here outlives the
	// subtest that loaded it and a second run would pass on the first run's
	// leftover. Each run starts from the definitions compiled into the build.
	t.Cleanup(agentusage.ResetDefinitions)

	t.Run("missing file is silent", func(t *testing.T) {
		t.Setenv("GAUNTLET_HOME", writeAgentsJSON(t, ""))
		if err := loadAgentDefs(); err != nil {
			t.Fatalf("loadAgentDefs() = %v, want nil for an absent agents.json", err)
		}
	})

	t.Run("malformed file aborts startup naming the file", func(t *testing.T) {
		t.Setenv("GAUNTLET_HOME", writeAgentsJSON(t, "{oops"))
		err := loadAgentDefs()
		if err == nil {
			t.Fatal("loadAgentDefs() = nil, want an error for a malformed agents.json")
		}
		if !errors.Is(err, agentusage.ErrInvalidDefinitions) {
			t.Fatalf("loadAgentDefs() = %v, want ErrInvalidDefinitions", err)
		}
		if !strings.Contains(err.Error(), "agents.json") {
			t.Fatalf("loadAgentDefs() = %v, want the file named", err)
		}
	})

	t.Run("valid file loads quietly", func(t *testing.T) {
		t.Setenv("GAUNTLET_HOME", writeAgentsJSON(t,
			`{"deftest-agent":{"usage":{"roots":["~/.deftest/sessions"]}}}`))
		if err := loadAgentDefs(); err != nil {
			t.Fatalf("loadAgentDefs() = %v, want nil", err)
		}
		if !slices.Contains(agentusage.Agents(), "deftest-agent") {
			t.Fatalf("defined agent missing from %v", agentusage.Agents())
		}
	})

	t.Run("an unread usage key is named, not refused", func(t *testing.T) {
		t.Setenv("GAUNTLET_HOME", writeAgentsJSON(t,
			`{"deftest-agent":{"usage":{"roots":["~/.deftest/sessions"],"sufix":".jsonl"}}}`))
		var err error
		got := captureStderr(t, func() { err = loadAgentDefs() })
		if err != nil {
			t.Fatalf("loadAgentDefs() = %v, want nil: an unknown key is a version this build is older than", err)
		}
		if !strings.Contains(got, "deftest-agent: sufix") {
			t.Fatalf("loadAgentDefs() printed %q, want the unknown key named", got)
		}
		if !strings.Contains(got, "header_cwd") {
			t.Fatalf("loadAgentDefs() printed %q, want the keys this build reads", got)
		}
	})

	t.Run("no home directory is an error, not a silent skip", func(t *testing.T) {
		t.Setenv("GAUNTLET_HOME", "")
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		err := loadAgentDefs()
		if err == nil {
			t.Fatal("loadAgentDefs() = nil, want an error when the home directory cannot be found")
		}
		if !strings.Contains(err.Error(), "home directory") {
			t.Fatalf("loadAgentDefs() = %v, want the cause named", err)
		}
	})
}

func TestUsage(t *testing.T) {
	var buf strings.Builder
	usage(&buf)
	got := buf.String()
	for _, want := range []string{
		"toktop -",             // what the tool is
		"Usage:",               // invocation line
		"[ssh://user@host ...", // positional targets documented
		"toktop help",          // git-style help command
		"toktop version",       // git-style version command
		"help [update|version|completion|schema|snapshot|dashboard|help]", // every topic help answers
		"Examples:",           // worked examples section
		"-demo",               // generated flag docs survive
		"-interval",           // PrintDefaults, not just the examples
		"-add",                // repeatable backend flag
		"1s or 500ms",         // --interval names the duration format
		"min 50ms",            // --interval floor (bare numbers are nanoseconds)
		"OMNIROUTE_API_KEY",   // env fallbacks named
		"--add",               // http(s) leftovers hint at --add
		"userinfo",            // --add must not embed credentials
		"TOKTOP_SSH_PASSWORD", // ssh URL must not embed a password
		"ssh://[user@]host",   // ssh target shape
		"host:port",           // --ingest listen address shape
		"piping",              // --once is the non-TTY path
		"needs a terminal",    // live dashboard vs --once
		"tty_required",        // exit 4 names the kind
		"Exit codes:",         // the scripting contract
		"130",                 // Ctrl+C
		"stderr",              // status never lands on stdout
		"Environment",         // env table lives in --help, not only the README
		"TOKTOP_LOG_LEVEL",    // the env vars a run actually reads
		"TOKTOP_COLUMNS",      // --once frame overrides
		"a flag always wins",  // flag beats the variable it mirrors
	} {
		if !strings.Contains(got, want) {
			t.Errorf("usage() missing %q", want)
		}
	}
}

// The Environment block names every variable this binary reads, so --help is
// a complete reference on its own. A knob only the README mentions is one a
// user learns by reading source, and a new variable added to the code without
// a row here fails this test rather than shipping undocumented.
//
// Every name a reader in this tree exports is listed by that constant, so a
// rename in agentusage or internal/remote moves the expectation with it rather
// than leaving a row here naming a variable nothing reads.
func TestUsageDocumentsEveryEnvVar(t *testing.T) {
	var buf strings.Builder
	usage(&buf)
	got := buf.String()
	for _, name := range documentedEnvVars() {
		if !strings.Contains(got, name) {
			t.Errorf("usage() Environment block does not document $%s", name)
		}
	}
}

// documentedEnvVars is every environment variable the run reads, named the
// way its reader spells it. The three the program does not own (the GitHub
// token, the ssh-agent socket, the terminal renderer's NO_COLOR) are named
// where they live.
func documentedEnvVars() []string {
	names := []string{
		remote.AgentSockEnv,
		agentusage.GauntletHomeEnv,
		agentusage.XDGDataHomeEnv,
		agentusage.KimiHomeEnv,
		remote.XDGConfigHomeEnv,
		remote.PasswordEnv,
		logcfg.LevelEnv,
		screenshotFontEnv,
		"NO_COLOR",
		// http.ProxyFromEnvironment reads these for toktop update's
		// GitHub fetches (internal/bearer); engine polls go direct by
		// construction there, so the split is documented where the
		// other environment-only readers are.
		"HTTP_PROXY",
		"HTTPS_PROXY",
	}
	names = append(names, selfupdate.TokenEnvVars()...)
	names = append(names, core.LocaleEnvVars()...)
	names = append(names, bearerEnvVars[:]...)
	for _, e := range frameEnvVars {
		names = append(names, e.name)
	}
	return names
}

// Every flag is documented in the same long form the examples, the prose and
// the README use, with its argument word matching the README's flag table.
// Go's PrintDefaults would print "-add value" and a separate "-h" line, which
// read as a different CLI from the rest of the screen.
func TestUsageDocumentsFlagsInLongForm(t *testing.T) {
	var buf strings.Builder
	usage(&buf)
	got := buf.String()

	for _, want := range []string{
		"--add URL", "--bearer TOKEN", "--frames N", "--ingest ADDR",
		"--interval D", "--json", "--probe N", "--seed N", "--ssh-key PATH",
		"--help, -h",
	} {
		if !strings.Contains(got, "\n  "+want+"\n") {
			t.Errorf("usage() flag list missing entry %q", want)
		}
	}
	// The short spelling belongs beside its long form, never as its own entry.
	if strings.Contains(got, "\n  -h\n") {
		t.Error("usage() lists -h as a flag of its own")
	}
	// No entry may fall back to Go's single-dash spelling. Scoped to the flag
	// list, since under `go test` flag.CommandLine also carries the test
	// binary's own --test.* flags.
	for _, line := range strings.Split(flagSection(t, got), "\n") {
		if strings.HasPrefix(line, "  -") && !strings.HasPrefix(line, "  --") {
			t.Errorf("usage() has a single-dash flag entry: %q", line)
		}
	}
}

// defaultDoc appends "(default X)" to every flag whose default is not the
// zero value, so a description that also states the default prints it twice
// and in two spellings ("default on" beside "default true").
func TestFlagDefaultStatedOnce(t *testing.T) {
	registerFlags()
	topFS.VisitAll(func(f *flag.Flag) {
		if strings.Contains(f.Usage, "default") {
			t.Errorf("--%s states its default in the description, which defaultDoc appends again: %q",
				f.Name, f.Usage)
		}
	})
}

// Each flag's description hangs under the flag name by spaces. Go's
// PrintDefaults indents it with a tab, which lands every description on a
// tab stop instead of under the two-space flag column.
func TestFlagDescriptionsIndentWithSpaces(t *testing.T) {
	var buf strings.Builder
	usage(&buf)
	section := flagSection(t, buf.String())
	for _, line := range strings.Split(section, "\n") {
		if strings.HasPrefix(line, "  --") || line == "" {
			continue
		}
		if strings.ContainsRune(line, '\t') {
			t.Errorf("usage() description line is tab-indented: %q", line)
		}
	}
}

// Every wrapped line of the Environment block hangs under the start of the
// description, at the column the two-space name field leaves it: "  " plus
// the 24-wide field. frameEnvHelp built its continuation with a different
// width, so the two rows it generates wrapped two columns further right than
// every row spelled out beside them and read as a nested clause under the
// line above rather than as the rest of the same sentence.
func TestUsageEnvBlockWrapsAtTheDescriptionColumn(t *testing.T) {
	var buf strings.Builder
	usage(&buf)
	_, rest, ok := strings.Cut(buf.String(), "\nEnvironment ")
	if !ok {
		t.Fatal("help has no Environment section")
	}
	// The block ends at the prose paragraph after the last row, which starts
	// at column 0: from there on the screen is Exit codes, not the table.
	section, _, _ := strings.Cut(rest, "\nAn unrecognized TOKTOP_*")
	const want = 26
	inRow := false
	for _, line := range strings.Split(section, "\n") {
		if strings.TrimSpace(line) == "" {
			inRow = false
			continue
		}
		// A row's first line starts with two spaces then the variable name;
		// a wrapped one is indented past the name field. Prose paragraphs in
		// the same block start at column 0 and are left alone.
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			inRow = true
			continue
		}
		if !strings.HasPrefix(line, " ") {
			inRow = false
			continue
		}
		if !inRow {
			continue
		}
		if got := len(line) - len(strings.TrimLeft(line, " ")); got != want {
			t.Errorf("usage() Environment row wraps to column %d, want %d: %q", got, want, line)
		}
	}
}

// A parse failure must name the flag the way the help screen and the README
// spell it. The flag package reports its own single-dash form, which is not
// the spelling shown anywhere else and reads as a different flag.
func TestFlagParseErrorUsesLongForm(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			name: "unknown flag",
			in:   "flag provided but not defined: -bogus",
			want: "flag provided but not defined: --bogus",
		},
		{
			name: "unparseable value",
			in:   `invalid value "1" for flag -interval: parse error`,
			want: `invalid value "1" for flag --interval: parse error`,
		},
		{
			name: "non-boolean value for a boolean",
			in:   `invalid boolean value "x" for -demo: parse error`,
			want: `invalid boolean value "x" for flag --demo: parse error`,
		},
		{
			name: "missing value",
			in:   "flag needs an argument: -ingest",
			want: "flag needs an argument: --ingest",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := flagParseError(errors.New(tc.in)); got != tc.want {
				t.Errorf("flagParseError(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// A single-letter alias the user typed keeps its single dash: "-h" is how it
// was written, and "---h" would name a flag that does not exist.
func TestLongFlagKeepsOneLetterAlias(t *testing.T) {
	if got := longFlag("-h"); got != "--h" {
		t.Errorf("longFlag(-h) = %q, want %q", got, "--h")
	}
}

// A flag that belongs to a subcommand is answered with the command line that
// would work, the way a misplaced subcommand word is.
func TestSubcommandFlagHintNamesTheSubcommand(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			name: "update flag, long spelling",
			in:   "flag provided but not defined: --check",
			want: " (toktop update --check)",
		},
		{
			name: "update flag, the single-dash spelling the package also parses",
			in:   "flag provided but not defined: -repo",
			want: " (toktop update --repo owner/name)",
		},
		{
			name: "a typo is not a misplaced flag",
			in:   "flag provided but not defined: --chek",
			want: "",
		},
		{
			name: "a flag the top level does declare",
			in:   "flag provided but not defined: --demo",
			want: "",
		},
		{
			name: "a failure that is not an unknown flag",
			in:   `invalid value "abc" for flag -frames: parse error`,
			want: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// subcommandFlagHint takes a bare name; unknownFlagName pulls it
			// out of the package's message and returns "" for every other
			// parse failure, which is the "a failure that is not an unknown
			// flag" case asking the same question with no name to answer.
			got := subcommandFlagHint(unknownFlagName(errors.New(tc.in)))
			if got != tc.want {
				t.Errorf("subcommandFlagHint(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// A value the flag package rejected as unparseable is told what it should have
// been. "parse error" names neither the expectation nor a value that would
// work, and every numeric flag reported it identically.
func TestValueHintNamesTheExpectedValue(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			name: "whole number flag",
			in:   `invalid value "abc" for flag -frames: parse error`,
			want: " (expected a whole number of snapshots, 1-180)",
		},
		{
			name: "seconds flag",
			in:   `invalid value "1.5" for flag -probe: parse error`,
			want: " (expected a whole number of seconds, 0-86400)",
		},
		{
			name: "seed flag",
			in:   `invalid value "1.5" for flag -seed: parse error`,
			want: " (expected a whole number)",
		},
		{
			name: "duration with a misspelled unit",
			in:   `invalid value "1x" for flag -interval: parse error`,
			want: " (expected a Go duration such as 1s or 500ms)",
		},
		{
			name: "duration as a bare number is read as nanoseconds",
			in:   `invalid value "1" for flag -interval: parse error`,
			want: " (a bare number is nanoseconds; use 1s or 500ms)",
		},
		{
			name: "a flag's own error already says what is wrong",
			in:   `invalid value "ftp://x" for flag -add: URL must be http:// or https://`,
			want: "",
		},
		{
			name: "a flag not in the table",
			in:   `invalid value "x" for flag -ssh-key: parse error`,
			want: "",
		},
		{
			name: "an unknown flag names no value",
			in:   "flag provided but not defined: -bogus",
			want: "",
		},
		{
			name: "a non-boolean value is a different failure",
			in:   `invalid boolean value "x" for -demo: parse error`,
			want: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := valueHint(errors.New(tc.in)); got != tc.want {
				t.Errorf("valueHint(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// flagSection returns the lines between the "Flags:" heading and the prose
// that follows the list.
func flagSection(t *testing.T, help string) string {
	t.Helper()
	_, rest, ok := strings.Cut(help, "\nFlags:\n")
	if !ok {
		t.Fatal("help has no Flags: section")
	}
	section, _, _ := strings.Cut(rest, "\n\n")
	return section
}

// toktop update documents its flags the same way the top-level command does.
func TestUpdateUsageDocumentsFlagsInLongForm(t *testing.T) {
	var out bytes.Buffer
	if code := runUpdate(context.Background(), &out, []string{"--help"}); code != 0 {
		t.Fatalf("runUpdate(--help) = %d, want 0", code)
	}
	// The argument word matches the "Usage:" line above it (owner/name), not
	// the type name the flag package would print ("string").
	for _, want := range []string{"--check", "--repo owner/name", "--help, -h"} {
		if !strings.Contains(out.String(), "\n  "+want+"\n") {
			t.Errorf("update usage flag list missing entry %q", want)
		}
	}
}

// runUpdate must answer -h/--help the way the top-level command does: full
// usage on stdout with exit 0, so `toktop update --help | grep repo` works.
func TestRunUpdateHelp(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		t.Run(arg, func(t *testing.T) {
			var out bytes.Buffer
			var code int
			got := captureStderr(t, func() {
				code = runUpdate(context.Background(), &out, []string{arg})
			})
			if code != 0 {
				t.Fatalf("runUpdate(%q) = %d, want 0", arg, code)
			}
			if out.Len() == 0 {
				t.Fatalf("runUpdate(%q) wrote nothing to stdout", arg)
			}
			if got != "" {
				t.Fatalf("runUpdate(%q) leaked %q to stderr", arg, got)
			}
			for _, want := range []string{"Usage:", "--check", "--repo", "owner/name", "--version", "GITHUB_TOKEN", "Examples:", "url=$(toktop update --check)"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("update help missing %q", want)
				}
			}
		})
	}
}

// `toktop update --check` is pipeable: stdout is the release URL and nothing
// else, whether or not the running binary is already current. The status lines
// that describe the comparison are stderr, and only a newer release asks for
// an install to follow.
func TestReportRelease(t *testing.T) {
	const url = "https://github.com/maci0/toktop/releases/tag/v9.9.9"
	newer := &selfupdate.Release{TagName: "v9.9.9", HTMLURL: url}
	current := &selfupdate.Release{TagName: "v" + version, HTMLURL: url}
	for _, tt := range []struct {
		name       string
		rel        *selfupdate.Release
		check      bool
		wantStdout string
		wantStderr []string
		wantNewer  bool
	}{
		{
			name:       "check newer",
			rel:        newer,
			check:      true,
			wantStdout: url + "\n",
			wantStderr: []string{"New release: v9.9.9", version},
		},
		{
			name:       "check current",
			rel:        current,
			check:      true,
			wantStdout: url + "\n",
			wantStderr: []string{"is current", version},
		},
		{
			name:       "install newer",
			rel:        newer,
			wantStdout: "New release: v9.9.9 (running " + version + ")\n",
			wantNewer:  true,
		},
		{
			name:       "install current",
			rel:        current,
			wantStdout: "toktop " + version + " is current (latest release: v" + version + ")\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out, status bytes.Buffer
			code, newer := reportRelease(&out, &status, tt.rel, tt.check)
			if code != 0 {
				t.Fatalf("reportRelease = %d, want 0", code)
			}
			if newer != tt.wantNewer {
				t.Errorf("newer = %v, want %v", newer, tt.wantNewer)
			}
			if got := out.String(); got != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", got, tt.wantStdout)
			}
			for _, want := range tt.wantStderr {
				if !strings.Contains(status.String(), want) {
					t.Errorf("stderr = %q, want mention of %q", status.String(), want)
				}
			}
		})
	}
}

func TestRunUpdateUsageErrors(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantSub  string // required substring on stderr
		wantSubs []string
	}{
		{name: "unknown flag", args: []string{"--bogus"}, wantSub: "flag provided but not defined"},
		{name: "unexpected argument", args: []string{"extra"}, wantSub: "unexpected argument"},
		{name: "unexpected argument points at help", args: []string{"extra"}, wantSub: "toktop update --help"},
		// A bad --repo is a usage error like any other, so it names the flag
		// in the long form the help screen documents and points at that
		// screen on the same line, the way an unparseable --check value does.
		{name: "repo path traversal", args: []string{"--repo", "maci0/toktop/../../../users/octocat"},
			wantSubs: []string{`--repo "maci0/toktop/../../../users/octocat" must be owner/name`, "toktop update --help"}},
		{name: "repo query string", args: []string{"--repo", "maci0/toktop?evil=1"}, wantSub: "owner/name"},
		{name: "empty repo", args: []string{"--repo", ""}, wantSub: "owner/name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var code int
			got := captureStderr(t, func() {
				code = runUpdate(context.Background(), io.Discard, tt.args)
			})
			if code != 2 {
				t.Fatalf("runUpdate(%v) = %d, want 2", tt.args, code)
			}
			for _, want := range append([]string{tt.wantSub}, tt.wantSubs...) {
				if want == "" {
					continue
				}
				if !strings.Contains(got, want) {
					t.Fatalf("stderr = %q, want mention of %q", got, want)
				}
			}
		})
	}
}

func TestWarnIgnoredFlags(t *testing.T) {
	tests := []struct {
		name     string
		set      map[string]bool
		demo     bool
		once     bool
		plain    bool
		agents   bool
		noIngest bool
		jsonOut  bool
		nAdd     int
		nRemote  int
		wantSub  string // empty means silence expected
		wantAlso string // additional flag that must be named
	}{
		{name: "seed outside demo warns", set: map[string]bool{"seed": true}, wantSub: "--seed"},
		{name: "seed inside demo silent", set: map[string]bool{"seed": true}, demo: true},
		{name: "seed default silent", set: map[string]bool{}, demo: false},
		{name: "frames outside once warns", set: map[string]bool{"frames": true}, wantSub: "--frames"},
		{name: "frames inside once silent", set: map[string]bool{"frames": true}, once: true},
		{name: "frames with plain is explained", set: map[string]bool{"frames": true}, once: true, plain: true,
			wantSub: "--frames only sets how long --once waits with --plain"},
		{name: "frames with json is explained", set: map[string]bool{"frames": true}, once: true, jsonOut: true,
			wantSub: "--frames only sets how long --once waits with --json"},
		{name: "frames with json names the json report", set: map[string]bool{"frames": true}, once: true, jsonOut: true,
			wantSub: "the JSON report renders the last snapshot"},
		{name: "both no-ops warn twice", set: map[string]bool{"seed": true, "frames": true},
			wantSub: "--seed", wantAlso: "--frames"},
		{name: "opencode-db without agents warns", set: map[string]bool{"opencode-db": true},
			wantSub: "--opencode-db"},
		{name: "opencode-db with agents silent", set: map[string]bool{"opencode-db": true}, agents: true},
		// --plain on its own is the live text report, not a no-op: a flag that
		// warned here would send a screen-reader user back to the drawn frame
		// they cannot read.
		{name: "plain outside once silent", set: map[string]bool{"plain": true}},
		{name: "plain inside once silent", set: map[string]bool{"plain": true}, once: true},
		{name: "hot-reload with once warns", set: map[string]bool{"no-hot-reload": true}, once: true,
			wantSub: "--no-hot-reload"},
		{name: "hot-reload without once silent", set: map[string]bool{"no-hot-reload": true}},
		{name: "add with demo warns", set: map[string]bool{"add": true}, demo: true, wantSub: "--add"},
		{name: "add without demo silent", set: map[string]bool{"add": true}},
		{name: "bearer with demo warns", set: map[string]bool{"bearer": true}, demo: true, wantSub: "--bearer"},
		{name: "bearer without add warns", set: map[string]bool{"bearer": true}, wantSub: "--bearer"},
		{name: "bearer with add silent", set: map[string]bool{"bearer": true}, nAdd: 1},
		{name: "ssh-key with demo warns", set: map[string]bool{"ssh-key": true}, demo: true, nRemote: 1,
			wantSub: "--ssh-key"},
		{name: "ssh-key without target warns", set: map[string]bool{"ssh-key": true}, wantSub: "--ssh-key"},
		{name: "ssh-key with target silent", set: map[string]bool{"ssh-key": true}, nRemote: 1},
		{name: "ssh target with demo warns", demo: true, nRemote: 1, wantSub: "ssh://"},
		{name: "ssh target without demo silent", nRemote: 1},
		{name: "ingest with no-ingest warns", set: map[string]bool{"ingest": true}, noIngest: true,
			wantSub: "--ingest"},
		{name: "ingest without no-ingest silent", set: map[string]bool{"ingest": true}},
		{name: "no-ingest without ingest silent", noIngest: true},
		{name: "json outside once warns", set: map[string]bool{"json": true}, wantSub: "--json"},
		{name: "json inside once silent", set: map[string]bool{"json": true}, once: true},
		{name: "json with plain is explained", set: map[string]bool{"json": true}, once: true, plain: true, jsonOut: true,
			wantSub: "--plain has no effect with --json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := captureStderr(t, func() {
				f := &cliFlags{
					demo: tt.demo, once: tt.once, plain: tt.plain,
					agents: tt.agents, noIngest: tt.noIngest, jsonOut: tt.jsonOut,
				}
				warnIgnoredFlags(tt.set, f, tt.nAdd, tt.nRemote)
			})
			if tt.wantSub == "" {
				if got != "" {
					t.Fatalf("warnIgnoredFlags() printed %q, want silence", got)
				}
				return
			}
			if !strings.Contains(got, tt.wantSub) {
				t.Fatalf("warnIgnoredFlags() printed %q, want mention of %q", got, tt.wantSub)
			}
			if tt.wantAlso != "" && !strings.Contains(got, tt.wantAlso) {
				t.Fatalf("warnIgnoredFlags() printed %q, want mention of %q", got, tt.wantAlso)
			}
			if tt.wantAlso != "" && strings.Count(got, "has no effect") < 2 {
				t.Fatalf("warnIgnoredFlags() printed %q, want two no-effect warnings", got)
			}
		})
	}
}

func TestWaitForFrames(t *testing.T) {
	// Distinct uptimes per frame, so returning the first instead of the last,
	// or reading a single frame and returning nil, cannot pass.
	mark := core.Snapshot{Uptime: 7 * time.Second}
	t.Run("collects the requested frames", func(t *testing.T) {
		ch := make(chan core.Snapshot, 2)
		ch <- mark
		ch <- core.Snapshot{Uptime: 9 * time.Second}
		got, err := waitForFrames(context.Background(), ch, 2, time.Second)
		if err != nil || got.Uptime != 9*time.Second {
			t.Fatalf("waitForFrames() = %+v, %v; want the last of two frames, nil", got, err)
		}
	})
	t.Run("timeout names the cause", func(t *testing.T) {
		ch := make(chan core.Snapshot)
		if _, err := waitForFrames(context.Background(), ch, 1, 10*time.Millisecond); err == nil ||
			strings.Contains(err.Error(), "interrupted") || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("waitForFrames() = %q, want timeout error", err)
		}
	})
	// A Ctrl+C during --once must abort the wait at once rather than hang
	// until the per-frame timeout fires.
	t.Run("canceled context interrupts immediately", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := waitForFrames(ctx, make(chan core.Snapshot), 3, time.Minute)
		if !errors.Is(err, errInterrupted) {
			t.Fatalf("waitForFrames() = %v, want errInterrupted", err)
		}
	})
	t.Run("closed channel reports an error", func(t *testing.T) {
		ch := make(chan core.Snapshot)
		close(ch)
		if _, err := waitForFrames(context.Background(), ch, 2, time.Second); err == nil {
			t.Fatal("waitForFrames() succeeded on closed channel, want error")
		}
	})
}

// The failure feed is what a running dashboard says about a subsystem that
// stopped, so two things have to hold: the message names the subsystem and
// reaches the feed, and the goroutine reporting the death never blocks on a
// dashboard that is not drawing yet. Both halves are pinned here, because the
// drop is silent and a send that started blocking would wedge the watcher
// rather than fail a test.
func TestFeedFailureDeliversAndDropsRatherThanBlocking(t *testing.T) {
	t.Run("a free feed carries the message and its cause", func(t *testing.T) {
		feed := make(chan string, 1)
		feedFailure(feed, "gpu sampler stopped", errors.New("nvidia-smi exited 9"))
		select {
		case got := <-feed:
			if want := "gpu sampler stopped: nvidia-smi exited 9"; got != want {
				t.Errorf("feed carried %q, want %q", got, want)
			}
		default:
			t.Fatal("the message was not delivered to a free feed")
		}
	})

	t.Run("a full feed drops the message instead of blocking", func(t *testing.T) {
		// A buffer of one already holds a line, so the next send has to take
		// the default branch. The watchdog calling this must return, and the
		// oldest message must survive: the newest death is the one the
		// dashboard has not shown yet.
		feed := make(chan string, 1)
		feed <- "earlier"
		done := make(chan struct{})
		go func() {
			defer close(done)
			feedFailure(feed, "ingest listener stopped", errors.New("address in use"))
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("feedFailure blocked on a full feed")
		}
		if got := <-feed; got != "earlier" {
			t.Errorf("feed holds %q, want the message that was already there", got)
		}
	})
}

// reportFailure is feedFailure plus the audit line, and the two halves fail
// differently: the feed goes to whoever is drawing, and the audit line is the
// only record of a subsystem's death once the dashboard is up. The level is
// the caller's, so a line written at info when the operator asked for warnings
// is a line nobody reads, and the message is prefixed so a toktop line is
// greppable in a log several processes share.
//
// The cause is a path from the host, and the feed has no handler folding it,
// so redaction there is this call's own to do. It is deliberately not
// asserted for the audit line: logcfg.HomeHandler folds every record, so an
// assertion there would pass no matter what this function did with the cause,
// and a test that cannot fail on the code it names is worse than none.
func TestReportFailureAuditsAtTheCallersLevelAndStillFeeds(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		t.Skipf("no absolute home directory to fold: %v", err)
	}
	leak := filepath.Join(home, ".kimi-code", "sessions", "abc", "wire.jsonl")
	feed := make(chan string, 1)

	// The logger reads the floor from the environment when it is built, so
	// the test asks for one that admits a warning rather than trusting the
	// caller's TOKTOP_LOG_LEVEL to already be low enough.
	t.Setenv(logcfg.LevelEnv, "debug")
	audit := captureStderr(t, func() {
		reportFailure(feed, slog.LevelWarn, "kimi watcher stopped", errors.New("cannot read "+leak))
	})

	for _, want := range []string{"level=WARN", "toktop: kimi watcher stopped", "kimi watcher stopped"} {
		if !strings.Contains(audit, want) {
			t.Errorf("audit line is missing %q: %q", want, audit)
		}
	}

	select {
	case got := <-feed:
		if strings.Contains(got, home) {
			t.Errorf("feed message names the account: %q", got)
		}
		if !strings.Contains(got, "~"+string(filepath.Separator)+".kimi-code") {
			t.Errorf("feed message did not fold the home directory: %q", got)
		}
	default:
		t.Fatal("reportFailure delivered nothing to a free feed")
	}
}

func TestWarnIgnoredFrameEnv(t *testing.T) {
	tests := []struct {
		name    string
		once    bool
		plain   bool
		jsonOut bool
		columns string
		lines   string
		wantSub string // empty means silence expected
	}{
		{name: "unset is silent"},
		{name: "whitespace only is silent", columns: "  ", lines: "\t"},
		{name: "columns outside once warns", columns: "120", wantSub: "TOKTOP_COLUMNS"},
		{name: "lines outside once warns", lines: "38", wantSub: "TOKTOP_LINES"},
		{name: "both set warn twice", columns: "120", lines: "38", wantSub: "TOKTOP_COLUMNS"},
		{name: "inside once silent", once: true, columns: "120", lines: "38"},
		{name: "with plain warns about the report", once: true, plain: true, columns: "120",
			wantSub: "$TOKTOP_COLUMNS has no effect with --plain"},
		{name: "with json warns about the report", once: true, jsonOut: true, columns: "120",
			wantSub: "$TOKTOP_COLUMNS has no effect with --json"},
		{name: "with json and plain names the text report", once: true, plain: true, jsonOut: true, lines: "38",
			wantSub: "$TOKTOP_LINES has no effect with --plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TOKTOP_COLUMNS", tt.columns)
			t.Setenv("TOKTOP_LINES", tt.lines)
			got := captureStderr(t, func() { warnIgnoredFrameEnv(tt.once, tt.plain, tt.jsonOut) })
			if tt.wantSub == "" {
				if got != "" {
					t.Fatalf("warnIgnoredFrameEnv() printed %q, want silence", got)
				}
				return
			}
			if n := strings.Count(got, "has no effect"); tt.columns != "" && tt.lines != "" && n < 2 {
				t.Fatalf("warnIgnoredFrameEnv() printed %d warnings, want 2 for both variables", n)
			}
			if !strings.Contains(got, tt.wantSub) {
				t.Fatalf("warnIgnoredFrameEnv() printed %q, want mention of %q", got, tt.wantSub)
			}
		})
	}
}

func TestWarnUnusedEnv(t *testing.T) {
	isolateToktopEnv(t)
	t.Setenv("OMNIROUTE_API_KEY", "")
	tests := []struct {
		name       string
		bearerFlag bool
		demo       bool
		noIngest   bool
		agents     bool
		nAdd       int
		nRemote    int
		sshPass    string
		omni       string
		bearer     string
		logLevel   string
		gauntlet   string
		kimi       string
		opencodeDB string
		user       string
		username   string
		needsUser  bool
		wantSub    string
	}{
		{name: "unset is silent"},
		{name: "ssh password without target warns", sshPass: "x", wantSub: "TOKTOP_SSH_PASSWORD"},
		{name: "ssh password with target silent", sshPass: "x", nRemote: 1},
		{name: "ssh password with demo warns", sshPass: "x", demo: true, nRemote: 1, wantSub: "TOKTOP_SSH_PASSWORD"},
		{name: "bearer env without add warns", bearer: "x", wantSub: "TOKTOP_BEARER"},
		{name: "omni env without add warns", omni: "x", wantSub: "OMNIROUTE_API_KEY"},
		{name: "bearer env with add silent", bearer: "x", nAdd: 1},
		{name: "bearer env with demo warns", bearer: "x", demo: true, nAdd: 1, wantSub: "TOKTOP_BEARER"},
		{name: "bearer flag suppresses env warning", bearerFlag: true, bearer: "x"},
		{name: "log level with demo and no-ingest warns", logLevel: "warn", demo: true, noIngest: true, wantSub: "TOKTOP_LOG_LEVEL"},
		{name: "log level with demo, no-ingest and agents silent", logLevel: "warn", demo: true, noIngest: true, agents: true},
		{name: "log level with no-ingest but a collector silent", logLevel: "warn", noIngest: true},
		{name: "log level with ingest silent", logLevel: "warn"},
		{name: "blank log level is the unset default", logLevel: "  ", demo: true, noIngest: true},
		{name: "gauntlet home without agents warns", gauntlet: "/tmp/g", wantSub: "GAUNTLET_HOME"},
		{name: "gauntlet home with agents silent", gauntlet: "/tmp/g", agents: true},
		{name: "blank gauntlet home without agents silent", gauntlet: "  "},
		// Readers trim ASCII only, so a U+2003-only value is content, not
		// blank: the warning must name it the way the reader treats it.
		{name: "unicode-space gauntlet home without agents warns", gauntlet: "\u2003", wantSub: "GAUNTLET_HOME"},
		{name: "kimi home without agents warns", kimi: "/tmp/k", wantSub: "KIMI_CODE_HOME"},
		{name: "kimi home with agents silent", kimi: "/tmp/k", agents: true},
		{name: "opencode db without agents warns", opencodeDB: "/tmp/x.db", wantSub: "OPENCODE_DB"},
		{name: "opencode db with agents silent", opencodeDB: "/tmp/x.db", agents: true},
		{name: "unusable user with userless target warns", user: "bad user", nRemote: 1, needsUser: true, wantSub: "USER"},
		{name: "unusable user without target silent", user: "bad user"},
		{name: "unusable user with explicit-user target silent", user: "bad user", nRemote: 1},
		{name: "usable user with userless target silent", user: "alice", nRemote: 1, needsUser: true},
		{name: "unusable username named when user unset", username: "bad user", nRemote: 1, needsUser: true, wantSub: "USERNAME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TOKTOP_SSH_PASSWORD", tt.sshPass)
			t.Setenv("OMNIROUTE_API_KEY", tt.omni)
			t.Setenv("TOKTOP_BEARER", tt.bearer)
			t.Setenv("TOKTOP_LOG_LEVEL", tt.logLevel)
			t.Setenv("GAUNTLET_HOME", tt.gauntlet)
			t.Setenv("KIMI_CODE_HOME", tt.kimi)
			t.Setenv("OPENCODE_DB", tt.opencodeDB)
			t.Setenv("USER", tt.user)
			t.Setenv("USERNAME", tt.username)
			got := captureStderr(t, func() {
				warnUnusedEnv(tt.bearerFlag, tt.demo, tt.noIngest, tt.agents, tt.nAdd, tt.nRemote, tt.needsUser)
			})
			if tt.wantSub == "" {
				if got != "" {
					t.Fatalf("warnUnusedEnv() printed %q, want silence", got)
				}
				return
			}
			if !strings.Contains(got, tt.wantSub) {
				t.Fatalf("warnUnusedEnv() printed %q, want mention of %q", got, tt.wantSub)
			}
		})
	}
}

func TestValidateLogLevelEnv(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr string
	}{
		{name: "unset passes"},
		{name: "empty means unset", value: ""},
		{name: "info passes", value: "info"},
		{name: "warn passes", value: "WARN"},
		{name: "bogus rejected", value: "trace", wantErr: "TOKTOP_LOG_LEVEL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TOKTOP_LOG_LEVEL", tt.value)
			err := validateLogLevelEnv()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateLogLevelEnv() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateLogLevelEnv() = %v, want error mentioning %q", err, tt.wantErr)
			}
		})
	}
}

func TestRunUpdateVersion(t *testing.T) {
	var out bytes.Buffer
	var code int
	got := captureStderr(t, func() {
		code = runUpdate(context.Background(), &out, []string{"--version"})
	})
	if code != 0 {
		t.Fatalf("runUpdate(--version) = %d, want 0", code)
	}
	if got != "" {
		t.Fatalf("runUpdate(--version) leaked %q to stderr", got)
	}
	if !strings.Contains(out.String(), "toktop "+version) {
		t.Fatalf("stdout = %q, want toktop %s", out.String(), version)
	}
}

func TestRunUpdateInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var code int
	got := captureStderr(t, func() {
		code = runUpdate(ctx, io.Discard, nil)
	})
	if code != 130 {
		t.Fatalf("runUpdate(canceled) = %d, want 130", code)
	}
	if !strings.Contains(got, "interrupted") {
		t.Fatalf("stderr = %q, want interrupted", got)
	}
}

// The live dashboard quits on q and Ctrl+C at 0, but a SIGTERM reaches it
// through the run context instead: main's NotifyContext replaced that signal's
// default disposition, so a process that ignored the context stayed on screen
// with every backend canceled behind it. The signal is the same one --once and
// toktop update already exit 130 on, and the help screen documents it.
func TestTUIExitOnCanceledContext(t *testing.T) {
	live, cancelLive := context.WithCancel(context.Background())
	defer cancelLive()
	if code, settled := tuiExit(live); settled || code != 0 {
		t.Fatalf("tuiExit(live ctx) = %d, %t; want 0, false", code, settled)
	}
	cancelLive()
	code, settled := tuiExit(live)
	if !settled || code != 130 {
		t.Fatalf("tuiExit(canceled ctx) = %d, %t; want 130, true", code, settled)
	}
}

// An unknown flag stops the flag package before it reaches a --help written
// later on the line, so `toktop --help --bogus` used to answer with the
// complaint and exit 2 rather than with the screen it asked for. The screen is
// what names every flag the command takes, so it is the better answer for a
// reader who mistyped one word and also asked for help. The same rule holds on
// all three commands, which is the point: three spellings of --help that
// behaved three ways read as three features.
func TestExplicitHelpBeatsUnknownFlag(t *testing.T) {
	updateRun := func(w io.Writer, a []string) int {
		return runUpdate(context.Background(), w, a)
	}
	commands := []struct {
		name   string
		run    func(io.Writer, []string) int
		args   []string
		wantOn string // required substring on stdout
	}{
		{"toktop update help", updateRun, []string{"--help", "--bogus"}, "toktop update -"},
		{"toktop update version", updateRun, []string{"--version", "--bogus"}, "toktop "},
		{"toktop completion help", runCompletion, []string{"--help", "--bogus"}, "toktop completion -"},
		{"toktop completion version", runCompletion, []string{"--version", "--bogus"}, "toktop "},
	}
	for _, cmd := range commands {
		t.Run(cmd.name, func(t *testing.T) {
			var out bytes.Buffer
			var code int
			stderr := captureStderr(t, func() { code = cmd.run(&out, cmd.args) })
			if code != 0 {
				t.Fatalf("%s%v = %d, want 0", cmd.name, cmd.args, code)
			}
			if !strings.Contains(out.String(), cmd.wantOn) {
				t.Fatalf("%s%v stdout = %q, want it to carry %q", cmd.name, cmd.args, out.String(), cmd.wantOn)
			}
			if stderr != "" {
				t.Fatalf("%s%v wrote %q to stderr; a help request is answered, not explained", cmd.name, cmd.args, stderr)
			}
		})
	}
}

// The top-level command answers through the pre-parse switch in runMain, which
// is not reachable from a test in this package, so the scan it runs is
// exercised on its own: an unknown flag plus a --help is a help request, the
// same unknown flag alone is not, and a word that merely looks like a help flag
// is an unknown flag like any other.
func TestExplicitHelpArgScan(t *testing.T) {
	unknown := func(name string) error { return errors.New(unknownFlagPrefix + name) }
	for _, tt := range []struct {
		name string
		args []string
		err  error
		want string
	}{
		{"help before an unknown flag", []string{"--help", "--bogus"}, unknown("bogus"), "help"},
		{"help after an unknown flag", []string{"--bogus", "--help"}, unknown("bogus"), "help"},
		{"short help", []string{"-h", "--bogus"}, unknown("bogus"), "help"},
		{"version beside an unknown flag", []string{"--version", "--bogus"}, unknown("bogus"), "version"},
		{"help wins over a later version", []string{"--bogus", "--help", "--version"}, unknown("bogus"), "help"},
		{"no help flag", []string{"--bogus"}, unknown("bogus"), ""},
		{"no parse error", []string{"--help"}, nil, ""},
		{"a bad value is not answered", []string{"--help", "--interval", "abc"}, errors.New(`invalid value "abc" for flag -interval: parse error`), ""},
		{"a missing argument is not answered", []string{"--help", "--interval"}, errors.New("flag needs an argument: -interval"), ""},
		{"a lookalike is not a help flag", []string{"--helpful"}, unknown("helpful"), ""},
		{"an eq-suffixed version is not a help flag", []string{"--version=2"}, unknown("version=2"), ""},
		{"a bundled short flag is not a help flag", []string{"-hv"}, unknown("hv"), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := explicitHelpArg(tt.args, tt.err); got != tt.want {
				t.Fatalf("explicitHelpArg(%v, %v) = %q, want %q", tt.args, tt.err, got, tt.want)
			}
		})
	}
}

// '--json=false' used to force JSON and conflict with -o text: presence in
// the FlagSet was read as the choice. The last spelling wins, like the
// bool the FlagSet itself parses, and a conflicting pair reports in the
// JSON envelope whichever side came first.
func TestJSONBoolSpellings(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string // want modeName, "" when an error is wanted
	}{
		{"false beside text", []string{"--json=false", "-o", "text"}, "text"},
		{"true then false undoes it", []string{"--json", "--json=false"}, "auto"},
		{"false then true", []string{"--json=false", "--json"}, "json"},
		{"false keeps an output json", []string{"-o", "json", "--json=false"}, "json"},
		{"single dash false", []string{"-json=false", "-o", "text"}, "text"},
		{"conflict text then json", []string{"-o", "text", "--json"}, ""},
		{"conflict json then text", []string{"--json", "-o", "text"}, ""},
		{"invalid value", []string{"--json=yes"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, spec, err := peelLeadingOutput(tt.args)
			rest, mode, scanErr := dropOutputFlagsMode(append([]string{"--interval", "0"}, tt.args...))
			_ = rest
			// A leading run and a trailing run fold the same spellings.
			for name, e := range map[string]error{"peel": err, "scan": scanErr} {
				if tt.want == "" {
					if e == nil {
						t.Fatalf("%s %v: no error, want a usage error", name, tt.args)
					}
					continue
				}
				if e != nil {
					t.Fatalf("%s %v: %v, want mode %s", name, tt.args, e, tt.want)
				}
			}
			if tt.want != "" && scanErr == nil && mode != tt.want {
				t.Fatalf("scan %v mode = %q, want %q", tt.args, mode, tt.want)
			}
			if tt.want == "" {
				// Both folds name the JSON format for the envelope.
				if got := spec.modeName(); got != "json" && tt.name != "invalid value" {
					t.Fatalf("peel %v error mode = %q, want json", tt.args, got)
				}
			}
		})
	}
}

// The plain subcommands read their flags by hand. An undefined flag there
// is named as one, not as a shell or a command, and the '=false' spellings
// the flag-package commands accept mean the same not-asked-for here.
func TestPlainSubcommandFlagSpellings(t *testing.T) {
	t.Run("completion names an unknown flag", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runCompletion(io.Discard, []string{"--bogus"}) })
		if code != 2 || !strings.Contains(got, "flag provided but not defined: --bogus") {
			t.Fatalf("code = %d, stderr = %q; want 2 naming the flag", code, got)
		}
	})
	t.Run("completion --help=false still prints the script", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runCompletion(&out, []string{"--help=false", "bash"}) })
		if code != 0 || got != "" || !strings.Contains(out.String(), "bash completion") {
			t.Fatalf("code = %d, stderr = %q, stdout starts %q; want the script", code, got, out.String()[:min(40, out.Len())])
		}
	})
	t.Run("version names an unknown flag", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runVersion(io.Discard, []string{"--bogus=1"}) })
		if code != 2 || !strings.Contains(got, "flag provided but not defined: --bogus") {
			t.Fatalf("code = %d, stderr = %q; want 2 naming the flag", code, got)
		}
	})
	t.Run("version --version=false prints the version", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runVersion(&out, []string{"--version=false"}) })
		if code != 0 || got != "" || !strings.HasPrefix(out.String(), "toktop ") {
			t.Fatalf("code = %d, stderr = %q, stdout = %q; want the version", code, got, out.String())
		}
	})
	t.Run("schema names an unknown flag", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runSchema(io.Discard, []string{"--bogus"}, "text") })
		if code != 2 || !strings.Contains(got, "flag provided but not defined: --bogus") {
			t.Fatalf("code = %d, stderr = %q; want 2 naming the flag", code, got)
		}
	})
	t.Run("schema --output=text --help prints help", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runSchema(&out, []string{"--output=text", "--help"}, "text") })
		if code != 0 || got != "" || !strings.Contains(out.String(), "Usage:") {
			t.Fatalf("code = %d, stderr = %q, stdout has Usage: %v; want the screen", code, got, strings.Contains(out.String(), "Usage:"))
		}
	})
	t.Run("an invalid bool value names the flag", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runVersion(io.Discard, []string{"--help=foo"}) })
		if code != 2 || !strings.Contains(got, `invalid boolean value "foo" for flag --help`) {
			t.Fatalf("code = %d, stderr = %q; want the invalid value named", code, got)
		}
	})
}

func TestInformationalCommandsRejectExtraArguments(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(io.Writer, []string) int
		args []string
	}{
		{"help help", runHelp, []string{"help", "extra"}},
		{"help short flag", runHelp, []string{"-h", "extra"}},
		{"help double short flag", runHelp, []string{"--h", "extra"}},
		{"help single dash flag", runHelp, []string{"-help", "extra"}},
		{"help long flag", runHelp, []string{"--help", "extra"}},
		{"version short help", runVersion, []string{"-h", "extra"}},
		{"version double short help", runVersion, []string{"--h", "extra"}},
		{"version single dash help", runVersion, []string{"-help", "extra"}},
		{"version long help", runVersion, []string{"--help", "extra"}},
		{"update help", func(w io.Writer, args []string) int {
			return runUpdate(context.Background(), w, args)
		}, []string{"--help", "extra"}},
		{"update short help", func(w io.Writer, args []string) int {
			return runUpdate(context.Background(), w, args)
		}, []string{"-h", "extra"}},
		{"update version", func(w io.Writer, args []string) int {
			return runUpdate(context.Background(), w, args)
		}, []string{"--version", "extra"}},
		{"update short version", func(w io.Writer, args []string) int {
			return runUpdate(context.Background(), w, args)
		}, []string{"-v", "extra"}},
		{"help version", runHelp, []string{"--version", "extra"}},
		{"help short version", runHelp, []string{"-v", "extra"}},
		{"version short version", runVersion, []string{"-v", "extra"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			var code int
			stderr := captureStderr(t, func() { code = tt.run(&out, tt.args) })
			if code != 2 || out.Len() != 0 {
				t.Fatalf("code = %d, stdout = %q; want 2 and no stdout", code, out.String())
			}
			if !strings.Contains(stderr, `unexpected argument "extra"`) || !strings.Contains(stderr, "--help") {
				t.Fatalf("stderr = %q; want unexpected argument and help hint", stderr)
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	t.Run("no topic prints top-level help", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runHelp(&out, nil) })
		if code != 0 {
			t.Fatalf("runHelp() = %d, want 0", code)
		}
		if got != "" {
			t.Fatalf("runHelp() leaked %q to stderr", got)
		}
		if !strings.Contains(out.String(), "Usage:") || !strings.Contains(out.String(), "-demo") || !strings.Contains(out.String(), "-interval") {
			t.Fatalf("runHelp() stdout missing top-level usage with flags: %q", out.String())
		}
	})
	t.Run("update topic prints update help", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runHelp(&out, []string{"update"}) })
		if code != 0 {
			t.Fatalf("runHelp(update) = %d, want 0", code)
		}
		if got != "" {
			t.Fatalf("runHelp(update) leaked %q to stderr", got)
		}
		if !strings.Contains(out.String(), "--check") || strings.Contains(out.String(), "-demo") {
			t.Fatalf("runHelp(update) stdout = %q, want update help", out.String())
		}
	})
	t.Run("unknown topic is a usage error", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runHelp(io.Discard, []string{"bogus"}) })
		if code != 2 {
			t.Fatalf("runHelp(bogus) = %d, want 2", code)
		}
		if !strings.Contains(got, "bogus") || !strings.Contains(got, "toktop --help") {
			t.Fatalf("stderr = %q, want topic name and --help", got)
		}
		if strings.Contains(got, "unknown option") {
			t.Fatalf("stderr = %q, bare word must not be called an option", got)
		}
	})
	t.Run("version topic prints top-level help", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runHelp(&out, []string{"version"}) })
		if code != 0 {
			t.Fatalf("runHelp(version) = %d, want 0", code)
		}
		if got != "" {
			t.Fatalf("runHelp(version) leaked %q to stderr", got)
		}
		if !strings.Contains(out.String(), "Usage:") || !strings.Contains(out.String(), "-demo") {
			t.Fatalf("runHelp(version) stdout missing top-level usage: %q", out.String())
		}
	})
	t.Run("version flag prints the version on every command", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			run  func(io.Writer, []string) int
			args []string
		}{
			{"help", runHelp, []string{"--version"}},
			{"help short", runHelp, []string{"-v"}},
			{"version", runVersion, []string{"-v"}},
			{"update", func(w io.Writer, args []string) int {
				return runUpdate(context.Background(), w, args)
			}, []string{"-v"}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				var out bytes.Buffer
				var code int
				got := captureStderr(t, func() { code = tt.run(&out, tt.args) })
				if code != 0 {
					t.Fatalf("= %d, want 0", code)
				}
				if got != "" {
					t.Fatalf("leaked %q to stderr", got)
				}
				if out.String() != "toktop "+version+"\n" {
					t.Fatalf("stdout = %q, want the version line", out.String())
				}
			})
		}
	})
	t.Run("dashed leftover is an unknown option", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runHelp(io.Discard, []string{"--demo"}) })
		if code != 2 {
			t.Fatalf("runHelp(--demo) = %d, want 2", code)
		}
		if !strings.Contains(got, "unknown option") || !strings.Contains(got, "--demo") {
			t.Fatalf("stderr = %q, want unknown option --demo", got)
		}
		if strings.Contains(got, "no help topic") {
			t.Fatalf("stderr = %q, a dashed arg is an option not a topic", got)
		}
	})
	t.Run("a subcommand flag after help names its subcommand", func(t *testing.T) {
		// The same placement mistake has to read the same way whichever
		// side of `help` it is written on: `toktop --check` answers
		// "(toktop update --check)" while `toktop help --check` used to
		// answer nothing, so only one of the two told the reader which
		// command they had left out.
		for _, arg := range []string{"--check", "--repo", "-check", "--bogus"} {
			t.Run(arg, func(t *testing.T) {
				var code int
				got := captureStderr(t, func() { code = runHelp(io.Discard, []string{arg}) })
				if code != 2 {
					t.Fatalf("runHelp(%s) = %d, want 2", arg, code)
				}
				line, owned := subcommandFlags[strings.TrimLeft(arg, "-")]
				if !owned {
					if strings.Contains(got, "toktop update --") {
						t.Fatalf("runHelp(%s) = %q, a flag no subcommand owns gets no hint", arg, got)
					}
					return
				}
				if !strings.Contains(got, line) {
					t.Fatalf("runHelp(%s) = %q, want it to name %q", arg, got, line)
				}
			})
		}
	})
	t.Run("extra after update topic is a usage error", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runHelp(&out, []string{"update", "extra"}) })
		if code != 2 {
			t.Fatalf("runHelp(update extra) = %d, want 2", code)
		}
		if out.Len() != 0 {
			t.Fatalf("runHelp(update extra) wrote %q to stdout", out.String())
		}
		if !strings.Contains(got, "extra") || !strings.Contains(got, "toktop update --help") {
			t.Fatalf("stderr = %q, want extra and the update help", got)
		}
	})
	t.Run("extra after version topic is a usage error", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runHelp(&out, []string{"version", "extra"}) })
		if code != 2 {
			t.Fatalf("runHelp(version extra) = %d, want 2", code)
		}
		if out.Len() != 0 {
			t.Fatalf("runHelp(version extra) wrote %q to stdout", out.String())
		}
		if !strings.Contains(got, "extra") || !strings.Contains(got, "toktop version --help") {
			t.Fatalf("stderr = %q, want extra and the version help", got)
		}
	})
	t.Run("help flag variants print top-level help", func(t *testing.T) {
		for _, arg := range []string{"-h", "--h", "-help", "--help", "help"} {
			var out bytes.Buffer
			var code int
			got := captureStderr(t, func() { code = runHelp(&out, []string{arg}) })
			if code != 0 || got != "" || !strings.Contains(out.String(), "Usage:") {
				t.Fatalf("runHelp(%q) = %d, stderr = %q", arg, code, got)
			}
		}
	})
}

func TestRunVersion(t *testing.T) {
	t.Run("prints version on stdout", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runVersion(&out, nil) })
		if code != 0 {
			t.Fatalf("runVersion() = %d, want 0", code)
		}
		if got != "" {
			t.Fatalf("runVersion() leaked %q to stderr", got)
		}
		if !strings.Contains(out.String(), "toktop "+version) {
			t.Fatalf("stdout = %q, want toktop %s", out.String(), version)
		}
	})
	t.Run("extra argument is a usage error", func(t *testing.T) {
		var code int
		got := captureStderr(t, func() { code = runVersion(io.Discard, []string{"extra"}) })
		if code != 2 {
			t.Fatalf("runVersion(extra) = %d, want 2", code)
		}
		if !strings.Contains(got, "extra") {
			t.Fatalf("stderr = %q, want mention of extra", got)
		}
	})
	t.Run("--version prints the version", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runVersion(&out, []string{"--version"}) })
		if code != 0 {
			t.Fatalf("runVersion(--version) = %d, want 0", code)
		}
		if got != "" {
			t.Fatalf("runVersion(--version) leaked %q to stderr", got)
		}
		if !strings.Contains(out.String(), "toktop "+version) {
			t.Fatalf("stdout = %q, want toktop %s", out.String(), version)
		}
	})
	t.Run("--help prints top-level help", func(t *testing.T) {
		var out bytes.Buffer
		var code int
		got := captureStderr(t, func() { code = runVersion(&out, []string{"--help"}) })
		if code != 0 {
			t.Fatalf("runVersion(--help) = %d, want 0", code)
		}
		if got != "" {
			t.Fatalf("runVersion(--help) leaked %q to stderr", got)
		}
		if !strings.Contains(out.String(), "Usage:") {
			t.Fatalf("stdout missing usage: %q", out.String())
		}
		if !strings.Contains(out.String(), "-demo") {
			t.Fatalf("stdout missing generated flags: %q", out.String())
		}
	})
	t.Run("help flag variants print top-level help", func(t *testing.T) {
		for _, arg := range []string{"-h", "--h", "-help", "--help"} {
			var out bytes.Buffer
			var code int
			got := captureStderr(t, func() { code = runVersion(&out, []string{arg}) })
			if code != 0 || got != "" || !strings.Contains(out.String(), "Usage:") {
				t.Fatalf("runVersion(%q) = %d, stderr = %q", arg, code, got)
			}
		}
	})
}

func TestInterpretArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantCmd string
		wantN   int
		wantErr string
	}{
		{name: "empty"},
		{name: "help", args: []string{"help"}, wantCmd: "help"},
		{name: "help update", args: []string{"help", "update"}, wantCmd: "help", wantN: 1},
		{name: "schema", args: []string{"schema"}, wantCmd: "schema"},
		{name: "schema snapshot", args: []string{"schema", "snapshot"}, wantCmd: "schema", wantN: 1},
		{name: "version", args: []string{"version"}, wantCmd: "version"},
		{name: "version extra", args: []string{"version", "x"}, wantErr: "toktop version:"},
		{name: "one ssh", args: []string{"ssh://user@box"}, wantN: 1},
		{name: "two ssh", args: []string{"ssh://a", "ssh://b"}, wantN: 2},
		{name: "http url hints --add", args: []string{"http://127.0.0.1:8000"}, wantErr: "--add"},
		{name: "uppercase ssh scheme is a remote", args: []string{"SSH://user@box"}, wantN: 1},
		{name: "uppercase http url hints --add", args: []string{"HTTP://127.0.0.1:8000"}, wantErr: "--add"},
		{name: "https url hints --add", args: []string{"https://example:8000"}, wantErr: "--add"},
		{name: "near-miss word suggests the subcommand", args: []string{"helpme"}, wantErr: "did you mean toktop help?"},
		{name: "bare word points at --help", args: []string{"zzzqqq"}, wantErr: "toktop --help"},
		{name: "update not first", args: []string{"update"}, wantErr: "toktop update"},
		{name: "help not first", args: []string{"ssh://a", "help"}, wantErr: "toktop help"},
		{name: "version not first", args: []string{"ssh://a", "version"}, wantErr: "toktop version"},
		{name: "ssh then junk", args: []string{"ssh://a", "nope"}, wantErr: "toktop --help"},
		{name: "flag after ssh", args: []string{"ssh://a", "--add", "http://x"}, wantErr: `"--add" must come before the ssh:// targets`},
		{name: "help flag after ssh", args: []string{"ssh://a", "--help"}, wantErr: `"--help" must come before the ssh:// targets`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd, remotes, err := interpretArgs(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("interpretArgs(%v) = %q, %v, %v; want error mentioning %q",
						tt.args, cmd, remotes, err, tt.wantErr)
				}
				if !strings.Contains(tt.wantErr, "--add") && strings.Contains(err.Error(), "--add") {
					t.Fatalf("interpretArgs(%v) error %q must not suggest --add", tt.args, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("interpretArgs(%v) = %v, want nil", tt.args, err)
			}
			if cmd != tt.wantCmd {
				t.Fatalf("cmd = %q, want %q", cmd, tt.wantCmd)
			}
			if len(remotes) != tt.wantN {
				t.Fatalf("remotes = %v, want %d", remotes, tt.wantN)
			}
		})
	}
}

func TestFlagAddRejectsEmpty(t *testing.T) {
	var adds []string
	if err := parseAdd("", &adds); err == nil {
		t.Fatal("empty --add must be rejected")
	}
	if err := parseAdd("   ", &adds); err == nil {
		t.Fatal("whitespace --add must be rejected")
	}
	// A Unicode space is not padding: it must refuse, not be forgiven into
	// a working endpoint the way ASCII padding is trimmed.
	if err := parseAdd("\u2003http://127.0.0.1:8000", &adds); err == nil {
		t.Fatal("unicode-padded --add must be rejected")
	}
	if err := parseAdd("http://127.0.0.1:8000", &adds); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(adds, ","); got != "http://127.0.0.1:8000" {
		t.Fatalf("adds = %q", got)
	}
}

func TestValidateAddURL(t *testing.T) {
	tests := []struct {
		raw     string
		wantErr string // empty means accepted
	}{
		{raw: "http://127.0.0.1:8000"},
		{raw: "https://engine.example:443/v1"},
		{raw: "http://[::1]:8080"},
		{raw: "127.0.0.1:8000", wantErr: "http:// or https://"},
		{raw: "ftp://127.0.0.1:21", wantErr: "http:// or https://"},
		{raw: "http://", wantErr: "missing host"},
		{raw: "http://:8080", wantErr: "missing host"},
		{raw: "http://[]:8080", wantErr: "http:// or https://"},
		{raw: "http://[::1]:65536", wantErr: "port"},
		{raw: "http://localhost:"},
		{raw: "http://localhost:0"},
		{raw: "http://localhost:65536", wantErr: "port"},
		{raw: "http://localhost:999999999999999999999999", wantErr: "port"},
		{raw: "http://localhost:65535"},
		{raw: "http://user:pass@127.0.0.1:8000", wantErr: "userinfo"},
		{raw: "http://user@127.0.0.1:8000", wantErr: "userinfo"},
		// A credential in the query is one the audit log, the dashboard and
		// both reports echo whole, and it never works: every request appends
		// a path to the base.
		{raw: "http://127.0.0.1:8000?api_key=sk-secret", wantErr: "query"},
		{raw: "http://127.0.0.1:8000/?", wantErr: "query"},
		{raw: "http://127.0.0.1:8000/v1#secret", wantErr: "fragment"},
	}
	for _, tt := range tests {
		err := validateAddURL(tt.raw)
		if tt.wantErr == "" {
			if err != nil {
				t.Errorf("validateAddURL(%q) = %v, want nil", tt.raw, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("validateAddURL(%q) = %v, want error mentioning %q", tt.raw, err, tt.wantErr)
		}
	}
	var adds []string
	if err := parseAdd("not-a-url", &adds); err == nil {
		t.Fatal("scheme-less --add must be rejected")
	}
	if err := parseAdd("  https://10.0.0.5:8000  ", &adds); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(adds, ","); got != "https://10.0.0.5:8000" {
		t.Fatalf("trimmed --add stored %q", got)
	}
}

// The same endpoint named twice would be polled twice and summed twice, so it
// is a usage error rather than a second provider.
func TestParseAddRejectsDuplicate(t *testing.T) {
	var adds []string
	if err := parseAdd("http://127.0.0.1:8000/v1", &adds); err != nil {
		t.Fatal(err)
	}
	for _, dup := range []string{"http://127.0.0.1:8000/v1", " http://127.0.0.1:8000/v1/ "} {
		if err := parseAdd(dup, &adds); err == nil {
			t.Fatalf("parseAdd(%q) = nil error, want rejection as a duplicate", dup)
		}
	}
	// The NFD spelling a macOS terminal supplies is the same endpoint as
	// the NFC one, so it is a duplicate too rather than a second poll of
	// one engine (the fold remote.foldHost applies to a host name).
	var accented []string
	if err := parseAdd("http://caf\u00e9.example:8000/v1", &accented); err != nil {
		t.Fatal(err)
	}
	if err := parseAdd("http://cafe\u0301.example:8000/v1", &accented); err == nil {
		t.Fatal("parseAdd(NFD spelling of an added endpoint) = nil error, want rejection as a duplicate")
	}
	// The collector keys an endpoint with its host case folded and the
	// trailing dot dropped, so the same engine spelled with either is a
	// duplicate here too rather than a second spelling of one engine.
	if err := parseAdd("http://CAF\u00e9.EXAMPLE:8000/v1", &accented); err == nil {
		t.Fatal("parseAdd(case-spelled duplicate) = nil error, want rejection as a duplicate")
	}
	if err := parseAdd("http://caf\u00e9.example.:8000/v1/", &accented); err == nil {
		t.Fatal("parseAdd(trailing-dot duplicate) = nil error, want rejection as a duplicate")
	}
	if err := parseAdd("http://127.0.0.1:8000/v2", &adds); err != nil {
		t.Fatalf("a distinct endpoint must be accepted: %v", err)
	}
	if got := strings.Join(adds, ","); got != "http://127.0.0.1:8000/v1,http://127.0.0.1:8000/v2" {
		t.Fatalf("adds = %q", got)
	}
}

func TestValidateIngestAddr(t *testing.T) {
	tests := []struct {
		addr    string
		wantErr string
	}{
		{addr: "127.0.0.1:8420"},
		{addr: "[::1]:8420"},
		{addr: ":8420"},
		{addr: "0.0.0.0:0"},
		{addr: "localhost:8420"},
		{addr: "", wantErr: "not empty"},
		{addr: "   ", wantErr: "not empty"},
		// A Unicode space is not padding: it must refuse as host:port, not
		// be forgiven into an empty address the trim then rejects as such.
		{addr: "\u2003", wantErr: "host:port"},
		{addr: "\u2003127.0.0.1:8420", wantErr: "host:port"},
		{addr: "8420", wantErr: "host:port"},
		{addr: "0.0.0.0", wantErr: "host:port"},
		{addr: "127.0.0.1:http", wantErr: "port"},
		{addr: "127.0.0.1:65536", wantErr: "port"},
		{addr: "127.0.0.1:-1", wantErr: "port"},
	}
	for _, tt := range tests {
		err := validateIngestAddr(tt.addr)
		if tt.wantErr == "" {
			if err != nil {
				t.Errorf("validateIngestAddr(%q) = %v, want nil", tt.addr, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
			t.Errorf("validateIngestAddr(%q) = %v, want error mentioning %q", tt.addr, err, tt.wantErr)
		}
	}
}

// swapConfigLog points the config audit record at a buffer the test can read,
// and returns the func that puts the process logger back.
func swapConfigLog(w io.Writer) func() {
	configLogSwap.Set(func() *slog.Logger {
		return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	return func() { configLogSwap.Set(nil) }
}

func TestLogActiveConfig(t *testing.T) {
	// The prose line is what these subtests read; the audit record is read
	// only where a subtest asks for it, so the rest goes nowhere.
	configLogSwap.Set(func() *slog.Logger { return slog.New(slog.DiscardHandler) })
	t.Cleanup(func() { configLogSwap.Set(nil) })
	isolateToktopEnv(t)
	t.Setenv("OMNIROUTE_API_KEY", "")
	t.Setenv("TOKTOP_BEARER", "")

	t.Run("defaults name interval and ingest", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420"}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{}, 0, 0, false)
		got := buf.String()
		if !strings.Contains(got, "interval=1s") || !strings.Contains(got, "ingest=127.0.0.1:8420") {
			t.Fatalf("logActiveConfig() = %q, want interval and ingest", got)
		}
	})
	t.Run("log level is named as it applies", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420"}
		var buf strings.Builder
		t.Setenv(logcfg.LevelEnv, "WARNING")
		logActiveConfig(&buf, f, map[string]bool{}, 0, 0, false)
		if !strings.Contains(buf.String(), " log=warn") {
			t.Fatalf("logActiveConfig() = %q, want log=warn", buf.String())
		}
		buf.Reset()
		t.Setenv(logcfg.LevelEnv, "")
		logActiveConfig(&buf, f, map[string]bool{}, 0, 0, false)
		if strings.Contains(buf.String(), " log=") {
			t.Fatalf("logActiveConfig() = %q, want no log= when the variable is unset", buf.String())
		}
	})
	t.Run("no-ingest is named off", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, noIngest: true}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{}, 0, 0, false)
		if !strings.Contains(buf.String(), "ingest=off") {
			t.Fatalf("logActiveConfig() = %q, want ingest=off", buf.String())
		}
	})
	// The line on stderr reaches a terminal, so a value carrying an escape
	// sequence or a bidi override repainted the operator's screen while the
	// audit record of the same value, folded, was safe in the log. Both
	// copies come from one fold, and both name the same text.
	t.Run("control characters are folded in the line and the record alike", func(t *testing.T) {
		var line, record strings.Builder
		restore := swapConfigLog(&record)
		defer restore()
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420\x1b[31m\x1b[0m\u202e"}
		logActiveConfig(&line, f, map[string]bool{}, 0, 0, false)
		got, logged := line.String(), record.String()
		for _, out := range []string{got, logged} {
			if strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, '\u202e') {
				t.Errorf("logActiveConfig() wrote %q, want the value folded", out)
			}
		}
		if !strings.Contains(got, "ingest=127.0.0.1:8420") {
			t.Errorf("logActiveConfig() = %q, want the address itself still named", got)
		}
	})
	// A capture run is reproduced from the startup line: the render is a
	// bitmap that says nothing about the size it was asked for, so an
	// override the frame took must be on the line. The two reports that
	// replace the frame make the override unreachable, and an unreachable
	// one is named by warnIgnoredFrameEnv rather than claimed here.
	t.Run("a frame override in force is named", func(t *testing.T) {
		t.Setenv("TOKTOP_COLUMNS", "100")
		t.Setenv("TOKTOP_LINES", "40")
		var buf strings.Builder
		logActiveConfig(&buf, &cliFlags{interval: time.Second, once: true}, map[string]bool{}, 0, 0, false)
		got := buf.String()
		if !strings.Contains(got, " columns=100") || !strings.Contains(got, " lines=40") {
			t.Fatalf("logActiveConfig() = %q, want the frame size", got)
		}
		for _, tc := range []struct {
			name  string
			flags cliFlags
		}{
			{"plain", cliFlags{interval: time.Second, once: true, plain: true}},
			{"json", cliFlags{interval: time.Second, once: true, jsonOut: true}},
			{"no --once", cliFlags{interval: time.Second}},
		} {
			buf.Reset()
			logActiveConfig(&buf, &tc.flags, map[string]bool{}, 0, 0, false)
			if got := buf.String(); strings.Contains(got, " columns=") || strings.Contains(got, " lines=") {
				t.Fatalf("logActiveConfig() with %s = %q, want no frame size named", tc.name, got)
			}
		}
	})
	// A demo run replays from its seed and, when the operator pinned one,
	// from its origin. A run that crashes leaves the audit log and no report,
	// so the line has to carry both or the run cannot be reproduced from what
	// survived it.
	t.Run("demo names the seed and the pinned origin", func(t *testing.T) {
		var buf strings.Builder
		logActiveConfig(&buf, &cliFlags{interval: time.Second, demo: true, seed: 7, origin: "2026-01-01T00:00:00Z"},
			map[string]bool{}, 0, 0, false)
		got := buf.String()
		if !strings.Contains(got, " seed=7") || !strings.Contains(got, " origin=2026-01-01T00:00:00Z") {
			t.Fatalf("logActiveConfig() = %q, want the demo seed and origin", got)
		}
		buf.Reset()
		logActiveConfig(&buf, &cliFlags{interval: time.Second, demo: true, seed: 42},
			map[string]bool{}, 0, 0, false)
		if got := buf.String(); !strings.Contains(got, " seed=42") || strings.Contains(got, " origin=") {
			t.Fatalf("logActiveConfig() = %q, want the seed alone on a run that started on the wall clock", got)
		}
		buf.Reset()
		logActiveConfig(&buf, &cliFlags{interval: time.Second, seed: 7},
			map[string]bool{}, 0, 0, false)
		if strings.Contains(buf.String(), "seed=") {
			t.Fatalf("logActiveConfig() = %q, want no seed outside a demo run", buf.String())
		}
	})
	// --plain without --once is the live text report, not a no-op, so the
	// line names it there too: the record of a live run is what tells a
	// reader which report it was carrying.
	t.Run("a live plain run names the report", func(t *testing.T) {
		var buf strings.Builder
		logActiveConfig(&buf, &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", plain: true}, map[string]bool{}, 0, 0, false)
		got := buf.String()
		if !strings.Contains(got, " plain") {
			t.Errorf("logActiveConfig() = %q, want plain named on a live --plain run", got)
		}
		if strings.Contains(got, "once") {
			t.Errorf("logActiveConfig() = %q, want no once: this run is live", got)
		}
		buf.Reset()
		logActiveConfig(&buf, &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420"}, map[string]bool{}, 0, 0, false)
		if got := buf.String(); strings.Contains(got, "plain") {
			t.Errorf("logActiveConfig() = %q, want no plain on a dashboard run", got)
		}
	})
	// The line records the knobs that will actually apply, so a --plain that
	// --json replaced is not named: "once plain json" reads as two reports.
	t.Run("only the report that renders is named", func(t *testing.T) {
		for _, tc := range []struct {
			plain, jsonOut bool
			want           string
		}{
			{plain: true, want: "once plain"},
			{jsonOut: true, want: "once json"},
			{plain: true, jsonOut: true, want: "once json"},
		} {
			f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", once: true, plain: tc.plain, jsonOut: tc.jsonOut}
			var buf strings.Builder
			logActiveConfig(&buf, f, map[string]bool{}, 0, 0, false)
			got := buf.String()
			if !strings.Contains(got, tc.want) {
				t.Errorf("logActiveConfig(plain=%v, json=%v) = %q, want %q", tc.plain, tc.jsonOut, got, tc.want)
			}
			if tc.jsonOut && strings.Contains(got, "plain") {
				t.Errorf("logActiveConfig(plain=%v, json=%v) = %q, want no plain: the JSON report replaced it", tc.plain, tc.jsonOut, got)
			}
		}
	})
	t.Run("bearer value is never printed", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", bearer: "sk-secret"}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{"bearer": true}, 1, 0, false)
		got := buf.String()
		if strings.Contains(got, "sk-secret") {
			t.Fatalf("logActiveConfig() leaked bearer: %q", got)
		}
		if !strings.Contains(got, "bearer=set") {
			t.Fatalf("logActiveConfig() = %q, want bearer=set", got)
		}
	})
	t.Run("unused bearer is omitted", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", bearer: "sk-secret"}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{"bearer": true}, 0, 0, false)
		got := buf.String()
		if strings.Contains(got, "bearer") || strings.Contains(got, "sk-secret") {
			t.Fatalf("logActiveConfig() = %q, want no bearer without --add", got)
		}
	})
	// The startup line must name opencode only when its gate actually
	// resolved: the flag defaults on, but a build without the sqlite driver
	// reads nothing, and claiming otherwise would misreport the knob.
	t.Run("opencode named only when its gate resolved", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", agents: true, opencode: true}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{}, 0, 0, true)
		if got := buf.String(); !strings.Contains(got, " agents opencode-db") {
			t.Fatalf("logActiveConfig() = %q, want agents opencode-db", got)
		}
		buf.Reset()
		logActiveConfig(&buf, f, map[string]bool{}, 0, 0, false)
		if got := buf.String(); strings.Contains(got, "opencode-db") {
			t.Fatalf("logActiveConfig() = %q, want no opencode-db when the gate did not resolve", got)
		}
	})
	// The live dashboard hides stderr under the alt screen, so the startup
	// line alone is gone the moment the run reaches steady state. The audit
	// record is the copy that outlives it, and it has to carry the same knobs
	// as fields: a run cannot be reconstructed from prose.
	t.Run("knobs reach the audit log as fields", func(t *testing.T) {
		t.Setenv(logcfg.LevelEnv, "warning")
		var auditBuf bytes.Buffer
		restore := swapConfigLog(&auditBuf)
		t.Cleanup(restore)
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:0", agents: true}
		logActiveConfig(io.Discard, f, map[string]bool{}, 0, 2, true)
		got := auditBuf.String()
		for _, want := range []string{
			"level=INFO", `msg="toktop: config"`,
			"interval=1s", "ingest=127.0.0.1:0", "log=warn",
			"agents=true", "opencode-db=true", "ssh=2",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("audit record %q, want %s", got, want)
			}
		}
	})
	// A secret reaches neither copy: an audit record naming a bearer value is a
	// credential on disk, and the record outlives the run.
	t.Run("bearer stays unnamed in the audit record", func(t *testing.T) {
		var auditBuf bytes.Buffer
		restore := swapConfigLog(&auditBuf)
		t.Cleanup(restore)
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", bearer: "sk-secret"}
		logActiveConfig(io.Discard, f, map[string]bool{"bearer": true}, 1, 0, false)
		got := auditBuf.String()
		if strings.Contains(got, "sk-secret") {
			t.Fatalf("audit record leaked bearer: %q", got)
		}
		if !strings.Contains(got, "bearer=set") {
			t.Fatalf("audit record %q, want bearer=set", got)
		}
	})
	// bearer.Set runs after the config line and turns down a token carrying
	// CR or LF, so the run queries the --add endpoints unauthenticated. A
	// record reading bearer=set there describes a credential that is not in
	// force, and the 401s it would explain arrive with nothing naming the
	// cause.
	t.Run("a refused token is named refused, not set", func(t *testing.T) {
		f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420", bearer: "sk-secret\nghp_other"}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{"bearer": true}, 1, 0, false)
		got := buf.String()
		if strings.Contains(got, "bearer=set") {
			t.Fatalf("logActiveConfig() = %q, want bearer=refused: the token is turned down at Set", got)
		}
		if !strings.Contains(got, "bearer=refused") {
			t.Fatalf("logActiveConfig() = %q, want bearer=refused", got)
		}
		if strings.Contains(got, "ghp_other") {
			t.Fatalf("logActiveConfig() leaked bearer: %q", got)
		}
	})
	// --add names the engine a run measures and the origin the bearer token
	// rides to, and nothing else in the startup record names either: the
	// attach lines come later, and the dashboard shows an endpoint as a row
	// rather than as the address the operator typed. A record carrying only
	// that some were attached cannot be reproduced from.
	t.Run("every --add endpoint is named", func(t *testing.T) {
		f := &cliFlags{
			interval: time.Second,
			ingest:   "127.0.0.1:8420",
			adds:     []string{"http://127.0.0.1:11434", "https://api.example.com/v1"},
		}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{}, 2, 0, false)
		got := buf.String()
		for _, want := range []string{"add=http://127.0.0.1:11434", "add=https://api.example.com/v1"} {
			if !strings.Contains(got, want) {
				t.Errorf("logActiveConfig() = %q, want %s", got, want)
			}
		}
	})
	// The value is folded on the way out, so an endpoint spelled with a
	// terminal escape cannot repaint the operator's screen through the
	// startup line, the way one reaching the audit log would.
	t.Run("an --add endpoint is folded, never printed raw", func(t *testing.T) {
		f := &cliFlags{
			interval: time.Second,
			ingest:   "127.0.0.1:8420",
			adds:     []string{"http://host\x1b[2J:8000"},
		}
		var buf strings.Builder
		logActiveConfig(&buf, f, map[string]bool{}, 1, 0, false)
		got := buf.String()
		if strings.Contains(got, "\x1b") {
			t.Fatalf("logActiveConfig() = %q, want the escape sequence stripped", got)
		}
		if !strings.Contains(got, "add=http://host") {
			t.Fatalf("logActiveConfig() = %q, want the endpoint named", got)
		}
	})
}

// --opencode-db is on by default: --agents reads opencode's store without
// being asked, and --opencode-db=false is the opt-out.
func TestOpenCodeDBDefaultsOn(t *testing.T) {
	if f := registerFlags(); !f.opencode {
		t.Fatal("--opencode-db must default to true")
	}
}

func TestResolveBearer(t *testing.T) {
	t.Setenv("OMNIROUTE_API_KEY", "omni")
	t.Setenv("TOKTOP_BEARER", "tok")

	if got := resolveBearer("flag", true); got != "flag" {
		t.Errorf("explicit flag = %q, want flag", got)
	}
	if got := resolveBearer("", true); got != "" {
		t.Errorf("explicit empty = %q, want empty (must not fall through)", got)
	}
	if got := resolveBearer("", false); got != "omni" {
		t.Errorf("env fallback = %q, want omni first", got)
	}
	t.Setenv("OMNIROUTE_API_KEY", "")
	if got := resolveBearer("", false); got != "tok" {
		t.Errorf("second env = %q, want tok", got)
	}
	t.Setenv("TOKTOP_BEARER", "")
	if got := resolveBearer("", false); got != "" {
		t.Errorf("unset = %q, want empty", got)
	}
}

// A bearer variable holding nothing usable is a wrapper that failed to read
// its file, not a token: `export TOKTOP_BEARER=$(cat key)` on a missing file
// sets it to the empty string, and a token file with a trailing space trims
// away to nothing. Both used to win the precedence chain and authenticate
// nothing, while the startup line still read bearer=set.
func TestResolveBearerTrimsBlankValues(t *testing.T) {
	t.Setenv("OMNIROUTE_API_KEY", "omni")
	t.Setenv("TOKTOP_BEARER", "tok")

	if got := resolveBearer("  sk  ", true); got != "sk" {
		t.Errorf("whitespace-padded flag = %q, want sk", got)
	}
	t.Setenv("OMNIROUTE_API_KEY", "\n")
	if got := resolveBearer("", false); got != "tok" {
		t.Errorf("blank first env = %q, want the second source to win", got)
	}
	// bearer.Set folds a leading BOM TrimSpace leaves, so a BOM-only value
	// is blank too: it must fall through rather than win the chain, claim
	// bearer=set, and authenticate nothing.
	t.Setenv("OMNIROUTE_API_KEY", "\ufeff")
	if got := resolveBearer("", false); got != "tok" {
		t.Errorf("BOM-only first env = %q, want the second source to win", got)
	}
	t.Setenv("OMNIROUTE_API_KEY", "\ufeffreal")
	if got := resolveBearer("", false); got != "real" {
		t.Errorf("BOM-prefixed env = %q, want real", got)
	}
	t.Setenv("OMNIROUTE_API_KEY", "\ufeff")
	t.Setenv("TOKTOP_BEARER", "   ")
	if got := resolveBearer("", false); got != "" {
		t.Errorf("all blank = %q, want empty", got)
	}
	// The startup line reads the same resolution, so a blank variable cannot
	// leave it claiming bearer=set for a run that sends no token.
	f := &cliFlags{interval: time.Second, ingest: "127.0.0.1:8420"}
	var buf strings.Builder
	logActiveConfig(&buf, f, map[string]bool{}, 1, 0, false)
	if strings.Contains(buf.String(), "bearer") {
		t.Errorf("config line %q claims a bearer for blank env variables", buf.String())
	}
}

// A set-but-blank bearer variable is named where it can take effect: a --add
// endpoint attached and no --demo, which is the only run that sends a token.
// The wording follows the token actually in force, so a blank variable another
// source covered is not reported as leaving the run unauthenticated.
func TestWarnBlankBearer(t *testing.T) {
	tests := []struct {
		name       string
		omni       string
		setOmni    bool
		toktop     string
		setToktop  bool
		nAdd       int
		demo       bool
		inForce    bool
		wantStderr []string
		wantAbsent []string
	}{
		{name: "unset passes", nAdd: 1},
		{name: "a token is silent", omni: "sk", setOmni: true, nAdd: 1, inForce: true},
		{name: "no add endpoint passes", setToktop: true, nAdd: 0},
		{name: "demo passes", setToktop: true, nAdd: 1, demo: true},
		{name: "empty is named", setToktop: true, nAdd: 1, wantStderr: []string{"$TOKTOP_BEARER", "without a token"}},
		{name: "whitespace is named", omni: " \n", setOmni: true, nAdd: 1, wantStderr: []string{"$OMNIROUTE_API_KEY", "without a token"}},
		{name: "BOM-only is blank", omni: "\ufeff", setOmni: true, nAdd: 1, wantStderr: []string{"$OMNIROUTE_API_KEY", "without a token"}},
		{name: "both blank are named", setOmni: true, nAdd: 1, setToktop: true, wantStderr: []string{"$OMNIROUTE_API_KEY", "TOKTOP_BEARER", "without a token"}},
		// The two sources the resolver falls through to: the sibling variable
		// and an explicit --bearer. Both leave the run authenticated, so
		// claiming it is not would send the operator after a 401 this run
		// never produces.
		{name: "blank source under a token from the next one", setOmni: true, nAdd: 1, inForce: true, wantStderr: []string{"$OMNIROUTE_API_KEY", "ignored"}, wantAbsent: []string{"without a token"}},
		{name: "blank source under a flag token", setToktop: true, nAdd: 1, inForce: true, wantStderr: []string{"$TOKTOP_BEARER", "another source"}, wantAbsent: []string{"without a token"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for name, set := range map[string]bool{"OMNIROUTE_API_KEY": tt.setOmni, "TOKTOP_BEARER": tt.setToktop} {
				// Setenv marks the variable present, and a present-but-empty
				// one is the case this names, so the silent cases unset it
				// outright and the others set only the value under test.
				if !set {
					if err := os.Unsetenv(name); err != nil {
						t.Fatal(err)
					}
					// Restoring it as set-but-empty would hand every later
					// test the state this warns about, so the prior state is
					// saved and put back as it was found.
					if prev, ok := os.LookupEnv(name); ok {
						t.Cleanup(func() { _ = os.Setenv(name, prev) })
					} else {
						t.Cleanup(func() { _ = os.Unsetenv(name) })
					}
					continue
				}
				t.Setenv(name, map[string]string{"OMNIROUTE_API_KEY": tt.omni, "TOKTOP_BEARER": tt.toktop}[name])
			}
			got := captureStderr(t, func() { warnBlankBearer(tt.nAdd, tt.demo, tt.inForce) })
			for _, want := range tt.wantStderr {
				if !strings.Contains(got, want) {
					t.Errorf("warnBlankBearer() printed %q, want mention of %q", got, want)
				}
			}
			for _, unwanted := range tt.wantAbsent {
				if strings.Contains(got, unwanted) {
					t.Errorf("warnBlankBearer() printed %q, want no mention of %q", got, unwanted)
				}
			}
			if len(tt.wantStderr) == 0 && got != "" {
				t.Errorf("warnBlankBearer() printed %q, want silence", got)
			}
		})
	}
}

func TestValidateSSHKeyFlag(t *testing.T) {
	tests := []struct {
		name    string
		set     bool
		val     string
		wantErr string
	}{
		{name: "unset is fine", val: ""},
		{name: "a path is fine", set: true, val: "/home/u/.ssh/id_ed25519"},
		{name: "explicit empty rejected", set: true, val: "", wantErr: "not empty"},
		{name: "whitespace rejected", set: true, val: "   ", wantErr: "not empty"},
		// A Unicode space is not padding: it is a path that does not exist,
		// not an empty value, so it must not read as "not empty" here.
		{name: "unicode space is not empty", set: true, val: "\u2003"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSSHKeyFlag(tt.set, tt.val)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateSSHKeyFlag(%v, %q) = %v, want nil", tt.set, tt.val, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("validateSSHKeyFlag(%v, %q) = %v, want %q", tt.set, tt.val, err, tt.wantErr)
			}
		})
	}
}

func TestWarnBearerFlag(t *testing.T) {
	t.Run("unset is silent", func(t *testing.T) {
		t.Setenv("TOKTOP_BEARER", "x")
		if got := captureStderr(t, func() { warnBearerFlag(false, "") }); got != "" {
			t.Fatalf("unset printed %q", got)
		}
	})
	t.Run("token on argv warns", func(t *testing.T) {
		got := captureStderr(t, func() { warnBearerFlag(true, "sk") })
		if !strings.Contains(got, "process listings") {
			t.Fatalf("printed %q, want process listings", got)
		}
	})
	t.Run("empty overrides env", func(t *testing.T) {
		t.Setenv("TOKTOP_BEARER", "x")
		t.Setenv("OMNIROUTE_API_KEY", "")
		got := captureStderr(t, func() { warnBearerFlag(true, "") })
		if !strings.Contains(got, "empty --bearer") {
			t.Fatalf("printed %q, want empty --bearer", got)
		}
	})
	t.Run("empty with no env is silent", func(t *testing.T) {
		t.Setenv("TOKTOP_BEARER", "")
		t.Setenv("OMNIROUTE_API_KEY", "")
		if got := captureStderr(t, func() { warnBearerFlag(true, "") }); got != "" {
			t.Fatalf("printed %q, want silence", got)
		}
	})
	// resolveBearer skips a blank value, so a whitespace-only variable
	// overrides nothing; naming it as overridden reports a fallback that
	// never happened.
	t.Run("whitespace-only env is not reported as overridden", func(t *testing.T) {
		t.Setenv("TOKTOP_BEARER", " \t")
		t.Setenv("OMNIROUTE_API_KEY", "")
		if got := captureStderr(t, func() { warnBearerFlag(true, "") }); got != "" {
			t.Fatalf("printed %q, want silence", got)
		}
	})
	t.Run("every env fallback is named", func(t *testing.T) {
		for _, name := range bearerEnvVars {
			t.Setenv(name, "")
		}
		t.Setenv(bearerEnvVars[0], "x")
		got := captureStderr(t, func() { warnBearerFlag(true, "") })
		for _, name := range bearerEnvVars {
			if !strings.Contains(got, "$"+name) {
				t.Errorf("printed %q, want it to name $%s", got, name)
			}
		}
	})
}

// toktopEnvVars is derived from the tables the readers use, so a rename
// cannot leave the typo check answering about a name the code no longer
// reads. A name a reader does use and the map does not list is the failure
// this pins: warnUnknownEnv would report every export of it as a typo.
func TestKnownToktopEnvCoversEveryReader(t *testing.T) {
	want := []string{remote.PasswordEnv, logcfg.LevelEnv, screenshotFontEnv}
	for _, e := range frameEnvVars {
		want = append(want, e.name)
	}
	for _, name := range bearerEnvVars {
		if strings.HasPrefix(name, "TOKTOP_") {
			want = append(want, name)
		}
	}
	for _, name := range want {
		if !toktopEnvVars[name] {
			t.Errorf("toktopEnvVars does not list $%s, which a reader uses", name)
		}
	}
	for _, e := range frameEnvVars {
		if !strings.HasPrefix(e.name, "TOKTOP_") {
			t.Errorf("frameEnvVars carries %q, which warnUnknownEnv never checks", e.name)
		}
	}
}

// The --once frame is rendered from frameEnvVars, so a variable the table
// lists has to be one it sizes: a table entry that names a pair and bounds
// the renderer ignores produces a capture sized by something other than what
// the startup line reported.
func TestFrameEnvVarsSizeTheOnceFrame(t *testing.T) {
	var width, lines int
	for _, e := range frameEnvVars {
		if e.width {
			width++
		} else {
			lines++
		}
	}
	if width != 1 || lines != 1 {
		t.Fatalf("frameEnvVars has %d width entries and %d height entries, want one each", width, lines)
	}
}

// foreignEnvVars is what warnMisspelledEnv resolves a variable against, and
// it has no prefix rule behind it: a reader this build consults that the list
// omits is a misspelling nothing can name, which is the same silent fallback
// every entry there exists to close. toktopEnvVars has the test above; this
// is the other half.
func TestKnownForeignEnvCoversEveryReader(t *testing.T) {
	known := nearMissNames()
	for _, want := range []string{
		agentusage.GauntletHomeEnv,
		agentusage.KimiHomeEnv,
		agentusage.XDGDataHomeEnv,
		remote.XDGConfigHomeEnv,
		remote.AgentSockEnv,
	} {
		if !slices.Contains(known, want) {
			t.Errorf("nearMissNames() does not list $%s, which a reader uses", want)
		}
	}
	// The non-TOKTOP_ bearer source is the first one a token is resolved
	// from, so a misspelling of it falls through to the next with nothing
	// naming the cause.
	for _, want := range selfupdate.TokenEnvVars() {
		if !slices.Contains(known, want) {
			t.Errorf("nearMissNames() does not list $%s, which a reader uses", want)
		}
	}
	for _, name := range bearerEnvVars {
		if !strings.HasPrefix(name, "TOKTOP_") && !slices.Contains(known, name) {
			t.Errorf("nearMissNames() does not list $%s, the bearer fallback a reader uses", name)
		}
	}
	// HOME, USER and USERNAME are read but deliberately absent: they are
	// named by the platform, and a near-miss rule over names this short
	// fires on Path, TERM and ProgramFiles rather than on a misspelling. The
	// exclusion is asserted so the list cannot quietly grow to cover them and
	// turn every ordinary variable into a warning.
	for _, name := range []string{"HOME", "USER", "USERNAME", "PROCESSOR_IDENTIFIER", "WINDIR", "LC_NUMERIC", "LC_COLLATE", "LC_ALL", "LANG"} {
		if slices.Contains(known, name) {
			t.Errorf("nearMissNames() lists $%s, which is too short or platform-named to check", name)
		}
	}
	// Every name the list carries is one it can actually compare against: a
	// name at or below nearMissMinLen never reaches the edit-distance pass,
	// so listing it claims a misspelling check that cannot fire.
	for _, name := range known {
		if len(name) < nearMissMinLen {
			t.Errorf("nearMissNames() lists $%s, shorter than nearMissMinLen (%d), so it is never compared",
				name, nearMissMinLen)
		}
		if strings.HasPrefix(name, "TOKTOP_") {
			continue // the prefix pass in warnUnknownEnv owns those
		}
		if !slices.Contains(foreignEnvVars, name) {
			t.Errorf("nearMissNames() lists $%s with no TOKTOP_ prefix, but foreignEnvVars does not", name)
		}
	}
}

func TestRoutableBind(t *testing.T) {
	tests := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8420", false},
		{"[::1]:8420", false},
		{"localhost:8420", false},
		{"localhost.:8420", false},
		{"box.internal:8420", true}, // a name is routable unless it says localhost
		{"invalid-no-port", false},
		{"", false},
		{":8420", true},
		{"0.0.0.0:8420", true},
		{"[::]:8420", true},
		{"192.168.1.7:8420", true},
	}
	for _, tt := range tests {
		if got := routableBind(tt.addr); got != tt.want {
			t.Errorf("routableBind(%q) = %v, want %v", tt.addr, got, tt.want)
		}
	}
}

func TestWarnInsecureAdd(t *testing.T) {
	tests := []struct {
		name string
		adds []string
		want string
	}{
		{"plain http remote", []string{"http://gpu-box:8000/v1"}, "cleartext"},
		{"plain http local", []string{"http://127.0.0.1:11434/v1"}, ""},
		{"plain http localhost", []string{"http://localhost:8000/v1"}, ""},
		{"https remote", []string{"https://api.example.com/v1"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := captureStderr(t, func() { warnInsecureAdd(tt.adds) })
			if tt.want == "" {
				if got != "" {
					t.Fatalf("printed %q, want silence", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("printed %q, want %q", got, tt.want)
			}
		})
	}
}

// A $GITHUB_TOKEN that is set but blank sends no Authorization header, and the
// anonymous rate-limit error then advises setting the very variable the
// operator already set. It is named at startup so the misconfiguration reads
// as itself rather than as a first run that has never authenticated.
func TestWarnBlankGitHubToken(t *testing.T) {
	tests := []struct {
		name     string
		token    string
		set      bool
		fallback string
		want     string
	}{
		{name: "unset is silent", set: false},
		{name: "empty is named", set: true, token: "", want: "is set but blank"},
		{name: "whitespace is named", set: true, token: "  \t", want: "is set but blank"},
		{name: "trailing newline alone is named", set: true, token: "\n", want: "is set but blank"},
		{name: "BOM-only is blank", set: true, token: "\ufeff", want: "is set but blank"},
		{name: "a token is silent", set: true, token: "ghp_x"},
		{name: "a token with a stripped newline is silent", set: true, token: "ghp_x\n"},
		{name: "gh token alone is silent", fallback: "ghp_y"},
		{name: "blank github covered by gh is named as ignored", set: true, token: "", fallback: "ghp_y", want: "is ignored"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// os.Unsetenv has no restoring counterpart, so the unset case
			// would take the caller's $GITHUB_TOKEN with it and every later
			// test in the package would see it gone.
			for _, name := range selfupdate.TokenEnvVars() {
				if prev, ok := os.LookupEnv(name); ok {
					t.Cleanup(func() { _ = os.Setenv(name, prev) })
				} else {
					t.Cleanup(func() { _ = os.Unsetenv(name) })
				}
				os.Unsetenv(name)
			}
			if tt.set {
				t.Setenv(selfupdate.TokenEnv, tt.token)
			}
			if tt.fallback != "" {
				t.Setenv(selfupdate.TokenFallbackEnv, tt.fallback)
			}
			got := captureStderr(t, warnBlankGitHubToken)
			if tt.want == "" {
				if got != "" {
					t.Fatalf("printed %q, want silence", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("printed %q, want %q", got, tt.want)
			}
		})
	}
}

// A run whose stdout is not a terminal refuses the live UI with tty_required
// (exit 4) instead of painting or waiting. The message has to name the mode
// actually running: --plain renders no frame and opens no alt screen, so
// telling that reader "the live dashboard needs one" names a mode they did
// not ask for and hides the flag they did pass. -o text keeps the human
// line. Piped stdout with no -o resolves to JSON, which replaces --plain
// (the warnings above the envelope say so), so a bare piped --plain names
// the dashboard it actually became, never the text report it was replaced
// by. Drives the real binary, since the gate reads os.Stdout's fd and no
// in-process writer can make stdout a terminal or not one.
func TestNonTTYMessageNamesTheRunningMode(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "toktop")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	for _, tt := range []struct {
		args []string
		want string
		json bool
	}{
		{[]string{"--plain"}, "the live dashboard needs one", true},
		{[]string{"-o", "json", "--plain"}, "the live dashboard needs one", true},
		{[]string{}, "the live dashboard needs one", true},
		{[]string{"-o", "text", "--plain"}, "the live text report needs one", false},
		{[]string{"-o", "text"}, "the live dashboard needs one", false},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			cmd := exec.Command(bin, tt.args...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			// The child inherits a pipe for stdout, so the gate fires;
			// without that it is taken or skipped by whatever terminal the
			// test run happens to have.
			err := cmd.Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != exitTTYRequired {
				t.Fatalf("%v exit = %v, want %d\nstderr: %s", tt.args, err, exitTTYRequired, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("%v stderr = %q, want it to name %q", tt.args, stderr.String(), tt.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("%v wrote %d bytes to stdout on tty_required", tt.args, stdout.Len())
			}
			last := lastLine(stderr.String())
			if tt.json {
				var doc struct {
					Error struct {
						Kind string `json:"kind"`
					} `json:"error"`
				}
				if err := json.Unmarshal([]byte(last), &doc); err != nil {
					t.Fatalf("last stderr line is not the envelope: %v\n%s", err, last)
				}
				if doc.Error.Kind != "tty_required" {
					t.Errorf("kind = %q, want tty_required", doc.Error.Kind)
				}
			} else if strings.HasPrefix(strings.TrimSpace(last), "{") {
				t.Errorf("-o text stderr is JSON: %s", last)
			}
		})
	}
}

func lastLine(s string) string {
	s = strings.TrimRight(s, "\n")
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}
