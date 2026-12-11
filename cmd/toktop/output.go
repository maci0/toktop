package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/maci0/toktop/internal/core"
	"golang.org/x/term"
)

// Output selection for the CLI Spec. auto is text on a terminal and JSON
// when stdout is not one. An explicit text or json value wins either way.
// --json is the same choice as --output json.

const (
	exitFailure     = 1
	exitUsage       = 2
	exitTTYRequired = 4
)

type outputSpec struct {
	mode     string
	explicit bool
	json     bool
	// jsonMode records mode == "json" came from --json, and byOutput that it
	// came from -o/--output. --json=false undoes only the first: it clears
	// the json choice, not an -o json beside it.
	jsonMode bool
	byOutput bool
}

// apply folds an -o/--output value in.
func (s *outputSpec) apply(mode string) error {
	switch mode {
	case "auto", "text", "json":
	default:
		return fmt.Errorf("--output must be auto, text, or json, not %q", mode)
	}
	if s.explicit && s.mode != "auto" && mode != "auto" && s.mode != mode {
		if mode == "json" {
			// The error is reported in the format the caller asked for
			// second; recording it here keeps '-o text --json' in the
			// JSON envelope '--json -o text' already gets.
			s.json = true
		}
		return fmt.Errorf("--output given twice with different values (%s and %s)", s.mode, mode)
	}
	if s.json && mode == "text" {
		return fmt.Errorf("--json conflicts with --output text")
	}
	if mode != "auto" {
		s.mode = mode
		s.byOutput = true
		s.jsonMode = false
	}
	s.explicit = true
	return nil
}

// setJSON folds --json (bare, true) and --json=<bool> in, last one wins the
// way the FlagSet's bool does. False is not the flag absent: '--json=false
// -o text' is a text run, not a conflict, and '--json --json=false' undoes
// the first. An invalid value names the flag the FlagSet would.
func (s *outputSpec) setJSON(v bool) error {
	if !v {
		s.json = false
		if s.jsonMode && !s.byOutput {
			s.mode = "auto"
			s.explicit = false
		}
		s.jsonMode = false
		return nil
	}
	if s.explicit && s.mode != "auto" && s.mode != "json" {
		s.json = true
		return fmt.Errorf("--output given twice with different values (%s and json)", s.mode)
	}
	s.json = true
	s.jsonMode = true
	s.mode = "json"
	s.explicit = true
	return nil
}

// parseJSONBool reads a --json=<v> value; isForm is false when arg is not
// that flag.
func parseJSONBool(arg string) (bool, bool, error) {
	for _, prefix := range [...]string{"--json=", "-json="} {
		if v, ok := strings.CutPrefix(arg, prefix); ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return false, true, fmt.Errorf("invalid boolean value %q for flag --json: parse error", v)
			}
			return b, true, nil
		}
	}
	return false, false, nil
}

// modeName is the format spec selects: --json overrides whatever --output
// said, so every caller that reports in the chosen format reads it here
// rather than re-deriving the precedence.
func (s outputSpec) modeName() string {
	if s.json {
		return "json"
	}
	return s.mode
}

// foldOutputToken folds one output flag at args[i] into s, returning the
// index past it. folded is false when args[i] is not an output flag ("--"
// included): the caller decides whether that stops its walk (peelLeadingOutput)
// or is collected and skipped past (scanOutputFlags). On error s keeps
// whatever the failed fold recorded, which absorbOutput needs to report the
// failure in the chosen format.
func foldOutputToken(s *outputSpec, args []string, i int) (next int, folded bool, err error) {
	a := args[i]
	if b, isJSON, jerr := parseJSONBool(a); isJSON {
		if jerr != nil {
			return i, true, jerr
		}
		if err := s.setJSON(b); err != nil {
			return i, true, err
		}
		return i + 1, true, nil
	}
	switch {
	case a == "--json" || a == "-json":
		if err := s.setJSON(true); err != nil {
			return i, true, err
		}
		return i + 1, true, nil
	case a == "--output" || a == "-o" || a == "-output":
		if i+1 >= len(args) || outputValueMissing(args[i+1]) {
			return i, true, fmt.Errorf("%s needs a value (auto, text, or json)", longOutput(a))
		}
		if err := s.apply(args[i+1]); err != nil {
			return i, true, err
		}
		return i + 2, true, nil
	case strings.HasPrefix(a, "--output=") || strings.HasPrefix(a, "-output="):
		v := a[strings.Index(a, "=")+1:]
		if err := s.apply(v); err != nil {
			return i, true, err
		}
		return i + 1, true, nil
	case strings.HasPrefix(a, "-o="):
		if err := s.apply(strings.TrimPrefix(a, "-o=")); err != nil {
			return i, true, err
		}
		return i + 1, true, nil
	default:
		return i, false, nil
	}
}

// peelLeadingOutput takes -o, --output, and --json off the front of args.
// Global flags are accepted before the command word. Flags after that stay
// for the command's own parser, which drops the same spellings.
func peelLeadingOutput(args []string) ([]string, outputSpec, error) {
	spec := outputSpec{mode: "auto"}
	for i := 0; i < len(args); {
		next, folded, err := foldOutputToken(&spec, args, i)
		if err != nil {
			return nil, spec, err
		}
		if !folded {
			return args[i:], spec, nil
		}
		i = next
	}
	return args[len(args):], spec, nil
}

func outputValueMissing(v string) bool {
	return v == "" || (strings.HasPrefix(v, "-") && v != "-")
}

func longOutput(flagName string) string {
	if flagName == "-o" {
		return "--output"
	}
	return flagName
}

// dropOutputFlagsMode removes output flags wherever they sit, so a subcommand
// that parses its own FlagSet does not reject a global -o written after it,
// and reports failures in the format its caller chose.
func dropOutputFlagsMode(args []string) ([]string, string, error) {
	var rest []string
	spec, err := scanOutputFlags(args, outputSpec{mode: "auto"}, func(a string) { rest = append(rest, a) })
	if err != nil {
		return nil, spec.modeName(), err
	}
	return rest, spec.modeName(), nil
}

// absorbOutput reads -o, --output, and --json wherever they sit and folds
// them into spec. A parse failure still has to know whether the failure
// itself is reported as text or as the JSON envelope.
func absorbOutput(spec outputSpec, args []string) (outputSpec, error) {
	return scanOutputFlags(args, spec, nil)
}

// scanOutputFlags is the one anywhere-in-args output-flag scan both
// dropOutputFlagsMode and absorbOutput ran as separate copies: a spelling
// added to one (or a missing-value guard dropped from one) left the two
// disagreeing about what a caller wrote. peelLeadingOutput folds through
// the same foldOutputToken step, stopping at the first token it does not
// fold. keep, when non-nil, collects the arguments that are not output
// flags, which is dropOutputFlagsMode's rest; absorbOutput passes nil
// because it only folds the flags into spec. The scan stops at "--":
// everything past it is positional for every caller. On error the spec as
// folded so far comes back with it, which absorbOutput needs to report
// the failure in the chosen format; dropOutputFlagsMode discards it and
// answers "auto".
func scanOutputFlags(args []string, spec outputSpec, keep func(string)) (outputSpec, error) {
	for i := 0; i < len(args); {
		a := args[i]
		next, folded, err := foldOutputToken(&spec, args, i)
		if err != nil {
			return spec, err
		}
		if !folded {
			if a == "--" {
				if keep != nil {
					for _, rest := range args[i:] {
						keep(rest)
					}
				}
				return spec, nil
			}
			if keep != nil {
				keep(a)
			}
			i++
			continue
		}
		i = next
	}
	return spec, nil
}

// mergeOutput combines a leading -o/--json with the flags the top-level
// FlagSet parsed. --json forces json. Two explicit formats that disagree
// are a usage error. The FlagSet keeps only the last -o, so a caller who
// wrote conflicting trailing values (`-o json -o text`) would read as one
// choice here; absorbOutput over the original args restates the conflict
// the same way peelLeadingOutput does for leading values, so placement
// after another flag or the subcommand cannot hide it.
//
// On error the returned mode is the format the error is reported in, so
// '-o text --json' and '--json -o text' both land in the JSON envelope
// instead of whichever spelling happened to come first.
func mergeOutput(spec outputSpec, f *cliFlags, explicit map[string]bool, args ...[]string) (string, error) {
	// The scan restates every trailing conflict and folds the trailing
	// values over the leading spec, so the resolved mode below is that
	// fold rather than the FlagSet's last-value-only f.output. An explicit
	// trailing auto after an explicit leading json therefore resolves to
	// json, not back to auto: apply leaves an auto argument not overwriting
	// a set mode, and the FlagSet value alone would have erased it.
	merged := spec
	if len(args) > 0 {
		var err error
		merged, err = absorbOutput(spec, args[0])
		if err != nil {
			return merged.modeName(), err
		}
	}
	errMode := merged.modeName()
	// With no scan args (`mergeOutput` called on the FlagSet parse
	// alone) the scan fold carries nothing, so the FlagSet visit is
	// the only record that --json was given — and a caller there sets
	// jsonOut with it. With scan args the fold already carries the
	// last --json value including a false one, so presence must not
	// count again or '--json=false' would conflict with -o text. The
	// FlagSet bool is the last value either way.
	jsonFromFlags := f.jsonOut
	if len(args) > 0 {
		// With scan args the fold is authoritative for --json, including
		// its absence: f.jsonOut is the FlagSet's last value, which a
		// previous in-process runMain (the test binary drives several)
		// left set when it resolved auto to json. Reading it here faked
		// a --json the caller never wrote and made -o text conflict
		// with it on the next run. merged.json already carries the
		// scan's last --json value, false included.
		jsonFromFlags = false
	} else if explicit["json"] {
		jsonFromFlags = true
	}
	mode := "auto"
	set := false
	if merged.explicit {
		mode = merged.mode
		set = true
	}
	if explicit["output"] || explicit["o"] {
		switch f.output {
		case "auto", "text", "json":
		default:
			if f.output != "" {
				errMode = "json"
			}
			return errMode, fmt.Errorf("--output must be auto, text, or json, not %q", f.output)
		}
		if set && mode != "auto" && f.output != "auto" && mode != f.output {
			if mode == "json" || f.output == "json" {
				errMode = "json"
			}
			return errMode, fmt.Errorf("--output given twice with different values (%s and %s)", mode, f.output)
		}
		if (merged.json || jsonFromFlags) && f.output == "text" {
			return "json", fmt.Errorf("--json conflicts with --output text")
		}
		// Only a non-auto FlagSet value replaces the folded mode. The
		// scan already folded it when it agreed; an auto here is the
		// trailing-auto case above, which must not clear a leading json.
		if f.output != "auto" {
			mode = f.output
		}
		set = true
	}
	// Effective --json is its last value: the scan's fold over the peeled
	// leading spec, or the FlagSet's parse of a spelling the scan does
	// not fold. Presence alone meant '--json=false' forced JSON and
	// conflicted with -o text, so the FlagSet half reads its value too.
	// A caller with no args to scan (a direct call) hands the set alone:
	// there the visit is the last word, as it was before the fold landed.
	if merged.json || jsonFromFlags {
		if set && mode != "auto" && mode != "json" {
			return "json", fmt.Errorf("--json conflicts with --output %s", mode)
		}
		mode = "json"
	}
	if mode == "" {
		mode = "auto"
	}
	return mode, nil
}

// resolvedFormat applies auto. Stdout is the stream whose terminal-ness
// selects the format, matching the snapshot that is about to be written there.
func resolvedFormat(mode string) string {
	switch mode {
	case "json", "text":
		return mode
	default:
		if term.IsTerminal(int(os.Stdout.Fd())) {
			return "text"
		}
		return "json"
	}
}

type errorBody struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

type errorDoc struct {
	Error errorBody `json:"error"`
}

// usageFail reports a usage error and returns its exit code. msg may already
// carry the "toktop: " prefix the other startup lines use; text mode prints
// that prefix once. The hint names the help screen, so a validation failure
// in either format says where the flags are listed. A caller whose msg
// already ends with "(<hint>)" keeps the hint: reportError drops the
// duplication per format (text prints the line once, JSON moves the advice
// out of the message into the hint field), so the envelope carries the
// same fields whichever spelling the caller used.
func usageFail(mode, msg string) int {
	reportError(mode, "usage", strings.TrimPrefix(msg, "toktop: "), "see 'toktop --help'")
	return exitUsage
}

// usageError reports a subcommand usage failure in the selected format.
// msg keeps the wording the text path already prints; in the envelope it
// becomes the message field (reportError moves a trailing "(hint)" into
// the hint field), so no text is lost between formats.
func usageError(mode, msg, hint string) int {
	// Text mode already carries any "toktop:" prefix in msg; the envelope
	// message drops it, matching usageFail. Callers that print text
	// themselves pass msg unchanged.
	clean := strings.TrimPrefix(msg, "toktop: ")
	reportError(mode, "usage", clean, hint)
	return exitUsage
}

// isJSONFormat reports whether mode resolves to JSON (explicit json, or
// auto off a terminal). Subcommands use it to suppress prose usage screens
// in JSON mode, where the envelope is the whole of stderr's last line.
func isJSONFormat(mode string) bool {
	return resolvedFormat(mode) == "json"
}

// compactJSONIfPiped rewrites an indented document as one line when stdout
// is not a terminal. A terminal keeps the indented form. A document that
// does not parse is returned unchanged.
func compactJSONIfPiped(report string) string {
	if term.IsTerminal(int(os.Stdout.Fd())) {
		return report
	}
	var doc any
	if err := json.Unmarshal([]byte(report), &doc); err != nil {
		return report
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return report
	}
	return string(b)
}

// msgHasHintPrefix reports whether msg already ends with the opening words
// of hint, as the tty_required line does ("... (use --once for static
// output)" against hint "use --once or snapshot for static output"). The
// check anchors at the end of msg: a bare "see" anywhere in the message
// (a "seeded" run) is not the "(see 'toktop --help')" advice.
func msgHasHintPrefix(msg, hint string) bool {
	prefix, _, _ := strings.Cut(hint, " or ")
	prefix, _, _ = strings.Cut(prefix, " for ")
	if prefix == hint {
		prefix, _, _ = strings.Cut(hint, " ")
	}
	trimmed := strings.TrimSpace(msg)
	open := strings.LastIndex(trimmed, " (")
	return prefix != "" && strings.HasSuffix(trimmed, ")") &&
		open >= 0 && strings.HasPrefix(trimmed[open+2:], prefix)
}

// reportError writes a usage or runtime failure. Text mode is one human line
// on stderr. JSON mode (explicit, or auto when stdout is not a terminal) is
// the error envelope, and it is the last line on stderr. Text mode repeats
// the hint on the same line unless msg already carries it, so a hint that
// exists in the envelope is never lost for a terminal reader.
func reportError(mode, kind, msg, hint string) {
	if resolvedFormat(mode) == "json" {
		// Several callers word the text line with its advice already in
		// it ("no help topic for \"x\" (see 'toktop --help')") and pass
		// the same advice as hint. In the envelope that advice belongs
		// in the hint field alone: left in both, a consumer reads the
		// same sentence twice, and the de-duplication text mode already
		// does below never reached the structured form. Only the exact
		// trailing "(hint)" is cut; advice the caller merely shortened
		// into the message (the tty_required line) stays, as its hint
		// field carries the fuller spelling.
		if hint != "" {
			msg = strings.TrimSuffix(msg, " ("+hint+")")
		}
		b, err := json.Marshal(errorDoc{Error: errorBody{Kind: kind, Message: msg, Hint: hint}})
		if err != nil {
			fmt.Fprintf(os.Stderr, "toktop: %s\n", core.SingleLine(msg))
			return
		}
		fmt.Fprintln(os.Stderr, string(b))
		return
	}
	// Text mode is terminal-bound: msg routinely splices argv and flag
	// values (the flag package's own "flag provided but not defined: --x"
	// carries the bare token with no quoting to neutralize it), so the
	// fold belongs here at the last hop rather than at every caller.
	// JSON mode keeps msg verbatim: encoding/json escapes controls, a
	// pipe consumer reads the field as data, and tests pin the verbatim
	// message. SanitizeText here (ANSI/C0/C1/bidi stripped, '\n'/'\t' kept)
	// rather than operatorText's SingleLine fold, so a message that
	// legitimately spans lines keeps its shape.
	msg = core.SanitizeText(msg)
	hint = core.SanitizeText(hint)
	// Some callers embed a shorter form of the same advice in msg (the
	// tty_required line ends "(use --once for static output)"). A hint that
	// shares its first words with the message tail is the same advice, not
	// a second one to append.
	if hint != "" && !strings.Contains(msg, hint) && !msgHasHintPrefix(msg, hint) {
		fmt.Fprintf(os.Stderr, "toktop: %s (%s)\n", msg, hint)
		return
	}
	fmt.Fprintf(os.Stderr, "toktop: %s\n", msg)
}

// writeJSONDoc writes one JSON document. Compact when stdout is not a
// terminal, indented when it is, so a person reading a terminal gets a
// document they can scan and a pipe gets one line.
func writeJSONDoc(w io.Writer, v any) int {
	var (
		b   []byte
		err error
	)
	if term.IsTerminal(int(os.Stdout.Fd())) {
		b, err = json.MarshalIndent(v, "", "  ")
	} else {
		b, err = json.Marshal(v)
	}
	if err != nil {
		reportError("json", "failure", err.Error(), "")
		return exitFailure
	}
	_, err = fmt.Fprintln(w, string(b))
	return outputStatusMode(err, "json")
}
