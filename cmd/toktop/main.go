// Command toktop watches local and remote inference engines, reports token
// throughput and host vitals, and accepts usage events from AI coding agents.
//
// It is the only package allowed to wire the rest of the module together: every
// internal package is a leaf that something here starts and stops, so the
// layering in docs/ARCHITECTURE.md is enforced rather than merely described.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/maci0/toktop/agentusage"
	"github.com/maci0/toktop/internal/agentwatch"
	"github.com/maci0/toktop/internal/bearer"
	"github.com/maci0/toktop/internal/collector"
	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/demo"
	"github.com/maci0/toktop/internal/ingest"
	"github.com/maci0/toktop/internal/logcfg"
	"github.com/maci0/toktop/internal/remote"
	"github.com/maci0/toktop/internal/selfreload"
	"github.com/maci0/toktop/internal/ui"
)

func main() { os.Exit(runMain()) }

// runMain carries the exit code rather than exiting. os.Exit runs no defers,
// so an exit from the body below released the signal context and the ingest
// listener by kernel teardown alone, and the deferred srv.Close read as a
// guaranteed close when nothing called it.
func runMain() int {
	// A reader that closes the pipe early (`toktop version | true`,
	// `toktop --once | head -1`) must leave the exit code at 0, which is what
	// the help screen promises and what outputStatus returns for a broken
	// pipe. The Go runtime re-raises SIGPIPE with its default disposition for
	// a write to stdout, so the process died of signal 13 (141 to a shell)
	// before the write ever returned the EPIPE isBrokenPipe looks for. With
	// SIGPIPE ignored the write returns EPIPE instead, and the documented
	// contract holds whatever the reader does.
	signal.Ignore(syscall.SIGPIPE)

	// -o, --output, and --json are accepted before the subcommand, which is
	// how a caller selects the format without knowing which word comes first.
	args, leading, peelErr := peelLeadingOutput(os.Args[1:])
	if peelErr != nil {
		reportError(leading.modeName(), "usage", peelErr.Error(), "see 'toktop --help'")
		return exitUsage
	}
	forceOnce := false
	helpOrigin := ""
	if len(args) > 0 {
		// Subcommands taken before flag parsing so their own flags
		// (`update --check`) are not rejected by the top-level FlagSet, and so
		// `toktop help --anything` never dies as an unknown flag. Output flags
		// are dropped first: the success bytes of these commands do not change
		// for -o, and an unknown value is still a usage error.
		switch args[0] {
		case "update":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			code := runUpdateMode(ctx, os.Stdout, args[1:], leading.mode)
			stop()
			return code
		case "help":
			return runHelpMode(os.Stdout, args[1:], leading.mode)
		case "version":
			return runVersionMode(os.Stdout, args[1:], leading.mode)
		case "completion":
			return runCompletionMode(os.Stdout, args[1:], leading.mode)
		case "schema":
			// No config, no credentials, no network: the document is this binary.
			return runSchema(os.Stdout, args[1:], leading.mode)
		case "snapshot":
			forceOnce = true
			helpOrigin = "snapshot"
			args = args[1:]
		case "dashboard":
			helpOrigin = "dashboard"
			args = args[1:]
		}
	}

	f := resetTopFlags()
	// The flag package reports a bad flag in its own single-dash spelling;
	// flagParseError restores the long form so the error names the flag as
	// the help screen and the README document it.
	parseErr := topFS.Parse(args)
	// Format for a parse failure comes from the flags that did parse as
	// output flags. A bad value still reports itself, in the mode those
	// flags selected, or in auto when they did not.
	format := leading.modeName()
	absorbedSpec := leading
	if absorbed, aerr := absorbOutput(leading, args); aerr == nil {
		format = absorbed.modeName()
		absorbedSpec = absorbed
	}
	// An unknown flag does not swallow a --help or --version written beside
	// it: `toktop --help --bogus` printed the screen and exited 0 where it
	// had printed the complaint and exited 2. Only that one failure is
	// answered, so a bad value or a missing argument still reports itself.
	switch explicitHelpArg(args, parseErr) {
	case "help":
		// The caller's format rides along: a write failure on this screen
		// is reported in it, exactly as the showHelp path below reports
		// one. Hardcoding text here made `-o json --help --bogus` answer
		// a prose write error where `-o json --help` answered the envelope.
		return runHelpMode(os.Stdout, nil, format)
	case "version":
		return runVersionMode(os.Stdout, nil, format)
	}
	if parseErr != nil {
		subHint := subcommandFlagHint(unknownFlagName(parseErr))
		flagHint := ""
		if subHint == "" {
			flagHint = flagSuggestion(unknownFlagName(parseErr), topFS)
		}
		msg := flagParseError(parseErr) + valueHint(parseErr) + subHint + flagHint
		if resolvedFormat(format) == "json" {
			reportError(format, "usage", msg, "see 'toktop --help'")
		} else {
			fmt.Fprintf(os.Stderr, "toktop: %s (see 'toktop --help')\n", core.SanitizeText(msg))
		}
		return exitUsage
	}

	// Leftovers are forwarded so `toktop --help update` matches
	// `toktop help update`, and `toktop --version extra` is a usage error
	// like `toktop version extra`.
	if f.showHelp {
		return runHelpOrigin(os.Stdout, topFS.Args(), format, helpOrigin)
	}
	if f.showVer {
		return runVersionMode(os.Stdout, topFS.Args(), format)
	}
	// --no-color is the flag form of NO_COLOR: it strips terminal styling
	// for this run whatever the environment says, and a --no-color=false
	// leaves the environment's answer standing (termenv reads NO_COLOR
	// itself). Setting the variable is how the renderers already hear it:
	// lipgloss resolves its profile from the environment on first use, and
	// nothing has rendered yet at this point. A plain or JSON run paints
	// no colour either way, so this is a no-op there rather than a warning.
	if f.noColor {
		os.Setenv("NO_COLOR", "1")
	}
	log.SetFlags(0)

	explicit := map[string]bool{}
	topFS.Visit(func(fl *flag.Flag) { explicit[fl.Name] = true })
	if forceOnce {
		f.once = true
	}
	merged, ferr := mergeOutput(leading, f, explicit, args)
	if ferr != nil {
		reportError(merged, "usage", ferr.Error(), "see 'toktop --help'")
		return exitUsage
	}
	format = merged
	// JSON for the snapshot only when the selected format is json. auto on a
	// terminal stays text, and a piped auto becomes json here. The explicit
	// set is not marked "json" for that, so a warning about --json does not
	// fire for a caller who never passed it. Presence in the FlagSet is not
	// the choice either: '--json=false' visits "json" with a false value,
	// so the effective last value decides, and a false one warns about
	// nothing.
	// absorbedSpec is this run's scan fold, so its json half is the last
	// --json this caller wrote. f.jsonOut also reads a previous
	// in-process run's resolved auto (see mergeOutput), so it must not
	// count as this caller's flag here either; resolvedFormat below is
	// what sets jsonOut for the snapshot itself.
	jsonFlag := absorbedSpec.json
	f.jsonOut = resolvedFormat(format) == "json"
	if jsonFlag {
		explicit["json"] = true
	} else {
		delete(explicit, "json")
	}
	// TERM=dumb is the terminal's own statement that it cannot paint the
	// drawn frame: no color, no cursor addressing, and the box/braille
	// glyphs the frame spends on charts read as noise or nothing through
	// the assistive tech that setting usually rides with (WCAG 1.1.1).
	// Default a text run to the linear report there, the same words in
	// reading order with no alt screen. An explicit --plain=false is the
	// opt-out (presence alone is not the choice, as with --json above),
	// and JSON replaces the report either way, so neither is overridden.
	if !f.jsonOut && !explicit["plain"] && core.TrimASCIIWS(os.Getenv("TERM")) == "dumb" {
		f.plain = true
	}

	if err := validateFlags(f.once, f.interval, f.probeSecs, f.frames); err != nil {
		return usageFail(format, err.Error())
	}
	if err := validateLogLevelEnv(); err != nil {
		return usageFail(format, err.Error())
	}
	// Parsed before anything reads it, and only where it is read: --origin
	// configures the demo timeline, so a non-demo run has no use for it
	// (cfg.DemoOrigin below is set only from the demo branch).
	origin, err := resolveOrigin(f.demo, f.origin)
	if err != nil {
		return usageFail(format, err.Error())
	}
	if err := requireSeededOrigin(f.demo, f.once, explicit["seed"], origin); err != nil {
		return usageFail(format, err.Error())
	}
	// A demo run's audit lines ride the simulated clock from the first
	// record (the config line below), not only from the demo branch: a
	// replay whose frames and later lines replay but whose first line reads
	// whenever the process ran still cannot be diffed whole. Before the
	// source exists the clock reads the pinned origin; the demo branch
	// replaces it with the source's own Now.
	if f.demo && !origin.IsZero() {
		logcfg.SetNow(func() time.Time { return origin })
	}
	// agentusage is a package other programs embed, so it audits through the
	// process logger until a host hands it one. Here that host is toktop:
	// after this line a transcript walk that could not finish lands in the
	// same audit stream as everything else, at the floor validated above.
	agentusage.SetLogger(logcfg.Logger())
	// The default slog logger gets the same audit handler, stamped and
	// home-folded like every other line. core.TickWith recovers a panicking
	// pass through slog.Default, and inner packages read the default for
	// their own fallbacks: without this line those panics land on the
	// standard handler's fresh stderr line under the alt screen, which a
	// restarted terminal never sees, and the audit log holds nothing saying
	// why the loop or the frame ended.
	slog.SetDefault(logcfg.Logger())
	// The plain report and the JSON report render no sized frame, so a frame
	// override is named as unused there rather than validated: rejecting
	// TOKTOP_COLUMNS=10 for a frame that is never composed aborts a run
	// whose output does not read the variable at all.
	if f.once && !f.plain && !f.jsonOut {
		if err := validateOnceEnv(); err != nil {
			return usageFail(format, err.Error())
		}
	}

	// Leftover args before the TTY check: a piped `toktop help` or
	// `toktop http://host` must name that mistake, not "stdout is not a terminal".
	cmd, remoteTargets, err := interpretArgs(topFS.Args())
	if err != nil {
		return usageFail(format, err.Error())
	}
	switch cmd {
	case "help":
		return runHelpMode(os.Stdout, remoteTargets, format)
	case "version":
		return runVersionMode(os.Stdout, nil, format)
	case "completion":
		return runCompletionMode(os.Stdout, remoteTargets, format)
	case "schema":
		return runSchema(os.Stdout, remoteTargets, format)
	}
	// Targets are parsed here, before the TTY check below, so a malformed
	// ssh:// URL is named as the mistake it is rather than reported as
	// "stdout is not a terminal" when the run is piped or redirected.
	targets, dupTargets, err := remote.ParseTargets(remoteTargets)
	if err != nil {
		// The fold, like every other startup diagnostic here: an unreadable
		// ~/.ssh/config is reported by the os error, which carries the path
		// it tried and so the account.
		return usageFail(format, core.RedactHome(err.Error()))
	}
	for _, dup := range dupTargets {
		fmt.Fprintf(os.Stderr, "toktop: %s named more than once; attaching it once\n", operatorText(dup.Host))
	}

	if err := validateSSHKeyFlag(explicit["ssh-key"], f.sshKey); err != nil {
		return usageFail(format, err.Error())
	}
	// Both halves of opencode's gate, resolved once before the config line:
	// the sqlite build tag decides whether the driver is linked in, and
	// --opencode-db (on unless explicitly disabled) whether it is opened.
	// EnableOpenCodeDB must run before any watcher for opencode is built.
	opencodeOn := f.agents && f.opencode && agentusage.EnableOpenCodeDB(true)
	if f.agents && f.opencode && !opencodeOn && explicit["opencode-db"] {
		// Silence here would look like an agent that generates nothing.
		fmt.Fprintln(os.Stderr, "toktop: --opencode-db needs a build with -tags sqlite; opencode will report no tokens")
	}
	warnUnknownEnv()
	// targets, not remoteTargets, in every remote count below and at the
	// logActiveConfig call: ParseTargets only collapses repeats, so no branch
	// here changes answer, but a count that means "ssh connections this run
	// opens" has to come from one place.
	warnIgnoredFlags(explicit, f, len(f.adds), len(targets))
	warnIgnoredOutput(explicit, f, leading)
	warnIgnoredFrameEnv(f.once, f.plain, f.jsonOut)
	needsUser := false
	for _, t := range targets {
		if t.User == "" {
			needsUser = true
			break
		}
	}
	warnUnusedEnv(explicit["bearer"], f.demo, f.noIngest, f.agents, len(f.adds), len(targets), needsUser)
	warnIgnoredGauntletHome(f.agents)
	warnIgnoredXDGHome(opencodeOn, !f.demo && len(targets) > 0, f.agents)
	if !f.noIngest {
		if err := validateIngestAddr(f.ingest); err != nil {
			return usageFail(format, err.Error())
		}
	}
	if f.sshKey != "" && !f.demo && len(targets) > 0 {
		resolved, err := remote.ResolveKeyFile(f.sshKey)
		if err != nil {
			return usageFail(format, "--ssh-key: "+err.Error())
		}
		f.sshKey = resolved
	}

	if f.agents {
		if err := loadAgentDefs(); err != nil {
			// Every LoadDefinitions failure names the file it read, which
			// lives under $HOME unless GAUNTLET_HOME says otherwise, so the
			// home is folded to "~": this line is the only record of what is
			// wrong with the file, and it gets pasted into issues.
			return usageFail(format, core.RedactHome(err.Error()))
		}
		// The definitions file was found, so a home that cannot place the
		// built-in stores did not stop the run; say so rather than leaving
		// every compiled-in agent reporting no tokens.
		warnIgnoredUserHome()
	}

	if !f.once && !term.IsTerminal(int(os.Stdout.Fd())) {
		// The live dashboard paints with alt-screen sequences; piped or
		// redirected they are garbage bytes in the capture. snapshot and
		// --once are the supported way to get output without a terminal.
		// The command refuses rather than waiting on a UI that cannot paint.
		//
		// --plain is named as itself rather than as the dashboard: it renders
		// no frame and opens no alt screen, so telling a reader who asked for
		// the linear text report that "the live dashboard needs one" names a
		// mode they did not ask for, and hides that --plain is the only flag
		// they passed. The gate is unchanged; only the message follows the
		// mode actually running. A --plain the resolved JSON format has
		// already replaced is no longer the mode running (the warnings
		// above say so), so it keeps the dashboard wording and its hint:
		// the old branch sent `-o json --plain` readers to `--once --plain`,
		// which still replaces --plain with JSON.
		msg := "stdout is not a terminal; the live dashboard needs one (use --once for static output)"
		hint := "use --once or snapshot for static output"
		if f.plain && !f.jsonOut {
			msg = "stdout is not a terminal; the live text report needs one (use --once --plain for static output)"
			hint = "use --once --plain or snapshot for static output"
		}
		reportError(format, "tty_required", msg, hint)
		return exitTTYRequired
	}

	// targets, not remoteTargets: remote.ParseTargets collapsed the repeated
	// spellings of one host, so counting the raw arguments reported more
	// ssh connections than the run opened.
	logActiveConfig(os.Stderr, f, explicit, len(f.adds), len(targets), opencodeOn)

	// The host-key store's integrity pass, once per run, before any subsystem
	// starts and whether or not this run dials an ssh host. It recovers a
	// store an interrupted write left missing, rewrites a copy that cannot
	// recover one, settles a restore the operator performed by hand, and
	// clears a superseded copy beside a store that parses. Every one of those
	// is a state the next connect would otherwise be the first to find, so a
	// run that only attached to http:// endpoints, or ran --demo, or did a
	// local --once, left all four exactly as it found them: the store is the
	// only state toktop writes and its copy the only backup of it, so whether
	// this run uses the store is not what decides whether it is safe. Each
	// step reports itself when it acts, so a healthy run pays one stat per
	// file and writes nothing.
	remote.CheckStore()

	// Only when --ingest was given explicitly should an unusable listen
	// address abort the run; the default-enabled endpoint degrades gracefully.
	ingestSet := explicit["ingest"]

	// Bearer token for gateways that require API keys (OmniRoute et al).
	// An explicit --bearer, even empty, wins so "not set" and "set to empty"
	// stay distinct; otherwise OMNIROUTE_API_KEY then TOKTOP_BEARER.
	// inForce records whether a token was actually installed, since a token
	// Set refuses crosses no request and the blank-variable warning below
	// reports against what the run sends rather than what was offered.
	inForce := false
	if tok := resolveBearer(f.bearer, explicit["bearer"]); tok != "" {
		if err := bearer.Set(tok); err != nil {
			fmt.Fprintf(os.Stderr, "toktop: %s; the engine will be queried unauthenticated\n", core.SanitizeText(err.Error()))
		} else {
			inForce = true
			// Only when a token is in force: the cleartext warning is about
			// the token crossing the network, and a refused one crosses
			// nothing. Warning anyway trains the operator to read this line
			// as routine rather than as the credential warning it is.
			warnInsecureAdd(f.adds)
		}
	}
	warnBearerFlag(explicit["bearer"], f.bearer)
	warnBlankBearer(len(f.adds), f.demo, inForce)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ch := make(chan core.Snapshot, 8)
	var prober func()
	feedErr := make(chan string, 1) // carries the ingest endpoint's death to the UI

	// The agent event endpoint runs in every mode so harnesses can always
	// feed the dashboard.
	var recorder core.AgentRecorder
	// Endpoints toktop is already measuring. An agent generating through one
	// of them has its tokens reported by the engine, which sees every client;
	// counting the agent as well would double the total.
	var engineAddrs agentwatch.Engines
	feedAddr := "" // advertised by the UI only while the endpoint is live
	var demoSrc *demo.Source

	switch {
	case f.demo:
		demoSrc = demo.NewSource(f.interval, f.seed)
		// Pinned before the first Now: the origin is the one input the seed
		// does not decide, and left on the wall clock two runs of one seed
		// differ in every stamp while agreeing on every value.
		if !origin.IsZero() {
			demoSrc.SetOrigin(origin)
		} else {
			// Pin the launch instant here, before Run starts in its
			// goroutine: the report reads the origin back through Origin,
			// which no longer pins one itself, so leaving the first read
			// to whichever goroutine stamps first would race the readback
			// against the first frame's instant.
			_ = demoSrc.Now()
		}
		// Audit lines ride the simulated clock too: a demo run whose frames
		// replay byte-for-byte but whose log stamps read whenever the
		// process ran cannot be diffed whole, and the log is the record a
		// failed replay is diagnosed from.
		logcfg.SetNow(demoSrc.Now)
		// The agentusage outage latches stamp their recovery lines from the
		// same timeline, or a demo replay whose frames and log lines replay
		// still carries wall-clock ages in its agentusage recovery lines.
		agentusage.SetNow(demoSrc.Now)
		// Armed before Run, which the cadence can no longer be added to
		// afterwards. A wall-clock ticker here instead would make how many
		// waves ran, and the instant each is stamped, a function of how long
		// the process happened to take, and the seed plus origin would stop
		// replaying the run.
		if f.probeSecs > 0 {
			demoSrc.ProbeEvery(time.Duration(f.probeSecs) * time.Second)
		}
		go func() {
			if err := demoSrc.Run(ctx, ch); err != nil {
				reportFailure(feedErr, slog.LevelError, "demo stopped", err)
			}
		}()
		prober = demoSrc.ProbeAll
		recorder = demoSrc

	default:
		providers, sysFn, err := attachEngines(ctx, f, targets)
		if err != nil {
			if resolvedFormat(format) == "json" {
				reportError(format, "failure", core.RedactHome(err.Error()), "")
			} else {
				fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SanitizeText(core.RedactHome(err.Error())))
			}
			return exitFailure
		}

		engineAddrs = func() []string {
			out := make([]string, 0, len(providers))
			for _, p := range providers {
				out = append(out, p.Addr)
			}
			return out
		}

		col := collector.New(providers, f.interval)
		if sysFn != nil {
			col.SetSysFn(sysFn)
		}
		go func() {
			// Run's only error is a second concurrent Run, and the collector
			// has no other supervisor to notice: dropped, the dashboard came
			// up collecting nothing and said nothing.
			if err := col.Run(ctx, ch); err != nil {
				reportFailure(feedErr, slog.LevelError, "collector stopped", err)
			}
		}()
		prober = col.ProbeAll
		recorder = col

		if f.probeSecs > 0 {
			// Fire one probe at startup rather than waiting out the first
			// interval: --probe should put a request on the wire when the
			// dashboard comes up. The ticker runs the cadenced wave, which
			// holds each backend to its own floor; 'p' keeps the uncapped one
			// so a press is answered when asked. Nothing joins the returned
			// channel, so the loop ends with ctx.
			col.ArmStartupProbe()
			core.Tick(ctx, time.Duration(f.probeSecs)*time.Second, col.ProbeCadenced, col.ProbeCadenced)
		}
	}

	// Agents running on this machine, read from the transcripts they already
	// write. This is the counterpart to the HTTP endpoint below: it needs no
	// cooperation from the agent, so a claude or codex started in a terminal
	// shows up without anyone wiring toktop into it.
	//
	// Opt-in, because it means scanning this machine's processes and reading
	// files the operator never pointed at toktop. Watching engines does not
	// imply consent to that.
	if f.agents && recorder != nil {
		// engineAddrs is nil in demo mode, where nothing real is measured.
		aw := agentwatch.New(recorder, engineAddrs)
		if demoSrc != nil {
			aw.SetNow(demoSrc.Now)
			// The passes are paced by the source's own pacer, as the stamps
			// come from its clock. Left on the wall clock, discovery and the
			// transcript reads would run on real time while every event they
			// produced is stamped on the simulated one, and the same --seed
			// would report a different number of agents, a different number
			// of reads, and a different split of the same spend on every
			// launch. Two runs of one seed could not be compared, which is
			// what the seed is for.
			aw.SetPacer(demoSrc.Pacer())
		}
		// Conditions Run cannot return go through the sink: an engine address
		// that will not parse is the one that matters, since left unreported
		// it silently double counts every agent's tokens against the engine it
		// is already generating through. The UI shows the condition; the audit
		// log keeps it, because the banner is gone with the run and a watch
		// that stopped following an agent looks the same as one that never saw
		// it. The one error Run does return is handled by its caller below.
		aw.SetOnError(func(err error) {
			reportFailure(feedErr, slog.LevelWarn, "agent watch failed", err)
		})
		go func() {
			// The error Run does return is a refusal to start a second live
			// loop, which this single call site cannot ask for. Reported
			// rather than discarded anyway: a watch that never started and a
			// watch following no agents look the same on screen, and the
			// collector's Run above is handled the same way.
			if err := aw.Run(ctx); err != nil {
				reportFailure(feedErr, slog.LevelError, "agent watch stopped", err)
			}
		}()
	}

	if !f.noIngest && recorder != nil {
		var srv *ingest.Server
		var abort bool
		srv, feedAddr, abort = startIngestMode(f, ingestSet, recorder, demoSrc, feedErr, format)
		if abort {
			return exitFailure
		}
		if srv != nil {
			defer func() {
				if cerr := srv.Close(); cerr != nil {
					// The stderr line alone reaches no record when the
					// deferred close runs under the alt screen or after
					// stdout was redirected to a report file, so the audit
					// log carries the failure at error level beside it.
					fmt.Fprintf(os.Stderr, "toktop: ingest close: %s\n", core.SanitizeText(cerr.Error()))
					logcfg.Logger().Error("toktop: ingest close failed",
						"error", logcfg.Field(logcfg.RedactAddrs(cerr.Error()), logcfg.FieldCap))
				}
			}()
		}
	}

	cfg := ui.Config{
		Version:    version,
		Demo:       f.demo,
		IngestAddr: feedAddr,
		PollEvery:  f.interval,
		Prober:     prober,
		FeedErr:    feedErr,
		Agents:     f.agents,
		// --plain without --once is the live text report: the same words in
		// the same order, redrawn in place every frame, so a screen-reader
		// user gets the running dashboard rather than one frozen snapshot.
		Plain: f.plain,
	}
	if demoSrc != nil {
		cfg.DemoSeed = demoSrc.Seed()
		cfg.DemoOrigin = origin
		if cfg.DemoOrigin.IsZero() {
			// No --origin pinned the timeline, so the report would omit it
			// and name a seed no replay can reproduce from: the seed alone
			// determines the values, never the stamps. Read the instant the
			// source started at back through its clock seam, so the report
			// carries both replay inputs. The pinned case above is already
			// exact and must not be re-read: the source's clock has moved
			// on past launch by the time the frame is rendered.
			cfg.DemoOrigin = demoSrc.Origin()
		}
		// The one-shot and plain renderers read Config alone, with no Model
		// to carry SetNow: without this seam their feed stamps localized to
		// the process zone, so a --once --demo capture replayed in another
		// zone diverged byte-for-byte from the run that produced it.
		cfg.Simulated = true
		cfg.Now = demoSrc.Now
	}

	if f.once {
		return runOnce(ctx, os.Stdout, cfg, ch, f.frames, f.plain, f.jsonOut)
	}

	// The dashboard's header clock rides the simulated timeline in a demo run,
	// like the agent watcher and the ingest server above. Left on wall time it
	// read a different year than every frame it drew a second after launch, and
	// two runs of one seed could not be compared.
	var uiNow func() time.Time
	if demoSrc != nil {
		uiNow = demoSrc.Now
	}

	return runTUI(ctx, cfg, ch, uiNow, !f.noReload && !f.demo, f.jsonOut)
}

// startIngest binds the agent event endpoint, records the address the UI
// advertises, and starts serving. It returns the live server, which the caller
// closes, and the bound address, which is empty when the endpoint is not up.
// abort is set only for an address the operator named explicitly: continuing
// then would run the dashboard without the event feed they asked for, with
// only a stderr line lost under the alt screen. A default-enabled endpoint
// that will not bind degrades instead, and says so on stderr and in the audit
// log because a run that silently ingests nothing looks exactly like a run
// whose agents post nothing.
func startIngestMode(f *cliFlags, ingestSet bool, recorder core.AgentRecorder, demoSrc *demo.Source, feedErr chan<- string, mode string) (srv *ingest.Server, addr string, abort bool) {
	srv, err := ingest.New(f.ingest, recorder)
	if err != nil {
		if ingestSet {
			msg := fmt.Sprintf("--ingest %s unusable: %s", operatorText(f.ingest), core.SanitizeText(err.Error()))
			if resolvedFormat(mode) == "json" {
				reportError(mode, "failure", msg, "")
			} else {
				fmt.Fprintf(os.Stderr, "toktop: %s\n", msg)
			}
			return nil, "", true
		}
		fmt.Fprintf(os.Stderr, "toktop: ingest disabled (%s)\n", core.SanitizeText(err.Error()))
		logcfg.Logger().Warn("toktop: ingest disabled",
			"addr", logcfg.Field(f.ingest, logcfg.FieldCap),
			"error", logcfg.Field(logcfg.RedactAddrs(err.Error()), logcfg.FieldCap))
		return nil, "", false
	}
	addr = srv.Addr()
	if demoSrc != nil {
		srv.SetNow(demoSrc.Now)
	}
	// The address the endpoint actually bound, not the one the config line
	// asked for: a --ingest on port 0 names an ephemeral port only this run
	// knows. Without it the audit log holds the request and no way to post to
	// what answered it.
	logcfg.Logger().Info("toktop: ingest listening", "addr", logcfg.Field(addr, logcfg.FieldCap))
	if routableBind(addr) {
		fmt.Fprintf(os.Stderr, "toktop: warning: ingest endpoint %s accepts unauthenticated events from any reachable peer\n", operatorText(addr))
		// The one state change in the run that widens who can write to this
		// machine's feed, and the only record of it was a stderr line the alt
		// screen hides for the life of the run.
		logcfg.Logger().Warn("toktop: ingest bound off loopback",
			"addr", logcfg.Field(addr, logcfg.FieldCap))
	}
	go func() {
		if err := srv.Serve(); err != nil {
			// Serve already audited the failure on the ingest logger, so stderr
			// gets one line from here at most and the UI needs its own: the alt
			// screen hides stderr, and the channel carries the agent watch's
			// failures too, so the message names the subsystem that stopped.
			feedFailure(feedErr, "ingest stopped", err)
		}
	}()
	return srv, addr, false
}

// feedFailure offers a subsystem's death to the UI feed, dropping it when
// nothing is drawing yet. The live dashboard paints with alt-screen sequences
// that hide stderr, so this is the only place a running dashboard says why a
// panel stopped moving. The channel carries every subsystem's failures, so the
// message names the one that stopped.
func feedFailure(feedErr chan<- string, msg string, cause error) {
	select {
	case feedErr <- msg + ": " + core.RedactHome(cause.Error()):
	default:
	}
}

// reportFailure is feedFailure plus the audit line, for a subsystem whose
// death nothing else records. The cause is home-redacted in both: the audit
// line is what an operator pastes into issues.
func reportFailure(feedErr chan<- string, level slog.Level, msg string, cause error) {
	logcfg.Logger().Log(context.Background(), level, "toktop: "+msg,
		"error", logcfg.Field(core.RedactHome(cause.Error()), logcfg.FieldCap))
	feedFailure(feedErr, msg, cause)
}

// reloadPoll is how often the hot-reload watcher stats the executable. A dev
// rebuild finishes well inside a second, and the check is one stat, so a short
// poll is what makes the new build land while the operator is still looking at
// the old one.
const reloadPoll = 400 * time.Millisecond

// runTUI runs the dashboard, restarting into a fresh binary whenever the
// executable on disk is rebuilt (dev hot-reload). now overrides the clock the
// header ticks on; nil leaves it on wall time. It returns the process exit
// code: 0 for the q and Ctrl+C quit, 130 for a signal that reached the run
// context, 1 for a dashboard that could not run.
func runTUI(ctx context.Context, cfg ui.Config, ch <-chan core.Snapshot, now func() time.Time, hotReload bool, jsonOut bool) int {
	self, selfErr := os.Executable()
	var (
		mu       sync.Mutex
		current  *tea.Program
		reloaded atomic.Bool
		ready    chan struct{}
	)
	if hotReload {
		if selfErr != nil {
			fmt.Fprintf(os.Stderr, "toktop: hot reload disabled (%s)\n", core.SanitizeText(core.RedactHome(selfErr.Error())))
			// The alt screen hides that stderr line for the life of the
			// run, and this is the one reload state with no audit record:
			// the watcher lines in selfreload cover a binary that stops
			// answering, not one that was never watched. Without it a
			// rebuild that never lands reads as a dashboard that simply
			// stopped refreshing.
			logcfg.Logger().Warn("toktop: hot reload disabled",
				"error", logcfg.RedactedField(selfErr.Error(), logcfg.FieldCap))
		} else {
			wctx, cancel := context.WithCancel(ctx)
			defer cancel()
			// Closed once the program exists so a rebuild during NewProgram
			// still Quits instead of seeing current == nil and giving up.
			ready = make(chan struct{})
			go selfreload.Watch(wctx, self, reloadPoll, func() {
				reloaded.Store(true)
				select {
				case <-ready:
				case <-wctx.Done():
					return
				}
				mu.Lock()
				p := current
				mu.Unlock()
				if p != nil {
					p.Quit()
				}
			})
		}
	}

	// WithContext is what makes a signal from outside the process stop the
	// dashboard. main registers SIGINT and SIGTERM on ctx, which replaces
	// their default dispositions, so without it a `kill` left the program on
	// screen with every backend already canceled behind it: no input could
	// reach it on a terminal that had scrolled away, and it never exited.
	opts := []tea.ProgramOption{tea.WithContext(ctx), tea.WithMouseCellMotion()}
	if !cfg.Plain {
		// The alt screen is what a screen reader cannot follow: every frame
		// repaints the same rows in place, so the linear report would be
		// announced as a wall of changed text on every poll. The plain view
		// scrolls normally instead, which is how a terminal is read.
		opts = append(opts, tea.WithAltScreen())
	}
	m := ui.New(cfg, ch)
	m.SetNow(now)
	prog := tea.NewProgram(m, opts...)
	mu.Lock()
	current = prog
	mu.Unlock()
	if ready != nil {
		close(ready)
	}

	if _, err := prog.Run(); err != nil {
		if code, settled := tuiExit(ctx); settled {
			return code
		}
		// An explicit --output json run keeps the structured stderr
		// contract even here: the failure line is the envelope, last on
		// stderr, so a consumer parsing stderr sees the same failures in
		// the same shape as the attach and snapshot paths. The redaction
		// matches theirs too; the line previously printed the raw error.
		if jsonOut {
			reportError("json", "failure", "toktop: dashboard failed to run: "+core.RedactHome(err.Error()), "")
		} else {
			fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SanitizeText(core.RedactHome(err.Error())))
		}
		// The dashboard that could not run leaves no audit record of why:
		// every subsystem's failure before it reached the log, and this
		// one reached only the terminal it failed on. A report pasted
		// from a capture that lost stderr then shows a run that ended
		// with nothing between its config line and its exit.
		logcfg.Logger().Error("toktop: dashboard stopped",
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
		return 1
	}
	if reloaded.Load() {
		// No stderr line here: the audit line below replaces this process
		// image and is the record that survives it, and a stderr copy
		// would be the one line in the pair no log reader ever sees.
		// The exec below replaces this process, so the audit log holds the two
		// startup lines of the run it ends and the two of the run that follows
		// with nothing between them. The line names the gap: a log read across
		// a hot reload would otherwise show one dashboard that stopped and
		// another that began, with nothing connecting the two.
		logcfg.Logger().Info("toktop: binary changed, restarting",
			"path", logcfg.Field(self, 1024))
		selfreload.Restart(self, os.Args, os.Environ())
	}
	return 0
}

// tuiExit maps a canceled run context onto toktop's exit code, and reports
// whether it settles the run at all. A canceled ctx is the one main's signal
// handler writes to: the dashboard was stopped from outside, and that is the
// 130 the --once and update paths already use for the same signal rather than
// the 1 a failure gets. A hot-reload Quit is not a cancellation (the ctx is
// untouched there, and the reload is what follows), and a dashboard that quit
// on q or Ctrl+C leaves the ctx live, so both fall through to the 0.
func tuiExit(ctx context.Context) (code int, settled bool) {
	if ctx.Err() == nil {
		return 0, false
	}
	return 130, true
}

// errInterrupted reports ctx cancellation while waiting for frames, so the
// caller can exit with the shell's SIGINT convention instead of the timeout
// message.
var errInterrupted = errors.New("interrupted")

// waitForFrames collects n snapshots, each allowed `wait` to arrive. It
// returns early on interrupt: a Ctrl+C during --once must kill the run at
// once, not leave it hanging until the timeout fires.
func waitForFrames(ctx context.Context, ch <-chan core.Snapshot, n int, wait time.Duration) (core.Snapshot, error) {
	var snap core.Snapshot
	for range n { // several ticks so charts carry some history
		t := time.NewTimer(wait)
		select {
		case s, ok := <-ch:
			t.Stop()
			if !ok {
				return snap, errors.New("snapshot channel closed waiting for telemetry")
			}
			snap = s
		case <-ctx.Done():
			t.Stop()
			return snap, errInterrupted
		case <-t.C:
			return snap, errors.New("timed out waiting for telemetry")
		}
	}
	return snap, nil
}

// frameColumnsDefault and frameLinesDefault are the --once frame size used
// when stdout is not a terminal. The help screen prints the same two numbers
// as the fallback it promises, so they are named here rather than spelled in
// both places.
const (
	frameColumnsDefault = 120
	frameLinesDefault   = 38
)

// onceWaitFloor and onceWaitPolls bound how long --once waits for each
// snapshot. Snapshots land one poll interval apart, so a slow-polling host
// needs a proportionally patient wait: a fixed cap would abort a healthy
// --interval 10s run before its second frame ever arrives.
const (
	onceWaitFloor = 5 * time.Second
	onceWaitPolls = 3
)

// runOnce prints a single rendered frame sized to the terminal (or 120x38).
// TOKTOP_COLUMNS / TOKTOP_LINES override detection (useful for capture);
// validateOnceEnv rejected unusable values before this runs. With plain, the
// frame is a linear text report instead of the dashboard layout: the braille
// chart rows and box-drawing borders of the visual frame read as noise (or
// silence) through a screen reader. With jsonOut, the snapshot itself is
// printed instead of either report, for a script reading the numbers.
func runOnce(ctx context.Context, out io.Writer, cfg ui.Config, ch <-chan core.Snapshot, n int, plain, jsonOut bool) int {
	// Only the visual frame is sized. The JSON report is one object and the
	// plain report a linear list, so neither composes a frame: the terminal
	// size and TOKTOP_COLUMNS / TOKTOP_LINES have nothing to fill, which is
	// why validateOnceEnv and warnIgnoredFrameEnv both leave them alone in
	// those two modes. Reading them here anyway would size a value nothing
	// consumes.
	w, h := frameColumnsDefault, frameLinesDefault
	if !plain && !jsonOut {
		if tw, th, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
			// Per dimension, against its own floor: the help promises the
			// terminal as the default for each of the two, and a window too
			// short to lay out is no reason to stop reading its width and
			// render 120 cells into a narrower terminal, where every row
			// wraps.
			if tw >= frameColumnsMin {
				w = min(tw, frameColumnsMax)
			}
			if th >= frameLinesMin {
				h = min(th, frameLinesMax)
			}
		}
		// Over frameEnvVars, not as two named reads: the names and the bounds
		// live in that table, and spelling either here would let the size a
		// --once frame is rendered with and the one the startup line reports
		// come from different variables. A read that fails is skipped rather
		// than sized wrong: validateOnceEnv already rejected one before this
		// ran, so the value cannot be set and unreadable at the same time.
		for _, e := range frameEnvVars {
			v, set, err := frameEnv(e.name, e.least, e.most)
			if err != nil || !set {
				continue
			}
			if e.width {
				w = v
			} else {
				h = v
			}
		}
	}
	wait := max(onceWaitFloor, onceWaitPolls*cfg.PollEvery)
	snap, err := waitForFrames(ctx, ch, n, wait)
	if err != nil {
		if jsonOut {
			kind, code := "failure", exitFailure
			if errors.Is(err, errInterrupted) {
				kind, code = "interrupted", 130
			}
			reportError("json", kind, err.Error(), "")
			return code
		}
		fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SanitizeText(err.Error()))
		if errors.Is(err, errInterrupted) {
			return 130
		}
		return 1
	}
	if jsonOut {
		report, err := ui.JSONFrame(cfg, snap)
		if err != nil {
			// A marshal failure is toktop's own, not the operator's, so it
			// is a runtime failure (1) rather than a usage error.
			reportError("json", "failure", "render JSON: "+err.Error(), "")
			return exitFailure
		}
		// Indented on a terminal, one line when piped. JSONFrame itself stays
		// indented for in-process callers.
		_, err = fmt.Fprintln(out, compactJSONIfPiped(report))
		return outputStatusMode(err, "json")
	}
	var frame string
	if plain {
		frame = ui.PlainTextFrame(cfg, snap)
	} else {
		frame = ui.StaticFrame(cfg, snap, w, h)
	}
	_, err = fmt.Fprintln(out, frame)
	return outputStatus(err)
}

// settleStoreOnVersion runs the host-key store's integrity pass on a run that
// answers only its version, so the restore the runbook ends with
// (`toktop --version    # any run reaches the store's startup pass`) actually
// settles: a store an interrupted write left missing is put back from its
// copy, and an operator's own cp is finished (marks spent, copy brought
// current). The dashboard path already calls [remote.CheckStore] once; the
// version exits never reached it, so the documented one-command recovery
// silently did nothing and left the marks in place for the next deletion to
// resurrect a rejected key. Help, completion and schema stay store-free:
// they promise no config is read, and no runbook step ends with them. A
// healthy store pays one stat per file and writes nothing, so a version
// answer stays quiet on stderr.
func settleStoreOnVersion() {
	remote.CheckStore()
}

// versionStatusMode prints the version line after settling the store,
// keeping the settle on every spelling of a version answer (top-level,
// subcommand, and update's) rather than only the spelling a reader happens
// to type.
func versionStatusMode(out io.Writer, mode string) int {
	settleStoreOnVersion()
	_, err := fmt.Fprintln(out, "toktop", version)
	return outputStatusMode(err, mode)
}

func outputStatus(err error) int { return outputStatusMode(err, "text") }

// outputStatusMode is outputStatus in the caller's format: a failed write
// is an error like any other, so in JSON mode it appends the error
// envelope as the last line of stderr instead of bare prose a JSON
// consumer reading stderr would have to guess at. Kind "failure" matches
// the marshal-failure envelope in writeJSONDoc and runOnce.
func outputStatusMode(err error, mode string) int {
	if err == nil || isBrokenPipe(err) {
		return 0
	}
	if isJSONFormat(mode) {
		reportError("json", "failure", "write stdout: "+err.Error(), "")
		return exitFailure
	}
	fmt.Fprintf(os.Stderr, "toktop: write stdout: %s\n", core.SanitizeText(err.Error()))
	return 1
}
