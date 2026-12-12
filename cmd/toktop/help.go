package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/maci0/toktop/internal/core"
)

// The help screen and the help/version/update subcommands.

// flagAliases are the one-letter spellings listed beside a long flag. The flag
// package records no alias relationship and flagDocs visits every defined
// flag, so without this pairing -h and --help would print as two unrelated
// entries, one per line.
var flagAliases = map[string]string{
	"help":    "h",
	"version": "v",
	"output":  "o",
}

// flagPlaceholders overrides the argument word the flag package would print.
// What the type can give is accurate but generic ("--seed int64", "--frames
// int"), which reads as a different CLI from the words the README's flag table
// already commits to ("--seed N", "--frames N"), and a flag registered as a
// func (--add) has no type word at all.
var flagPlaceholders = map[string]string{
	"add":      "URL",
	"bearer":   "TOKEN",
	"frames":   "N",
	"ingest":   "ADDR",
	"interval": "D",
	"origin":   "TIME",
	"output":   "FORMAT",
	"probe":    "N",
	"repo":     "owner/name",
	"seed":     "N",
	"ssh-key":  "PATH",
}

// flagDocs renders one entry per flag, in long form. flag.PrintDefaults
// prints Go's own spelling ("-add value", "-frames int", "(default true)"),
// which contradicts the --long-form used by the examples, the prose below the
// flag list, the README, and every error message naming a flag.
func flagDocs(fs *flag.FlagSet) string {
	// NFlag counts the flags that were set, not the ones defined, so it sizes
	// this at zero on the help path. VisitAll decides the length instead.
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	slices.Sort(names)

	var b strings.Builder
	for _, name := range names {
		if isFlagAlias(name) {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		b.WriteString("  --" + name)
		if short, ok := flagAliases[name]; ok {
			b.WriteString(", -" + short)
		}
		if ph := flagPlaceholder(name, f); ph != "" {
			b.WriteString(" " + ph)
		}
		// Six spaces, not the four-then-tab the flag package's PrintDefaults
		// uses: a tab stop lands the description at column 8, which reads
		// as a stray indent rather than a hanging one under a flag name
		// starting at column 3.
		b.WriteString("\n      " + f.Usage)
		if def := defaultDoc(f.DefValue); def != "" {
			b.WriteString(" (" + def + ")")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// isFlagAlias reports whether name is the short spelling of a long flag, in
// which case it is printed beside that flag rather than as an entry of its
// own: a separate "-h" line made it read as a second help flag.
func isFlagAlias(name string) bool {
	for _, short := range flagAliases {
		if short == name {
			return true
		}
	}
	return false
}

// flagPlaceholder is the argument word for a flag, empty for the booleans
// that take none. The flag package's value types are unexported, so the word
// comes from the type name it reports ("*flag.durationValue" -> "duration"),
// which is the same word PrintDefaults would have used.
func flagPlaceholder(name string, f *flag.Flag) string {
	if ph, ok := flagPlaceholders[name]; ok {
		return ph
	}
	word := strings.TrimSuffix(strings.TrimPrefix(fmt.Sprintf("%T", f.Value), "*flag."), "Value")
	if word == "bool" || word == "func" {
		return ""
	}
	return word
}

// defaultDoc renders a flag's default, or nothing when it is the zero value
// (a bare "false", "0" or empty string says nothing a reader did not already
// assume).
func defaultDoc(def string) string {
	if def == "" || def == "false" || def == "0" {
		return ""
	}
	return "default " + def
}

// -h/--help sends it to stdout so piping works (`toktop --help | grep
// probe`); flag-package error paths call it with stderr.
func usage(w io.Writer) error {
	registerFlags()
	var buf strings.Builder
	fmt.Fprint(&buf, `toktop - btop-style dashboard for LLM inference engines and the agents hammering them

Usage:
  toktop [flags] [ssh://user@host ...]
  toktop update [--check] [--repo owner/name]   install the latest release
  toktop completion <bash|zsh|fish>              print a shell completion script
  toktop help [update|version|completion|schema|snapshot|dashboard|help]
                                                 this screen; update and
                                                 completion have their own
  toktop version                                print version and exit
  toktop schema [command]                       CLI Spec description, as JSON
  toktop snapshot                               one snapshot and exit (same as --once)
  toktop dashboard                              full-screen UI (the default with no subcommand)

Examples:
  toktop --demo                simulated fleet, zero setup
  toktop                       auto-discover engines on this machine
  toktop ssh://user@box        watch another host's engines over ssh
  toktop --add http://10.0.0.5:8000   attach an endpoint (repeatable)
  toktop --agents              also watch coding agents on this machine
                               (opencode's session database included)
  toktop --agents --opencode-db=false   ...without opencode's session database
  toktop -o text --once >frame.txt
                               one static frame, including when redirected
  toktop --once --plain        one frame as a linear text report (screen readers)
  toktop --plain               the same live text report, still updating
  toktop --once --json         one snapshot as JSON, for scripts
  toktop schema                machine-readable command list, no config needed
  toktop --demo --seed 7 --origin 2026-01-01T00:00:00Z
                               demo run a seed reproduces byte for byte

Flags:
`)
	buf.WriteString(flagDocs(topFS))
	fmt.Fprint(&buf, `
Positional arguments are ssh:// targets and may repeat; help, version,
completion, schema, snapshot and dashboard are also accepted as commands.
'toktop help update', 'toktop --help update' and 'toktop update --help' print
the update screen; the same three spellings print the completion screen for
'toktop help completion'. 'toktop help version' and 'toktop version --help'
both print this one, since version takes no flags of its own. http(s) URLs
are rejected with an --add hint; anything else points at --help. --add URLs
must be http(s) with a host and must not embed userinfo. ssh:// targets must
be ssh://[user@]host[:port] and must not embed a password (use
$TOKTOP_SSH_PASSWORD or --ssh-key); a host or user carrying a bidi control,
zero-width or other invisible character is refused, since the name shown is
not the one ssh dials.
The live dashboard needs a terminal; use --once or snapshot when piping or
redirecting. A snapshot is JSON when stdout is not a terminal. -o text keeps
the frame. toktop schema prints the CLI Spec document and does not need a
config file.

Environment (a flag always wins over the variable it mirrors):
  TOKTOP_BEARER           bearer token for --add endpoints; OMNIROUTE_API_KEY
                          is consulted first, and an explicit --bearer (even
                          empty) suppresses both. Surrounding whitespace is
                          trimmed; a blank value carries no token and is
                          skipped in favor of the next source
  TOKTOP_SSH_PASSWORD     ssh password for ssh:// targets, for headless runs
`+frameEnvHelp()+`
  TOKTOP_LOG_LEVEL        audit log floor for every subsystem that writes one
                          (ingest, engine collector, host vitals, ssh,
                          --add attach, agent watch): debug, info, warn (or
                          warning), error; the name is case-insensitive, and
                          warn and error records always pass the floor
  GAUNTLET_HOME           directory holding agents.json (--agents), default
                          ~/.gauntlet; a relative value is ignored
  XDG_DATA_HOME           where opencode's session database is read
                          (--opencode-db), default ~/.local/share; a relative
                          value is relative to each agent's working directory
  OPENCODE_DB             opencode database path (--opencode-db); relative
                          paths are under its data directory
  XDG_CONFIG_HOME         where the ssh host-key store lives, default
                          ~/.config; a relative value is ignored, and on
                          Linux it names no store at all, so every ssh://
                          target then fails to connect
  KIMI_CODE_HOME          where kimi's session logs are read (--agents),
                          default ~/.kimi-code; a relative value is ignored,
                          and so is one with no sessions directory in it
  GITHUB_TOKEN            optional, authenticates toktop update's GitHub calls;
                          GH_TOKEN is the fallback; set but blank is named,
                          and carries no token
  SSH_AUTH_SOCK           ssh-agent socket for ssh:// targets
  USER / USERNAME         login name for an ssh:// target with no user;
                          an unusable value is ignored and named, and the
                          account database is the fallback
  LOCALAPPDATA / APPDATA  on Windows, where opencode's database is read
                          when XDG_DATA_HOME is unset; a relative value
                          is ignored and named
  NO_COLOR                recognized by the terminal renderer, as usual;
                          --no-color is its flag form for one run
  HTTP_PROXY / HTTPS_PROXY only toktop update's GitHub fetches (https to
                          github.com, api.github.com,
                          *.githubusercontent.com) are routed through the
                          environment proxy, as usual; engine polls go
                          direct, so a LAN or cleartext --add endpoint is
                          never handed to a proxy the environment names
  TERM                    dumb selects the linear --plain text report for a
                          text run; --plain=false opts out
  LC_ALL / LANG /         display locale for number formatting, agent-name
  LC_NUMERIC / LC_COLLATE ordering and clock stamps; LC_NUMERIC wins for
  / LC_TIME               numbers, LC_COLLATE for ordering and LC_TIME for
                          clock digits, then LC_ALL, then LANG; an
                          unparsable value falls back to the root locale
  TOKTOP_SCREENSHOT_FONT  read by scripts/screenshot.py, not by this binary;
                          recognized here so an export of it is not reported
                          as a typo
An unrecognized TOKTOP_* name is reported as a typo at startup, and one that
cannot take effect in the chosen mode is named rather than silently ignored. A
name outside that prefix that is within two edits of one this build reads
(GAUNTLET_HOME, KIMI_CODE_HOME, XDG_DATA_HOME, OPENCODE_DB, XDG_CONFIG_HOME, GITHUB_TOKEN,
GH_TOKEN, SSH_AUTH_SOCK, OMNIROUTE_API_KEY, LOCALAPPDATA) is named with the variable it was meant to
be, since nothing claims the prefix of those and a typo in one falls back to
a default with nothing saying so.
See README.md for the full environment reference.

Exit codes:
  0    success, including a reader such as head closing stdout early
  1    runtime failure (no telemetry arrived, a write or the update failed)
  2    usage error (unknown flag, command or ssh:// target, bad value)
  4    the full-screen UI was started without a terminal (tty_required)
  130  interrupted (--once, toktop update, and the live dashboard when
       SIGINT or SIGTERM stops it; the dashboard's own q and Ctrl+C are a
       clean 0)

Results go to stdout (the rendered frame, the JSON report, the version, the
release URL); progress, warnings and errors go to stderr, so a script can
read stdout without filtering status lines out of it.
`)
	_, err := io.WriteString(w, buf.String())
	return err
}

// frameEnvHelp renders the TOKTOP_COLUMNS / TOKTOP_LINES rows of the
// Environment block from frameEnvVars, so a bound the run enforces and a
// bound the screen prints cannot differ. The default each row names is the
// fallback --once renders at when stdout is not a terminal, taken from the
// same constants runOnce starts those two values at.
func frameEnvHelp() string {
	var b strings.Builder
	for i, e := range frameEnvVars {
		what, def := "height", frameLinesDefault
		if e.width {
			what, def = "width", frameColumnsDefault
		}
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "  %-24s --once frame %s, %s-%s (default: the terminal,\n", e.name, what, core.FormatInt(int64(e.least)), core.FormatInt(int64(e.most)))
		// 26, the column every other continuation line in the Environment
		// block starts at: "  " + the 24-wide name field. These two rows
		// hung two columns further right, which read as a nested clause under
		// the line above rather than as the rest of the same sentence.
		fmt.Fprintf(&b, "%26selse %s when stdout is not one)", "", core.FormatInt(int64(def)))
	}
	return b.String()
}

// flagParseError renders a parse failure in the long flag spelling. The flag
// package reports "-interval" for a flag the help screen, the README and every
// example in both document as "--interval", so its message named a spelling
// the reader was never shown and that is not the one accepted elsewhere.
func flagParseError(err error) string {
	msg := err.Error()
	if name, rest, ok := strings.Cut(msg, unknownFlagPrefix); ok && name == "" {
		return unknownFlagPrefix + longFlag(rest)
	}
	// The package names the flag two ways: "for flag -x" for a value that
	// failed to parse, and a bare "for -x" for a boolean given a non-boolean.
	// Both are rebuilt as "for flag --x", so the two read the same and the
	// boolean case gains the noun the other already had.
	for _, sep := range [...]string{" for flag -", " for -"} {
		if before, after, ok := strings.Cut(msg, sep); ok {
			name, tail, _ := strings.Cut(after, ":")
			return before + " for flag " + longFlag(name) + ":" + tail
		}
	}
	const needsArg = "flag needs an argument: "
	if name, ok := strings.CutPrefix(msg, needsArg); ok {
		return needsArg + longFlag(name)
	}
	return msg
}

// subcommandFlags are the flags that live on a subcommand rather than on the
// top-level command. Written at the top level they are a placement mistake,
// and the flag package's "flag provided but not defined" names neither the
// subcommand they belong to nor the command line that would work. This is the
// same treatment unexpectedArg gives a subcommand word that did not come
// first.
var subcommandFlags = map[string]string{
	"check": "toktop update --check",
	"repo":  "toktop update --repo owner/name",
}

// subcommandFlagHint names the subcommand a misplaced flag belongs to. Only a
// flag that is genuinely undefined is answered, and only with a command line
// that would work; a name no subcommand declares gets nothing, as a misplaced
// word that names no command does.
//
// The name comes from the call site, not off a parse error, so the flag
// package's single-dash spelling is normalized here once: main has a parse
// failure to hand, `toktop help --check` has only the word the reader wrote.
// A flag that belongs to a subcommand is the same placement mistake written on
// either side of the word, and it has to be answered the same way on both.
func subcommandFlagHint(flagName string) string {
	line, ok := subcommandFlags[strings.TrimLeft(flagName, "-")]
	if !ok {
		return ""
	}
	return " (" + line + ")"
}

// valueForms names what each value flag's value has to look like. The flag
// package reports every one of them the same way ("parse error"), which names
// neither the expectation nor a value that would work, so `--frames abc` and
// `--seed 1.5` read the same as a malformed duration.
// The two bounds are the constants the run is gated on, not numbers typed
// beside them: flags.go already builds the --probe bound the same way.
var valueForms = map[string]string{
	"frames":   "a whole number of snapshots, 1-" + core.FormatInt(core.HistoryLen),
	"interval": "a Go duration such as 1s or 500ms",
	"probe":    "a whole number of seconds, 0-" + core.FormatInt(probeSecsMax),
	"seed":     "a whole number",
}

// valueHint appends to a parse failure what the value was supposed to be. It
// reads the flag name in the single-dash spelling the flag package emits, the
// same spelling flagParseError rewrites, so both run over the same message.
//
// --interval has a second spelling worth naming: a bare number there is read as
// nanoseconds and the package says nothing about it, so `--interval 1` named
// neither the unit nor a value that would work. The unit hint is given only for
// a value that really is a bare number; one carrying a unit and still failing
// was misspelled, and the unit is not the answer.
func valueHint(err error) string {
	const prefix = "invalid value \""
	raw, rest, ok := strings.Cut(strings.TrimPrefix(err.Error(), prefix), "\"")
	if !ok {
		return ""
	}
	const forFlag = " for flag -"
	after, ok := strings.CutPrefix(rest, forFlag)
	if !ok {
		return ""
	}
	name, tail, _ := strings.Cut(after, ": ")
	if tail != "parse error" {
		return ""
	}
	if name == "interval" {
		if _, convErr := strconv.ParseInt(raw, 10, 64); convErr == nil {
			return " (a bare number is nanoseconds; use 1s or 500ms)"
		}
	}
	form, ok := valueForms[name]
	if !ok {
		return ""
	}
	return " (expected " + form + ")"
}

// longFlag renders a flag name the help screen and the README use. The flag
// package's messages already carry the single dash it prints, so the leading
// one is dropped before the long form is put back.
func longFlag(name string) string { return "--" + strings.TrimPrefix(name, "-") }

// helpFlags are the spellings of --help isHelpArg accepts.
var helpFlags = []string{"-h", "--h", "-help", "--help"}

// boolFlagForm reports whether arg is a <name>=<value> spelling of one of
// names, and the value's truth. valid is false when the value does not
// parse as a boolean, the way the flag package reports it.
func boolFlagForm(arg string, names []string) (value, isForm, valid bool) {
	for _, name := range names {
		if v, ok := strings.CutPrefix(arg, name+"="); ok {
			b, err := strconv.ParseBool(v)
			return b, true, err == nil
		}
	}
	return false, false, false
}

// dropTerminator removes the first "--" terminator, if any, so the
// hand-rolled subcommands (help, version, completion, schema) treat what
// follows it as positionals the way the flag-package commands (update,
// snapshot, dashboard) already do: `completion -- bash` prints the bash
// script instead of calling "--" an unknown shell, and `version --` prints
// the version instead of rejecting it as an unexpected argument. Only the
// first terminator goes; a second one is a positional like any other, and
// words after it are never read as flags: the returned index is the first
// post-terminator word, and callers skip their flag checks for it.
func dropTerminator(args []string) ([]string, int) {
	for i, a := range args {
		if a == "--" {
			out := make([]string, 0, len(args)-1)
			out = append(out, args[:i]...)
			out = append(out, args[i+1:]...)
			return out, i
		}
	}
	return args, -1
}

// dropFalseBoolFlags takes '<name>=false' spellings of the help and version
// flags out of a plain subcommand's args. The flag-package commands parse
// '--help=false' as the flag not asked for; the hand-rolled ones read every
// token, so without this the spelling was an unknown shell, topic, or
// command. A true spelling stays and isHelpArg/isVersionArg answer it; an
// unparseable value is the flag package's invalid-boolean error.
func dropFalseBoolFlags(args []string) ([]string, error) {
	rest := make([]string, 0, len(args))
	for _, a := range args {
		drop := false
		for _, names := range [][]string{helpFlags, versionFlags} {
			v, isForm, valid := boolFlagForm(a, names)
			if !isForm {
				continue
			}
			if !valid {
				raw := a[strings.Index(a, "=")+1:]
				return nil, fmt.Errorf("invalid boolean value %q for flag %s: parse error", raw, flagToken(a))
			}
			drop = !v
		}
		if !drop {
			rest = append(rest, a)
		}
	}
	return rest, nil
}

// isHelpArg reports whether arg asks for help: one of Go's supported help
// flag spellings, bare or with a true '=value' the flag package parses.
func isHelpArg(arg string) bool {
	if slices.Contains(helpFlags, arg) {
		return true
	}
	v, isForm, valid := boolFlagForm(arg, helpFlags)
	return isForm && valid && v
}

// versionFlags are the spellings of --version that every command carrying it
// accepts: the long form, the single-dash spelling the flag package also
// parses, and the -v short form declared in flagAliases.
var versionFlags = []string{"--version", "-version", "-v"}

// isVersionArg reports whether arg is one of the spellings of --version,
// bare or with a true '=value'.
func isVersionArg(arg string) bool {
	if slices.Contains(versionFlags, arg) {
		return true
	}
	v, isForm, valid := boolFlagForm(arg, versionFlags)
	return isForm && valid && v
}

// flagToken renders a flag-like argument the way an undefined-flag error
// names it: the long spelling, without any '=value'. (longFlag drops one
// dash, as the flag package prints one; an argument may carry two.)
func flagToken(arg string) string {
	name, _, _ := strings.Cut(arg, "=")
	return "--" + strings.TrimLeft(name, "-")
}

// unknownFlagName is the flag name out of the flag package's unknown-flag
// message, and empty for every other parse failure, so subcommandFlagHint is
// only ever asked about a flag the package actually reported as undefined.
func unknownFlagName(err error) string {
	name, _ := strings.CutPrefix(err.Error(), unknownFlagPrefix)
	return name
}

// explicitHelpArg reports the help or version flag named in args, and why a
// line carrying one should not have failed to parse.
//
// The flag package stops at the first word it cannot parse, so a `--help`
// written beside an unknown flag was never reached: `toktop --help --bogus`
// answered "flag provided but not defined: --bogus" and exited 2, and so did
// `toktop --bogus --help`. A reader who asked for help and got the complaint
// instead has to work out which word they mistyped before they learn they had
// asked the right thing, and the screen they asked for is what names every flag
// the command takes. So an unknown flag is answered with the screen.
//
// A leftover that is not a flag is left alone: `toktop update --help extra`
// is a usage error about a word that should not be there, and the help flag
// beside it does not make the word right. Only the parse failure the package
// raised is answered, so every other check -- a bad value, a missing argument,
// an unusable address -- still reports itself.
//
// The first such flag wins, so `--bogus --help --version` is a help request:
// the flags were written left to right and the first of the two is the one the
// reader reached for. A word that merely looks like one is not a match:
// "--helpful", "--version=2" and "-hv" are unknown flags in their own right
// and are named back at the reader.
func explicitHelpArg(args []string, parseErr error) string {
	if parseErr == nil || !strings.Contains(parseErr.Error(), unknownFlagPrefix) {
		return ""
	}
	for _, a := range args {
		if isHelpArg(a) {
			return "help"
		}
		if isVersionArg(a) {
			return "version"
		}
	}
	return ""
}

// unknownFlagPrefix is the flag package's message for a flag it does not
// define. It is spelled once because three places compare against it:
// flagParseError rewrites it into the long spelling, subcommandFlagHint points
// the flag at the subcommand that owns it, and explicitHelpArg lets a --help
// beside one of these failures answer with the screen instead of the complaint.
const unknownFlagPrefix = "flag provided but not defined: "

// runHelp implements `toktop help [topic]`. Unknown topics are a usage error
// so a typo does not dump the top-level screen and look like success. A topic
// names the command whose help applies, so the extra-argument message points
// at the screen that would have answered it.
func runHelp(out io.Writer, args []string) int { return runHelpMode(out, args, "text") }

func runHelpMode(out io.Writer, args []string, callerMode string) int {
	return runHelpOrigin(out, args, callerMode, "")
}

// runHelpOrigin is runHelpMode with the subcommand that dispatched here
// named. snapshot and dashboard strip their word before flag parsing, so
// `toktop snapshot --help extra` reaches this as bare --help with a stray
// topic: the hint must still name `toktop snapshot --help`, the screen that
// answers that spelling, as `--help snapshot extra` already does.
func runHelpOrigin(out io.Writer, args []string, callerMode, origin string) int {
	rest, mode, dropErr := dropOutputFlagsMode(args)
	mode = mergeCallerMode(callerMode, mode)
	if dropErr != nil {
		return usageError(mode, "toktop: "+dropErr.Error(), "see 'toktop --help'")
	}
	args, dropErr = dropFalseBoolFlags(rest)
	if dropErr != nil {
		return usageError(mode, "toktop: "+dropErr.Error(), "see 'toktop --help'")
	}
	var termAt int
	args, termAt = dropTerminator(args)
	if len(args) == 0 || (termAt != 0 && (isHelpArg(args[0]) || args[0] == "help")) {
		if len(args) > 1 {
			return rejectExtraMode(mode, "toktop help", args[1])
		}
		return outputStatusMode(usage(out), mode)
	}
	if termAt != 0 && isVersionArg(args[0]) {
		if len(args) > 1 {
			return rejectExtraMode(mode, "toktop help", args[1])
		}
		return runVersionMode(out, nil, mode)
	}
	switch args[0] {
	case "update":
		if len(args) > 1 {
			return rejectExtraMode(mode, "toktop update", args[1])
		}
		return runUpdateMode(context.Background(), out, []string{"--help"}, mode)
	case "completion":
		if len(args) > 1 {
			return rejectExtraMode(mode, "toktop completion", args[1])
		}
		return outputStatusMode(completionUsage(out), mode)
	case "version":
		if len(args) > 1 {
			return rejectExtraMode(mode, "toktop version", args[1])
		}
		return outputStatusMode(usage(out), mode)
	case "schema", "snapshot", "dashboard":
		if len(args) > 1 {
			return rejectExtraMode(mode, "toktop "+args[0], args[1])
		}
		return outputStatusMode(usage(out), mode)
	}
	if termAt != 0 && strings.HasPrefix(args[0], "-") {
		hint := subcommandFlagHint(args[0])
		if hint == "" {
			// A mistyped flag beside `help` is answered like one at the top
			// level: the name stripped of its dashes, measured against the
			// flags the top-level parse accepts.
			bare, _, _ := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
			registerFlags()
			hint = flagSuggestion(bare, topFS)
		}
		msg := fmt.Sprintf("unknown option %q%s (see 'toktop --help')", args[0], hint)
		if isJSONFormat(mode) {
			return usageError(mode, msg, "see 'toktop --help'")
		}
		fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SanitizeText(msg))
		return exitUsage
	}
	// A topic this screen does not serve is answered with the help
	// command that was actually typed. Bare --help names the top level;
	// snapshot/dashboard spellings name their own screens, so the stray
	// argument is answered where the operator asked it.
	seeHelp := "see 'toktop --help'"
	if origin != "" {
		seeHelp = fmt.Sprintf("see 'toktop %s --help'", origin)
	}
	topicHint := ""
	if want, ok := wordSuggestion(args[0], []string{"update", "version", "completion", "schema", "snapshot", "dashboard", "help"}); ok {
		topicHint = fmt.Sprintf(" (did you mean %q?)", want)
	}
	msg := fmt.Sprintf("no help topic for %q%s (%s)", args[0], topicHint, seeHelp)
	if isJSONFormat(mode) {
		return usageError(mode, msg, seeHelp)
	}
	fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SanitizeText(msg))
	return exitUsage
}

// mergeCallerMode folds a leading global format into a subcommand's own
// -o handling. An explicit subcommand format wins when it is not auto;
// a caller json/auto still applies when the subcommand named nothing.
func mergeCallerMode(caller, own string) string {
	if own == "" || own == "auto" {
		if caller != "" {
			return caller
		}
	}
	if own != "" {
		return own
	}
	return "auto"
}

func rejectExtraMode(mode, cmd, arg string) int {
	msg := fmt.Sprintf("%s: unexpected argument %q (see '%s --help')", cmd, arg, cmd)
	if isJSONFormat(mode) {
		return usageError(mode, msg, fmt.Sprintf("see '%s --help'", cmd))
	}
	fmt.Fprintln(os.Stderr, core.SanitizeText(msg))
	return exitUsage
}

// runVersion implements `toktop version`.
func runVersion(out io.Writer, args []string) int { return runVersionMode(out, args, "text") }

func runVersionMode(out io.Writer, args []string, callerMode string) int {
	rest, mode, dropErr := dropOutputFlagsMode(args)
	mode = mergeCallerMode(callerMode, mode)
	if dropErr != nil {
		return usageError(mode, "toktop version: "+dropErr.Error(), "see 'toktop version --help'")
	}
	args, dropErr = dropFalseBoolFlags(rest)
	if dropErr != nil {
		return usageError(mode, "toktop version: "+dropErr.Error(), "see 'toktop version --help'")
	}
	var termAt int
	args, termAt = dropTerminator(args)
	if len(args) > 0 {
		if termAt != 0 && isVersionArg(args[0]) {
			if len(args) > 1 {
				return rejectExtraMode(mode, "toktop version", args[1])
			}
			return versionStatusMode(out, mode)
		}
		if termAt != 0 && isHelpArg(args[0]) {
			if len(args) > 1 {
				return rejectExtraMode(mode, "toktop version", args[1])
			}
			return outputStatusMode(usage(out), mode)
		}
		if termAt != 0 && strings.HasPrefix(args[0], "-") {
			bare, _, _ := strings.Cut(strings.TrimLeft(args[0], "-"), "=")
			msg := fmt.Sprintf("toktop version: flag provided but not defined: %s%s (see 'toktop version --help')", flagToken(args[0]), flagMisspellingHint(bare, []string{"help", "version"}))
			if isJSONFormat(mode) {
				return usageError(mode, msg, "see 'toktop version --help'")
			}
			fmt.Fprintln(os.Stderr, core.SanitizeText(msg))
			return exitUsage
		}
		return rejectExtraMode(mode, "toktop version", args[0])
	}
	return versionStatusMode(out, mode)
}

// interpretArgs classifies leftovers after flag.Parse. help/version/completion/
// schema cover `toktop --once help` (the first-arg dispatch already handled a
// bare `toktop help`); everything else is an ssh:// target or a usage error.
func interpretArgs(args []string) (cmd string, remotes []string, err error) {
	if len(args) == 0 {
		return "", nil, nil
	}
	switch args[0] {
	case "help":
		return "help", args[1:], nil
	case "completion":
		return "completion", args[1:], nil
	case "schema":
		return "schema", args[1:], nil
	case "version":
		if len(args) > 1 {
			return "", nil, fmt.Errorf("toktop version: unexpected argument %q (see 'toktop version --help')", args[1])
		}
		return "version", nil, nil
	}
	for i, arg := range args {
		if hasURLScheme(arg, "ssh://") {
			remotes = append(remotes, arg)
			continue
		}
		if i > 0 && strings.HasPrefix(arg, "-") {
			// flag parsing stopped at the first positional, so a flag written
			// after an ssh:// target comes back as a leftover. Naming only the
			// argument would leave the reader with nothing to change.
			return "", nil, fmt.Errorf("toktop: %q must come before the ssh:// targets (see 'toktop --help')", arg)
		}
		return "", nil, unexpectedArg(arg)
	}
	return "", remotes, nil
}

// hasURLScheme reports whether arg opens with prefix, a "scheme://" literal
// compared case-insensitively on ASCII letters only, the way url.Parse
// lowercases a scheme: the argv routing above and remote.ParseTarget must
// agree on what a URL argument is, or "SSH://user@box" falls out of the
// target list as an unexpected argument while the parser would have taken
// it, and "HTTP://host" misses the --add hint its lowercase twin gets. The
// fold is core.FoldASCII, never a full case fold: the prefix is pure ASCII,
// and EqualFold would let U+017F stand for "s" here.
func hasURLScheme(arg, prefix string) bool {
	if len(arg) < len(prefix) {
		return false
	}
	return core.FoldASCII(arg[:len(prefix)]) == prefix
}

// unexpectedArg names the leftover and how to fix it. A subcommand word that
// did not come first says so and names the command that would work; only
// http(s) URLs suggest --add; other bare words point at --help.
func unexpectedArg(arg string) error {
	switch {
	case arg == "update":
		return fmt.Errorf("toktop: unexpected argument %q (the update subcommand must be first: toktop update)", arg)
	case arg == "help" || arg == "version" || arg == "completion" || arg == "schema" || arg == "snapshot" || arg == "dashboard":
		return fmt.Errorf("toktop: unexpected argument %q (the %s subcommand must be first: toktop %s)", arg, arg, arg)
	case hasURLScheme(arg, "http://") || hasURLScheme(arg, "https://"):
		return fmt.Errorf("toktop: unexpected argument %q (did you mean --add %s?)", arg, arg)
	default:
		if want, ok := wordSuggestion(arg, []string{"update", "help", "version", "completion", "schema", "snapshot", "dashboard"}); ok {
			return fmt.Errorf("toktop: unexpected argument %q (did you mean toktop %s? the subcommand must be first)", arg, want)
		}
		return fmt.Errorf("toktop: unexpected argument %q (see 'toktop --help')", arg)
	}
}
