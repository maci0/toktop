package main

import (
	"flag"
	"io"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// The top-level FlagSet: registration, defaults and mode validation.

// topFS is toktop's own FlagSet rather than flag.CommandLine, so a parse
// failure is reported in the long flag spelling the help screen and the
// README use, and so `toktop --help` under a test binary does not list that
// binary's own --test.* flags. ContinueOnError keeps Parse from calling
// os.Exit itself: main prints the error and the usage screen, then exits 2.
var topFS = flag.NewFlagSet("toktop", flag.ContinueOnError)

type cliFlags struct {
	demo      bool
	adds      []string
	probeSecs int
	interval  time.Duration
	ingest    string
	noIngest  bool
	agents    bool
	opencode  bool
	once      bool
	plain     bool
	jsonOut   bool
	output    string
	noColor   bool
	frames    int
	noReload  bool
	seed      int64
	origin    string
	sshKey    string
	bearer    string
	showVer   bool
	showHelp  bool
}

var (
	cli       cliFlags
	flagsOnce sync.Once
)

// resetTopFlags prepares topFS for a fresh Parse: defaults restored, visited
// set and leftover args cleared. registerFlags only binds once, so without
// this a second runMain in one process (every test that drives runMain)
// inherits the first parse's values and leftovers — a mistyped-subcommand
// failure leaves its arg in topFS.Args(), and the next parse fails on it.
func resetTopFlags() *cliFlags {
	cli = cliFlags{}
	topFS = flag.NewFlagSet("toktop", flag.ContinueOnError)
	flagsOnce = sync.Once{}
	registerFlags()
	return &cli
}

// registerFlags binds the top-level flags once and returns them. It is the
// read-only registration other commands use to list flags (help, completion):
// it never resets, because those readers share the one FlagSet runMain parses.
func registerFlags() *cliFlags {
	flagsOnce.Do(func() {
		topFS.BoolVar(&cli.demo, "demo", false, "run against a simulated fleet instead of real backends")
		topFS.IntVar(&cli.probeSecs, "probe", 0, "auto-probe every N seconds (0=off, max "+core.FormatInt(probeSecsMax)+"; each engine is probed at most every "+core.FormatInt(int64(probeCadenceFloor/time.Second))+"s; with --demo, every N simulated seconds)")
		topFS.DurationVar(&cli.interval, "interval", time.Second, "poll interval as a Go duration such as 1s or 500ms (min 50ms, max 1h)")
		topFS.StringVar(&cli.ingest, "ingest", "127.0.0.1:8420", "agent event ingest listen address (host:port)")
		topFS.BoolVar(&cli.noIngest, "no-ingest", false, "disable the agent event HTTP endpoint")
		topFS.BoolVar(&cli.agents, "agents", false, "watch AI coding agents on this machine by reading their session transcripts")
		// The default is appended by defaultDoc as "(default true)", the same
		// way --ingest and --frames carry theirs; a "default on" left in the
		// usage string printed the default twice, in two spellings.
		topFS.BoolVar(&cli.opencode, "opencode-db", true, "with --agents: read opencode's SQLite session database (needs a build with -tags sqlite; --opencode-db=false skips it)")
		topFS.BoolVar(&cli.once, "once", false, "render one snapshot and exit (non-interactive; use when piping; JSON when stdout is not a terminal, -o text keeps the frame)")
		topFS.BoolVar(&cli.plain, "plain", false, "render a linear text report instead of the dashboard frame (screen-reader friendly; on under TERM=dumb, and --plain=false turns it off); with --once it prints one report and exits, without it the report stays live and keeps the keys; JSON output replaces it")
		topFS.BoolVar(&cli.jsonOut, "json", false, "with --once or snapshot: print the snapshot as JSON on stdout instead of a frame (same as --output json; replaces the text report)")
		topFS.StringVar(&cli.output, "output", "auto", "snapshot format: auto, text, or json (auto is text on a terminal and JSON otherwise; an explicit value wins, including text when piping)")
		topFS.StringVar(&cli.output, "o", "auto", "snapshot format: auto, text, or json (auto is text on a terminal and JSON otherwise; an explicit value wins, including text when piping)")
		topFS.BoolVar(&cli.noColor, "no-color", false, "strip terminal styling (same as NO_COLOR=1)")
		// The plain and JSON reports render the last snapshot alone, so a count
		// above one buys only the wait before rendering. Stated here because
		// warnIgnoredFlags says exactly that at run time, and a warning the help
		// screen did not predict reads as a bug rather than as a limit.
		topFS.IntVar(&cli.frames, "frames", 2, "with --once: snapshots to accumulate before rendering (max "+core.FormatInt(core.HistoryLen)+"); with --plain or --json only the wait before rendering changes")
		topFS.BoolVar(&cli.noReload, "no-hot-reload", false, "disable restart-on-rebuild (dev convenience)")
		topFS.Int64Var(&cli.seed, "seed", 42, "demo RNG seed")
		topFS.StringVar(&cli.origin, "origin", "", "with --demo: RFC3339 or Unix-seconds instant the simulated timeline starts at, so a seed replays byte for byte; unpinned, it starts at the wall clock and the report names that start instant as demo_origin (a one-shot --seed without --origin is refused)")
		topFS.StringVar(&cli.sshKey, "ssh-key", "", "private key for ssh:// targets (overrides ~/.ssh/config)")
		topFS.StringVar(&cli.bearer, "bearer", "", "bearer token sent to --add endpoints only (OmniRoute etc.)")
		topFS.BoolVar(&cli.showVer, "version", false, "print version and exit")
		topFS.BoolVar(&cli.showVer, "v", false, "print version and exit")
		topFS.BoolVar(&cli.showHelp, "help", false, "show help and exit")
		topFS.BoolVar(&cli.showHelp, "h", false, "show help and exit")
		topFS.Func("add", "attach an openai-compatible backend http(s) URL (repeatable, once per endpoint)", func(v string) error {
			return parseAdd(v, &cli.adds)
		})
		// Parse errors are reported by main, not by the flag package: the
		// package's own message and usage would be printed in its single-dash
		// spelling, beside the long form main prints. -h/--help are real flags
		// so they are parsed, not intercepted, and land on stdout with exit 0.
		topFS.SetOutput(io.Discard)
		topFS.Usage = func() {}
	})
	return &cli
}
