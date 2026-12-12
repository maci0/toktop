package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Output-format selection is the contract scripted consumers parse: a
// conflict dropped here turns a usage error into a silently wrong format.
// These tests pin the previously-uncovered peel/merge/report paths in
// output.go (apply, peelLeadingOutput error arms, mergeOutput conflicts,
// warnIgnoredOutput).

func TestOutputSpecApplyConflicts(t *testing.T) {
	cases := []struct {
		name    string
		seed    outputSpec
		mode    string
		wantErr string
	}{
		{"json then text conflicts", outputSpec{mode: "json", explicit: true, json: true}, "text", "given twice with different values"},
		{"text then json conflicts", outputSpec{mode: "text", explicit: true}, "json", "given twice with different values"},
		{"same value twice ok", outputSpec{mode: "json", explicit: true}, "json", ""},
		{"auto after json keeps json", outputSpec{mode: "json", explicit: true}, "auto", ""},
		{"bogus rejected", outputSpec{mode: "auto"}, "yaml", "--output must be auto, text, or json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.seed
			err := s.apply(tc.mode)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("apply(%q) = %v, want nil", tc.mode, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("apply(%q) = %v, want error containing %q", tc.mode, err, tc.wantErr)
			}
		})
	}
	// auto arg must not overwrite a set mode (the trailing-auto-erases-leading-json bug).
	s := outputSpec{mode: "json", explicit: true}
	if err := s.apply("auto"); err != nil {
		t.Fatal(err)
	}
	if s.mode != "json" {
		t.Fatalf("apply(auto) overwrote mode to %q, want json preserved", s.mode)
	}
}

func TestPeelLeadingOutput(t *testing.T) {
	t.Run("missing value", func(t *testing.T) {
		for _, args := range [][]string{{"--output"}, {"-o"}, {"--output", "--json"}, {"-o", "-x"}} {
			if _, _, err := peelLeadingOutput(args); err == nil {
				t.Fatalf("peelLeadingOutput(%v) succeeded, want missing-value error", args)
			}
		}
	})
	t.Run("equals spellings", func(t *testing.T) {
		rest, spec, err := peelLeadingOutput([]string{"--output=json", "snapshot"})
		if err != nil || spec.mode != "json" || len(rest) != 1 || rest[0] != "snapshot" {
			t.Fatalf("peel --output=json = %v %+v %v, want [snapshot] json nil", rest, spec, err)
		}
		rest, spec, err = peelLeadingOutput([]string{"-o=text", "--json"})
		// -o=text then --json: apply(json) after explicit text must conflict.
		if err == nil {
			t.Fatalf("peel -o=text --json = %v %+v, want conflict error", rest, spec)
		}
	})
	t.Run("stops at command word", func(t *testing.T) {
		rest, spec, err := peelLeadingOutput([]string{"--json", "snapshot", "-o", "text"})
		if err != nil || spec.mode != "json" || !spec.json {
			t.Fatalf("peel spec = %+v %v, want json", spec, err)
		}
		if len(rest) != 3 || rest[0] != "snapshot" {
			t.Fatalf("peel rest = %v, want [snapshot -o text] untouched after command", rest)
		}
	})
	t.Run("bogus value", func(t *testing.T) {
		if _, _, err := peelLeadingOutput([]string{"--output=yaml"}); err == nil {
			t.Fatal("peel --output=yaml succeeded, want rejection")
		}
	})
	t.Run("longOutput alias", func(t *testing.T) {
		if got := longOutput("-o"); got != "--output" {
			t.Fatalf("longOutput(-o) = %q, want --output", got)
		}
		if got := longOutput("--output"); got != "--output" {
			t.Fatalf("longOutput(--output) = %q, want --output", got)
		}
	})
}

func TestMergeOutputConflicts(t *testing.T) {
	auto := outputSpec{mode: "auto"}
	// Trailing conflicting pair collapses in FlagSet to last value; the
	// absorb scan over original args must still surface the conflict.
	if _, err := mergeOutput(auto, &cliFlags{output: "text"}, map[string]bool{"output": true}, []string{"-o", "json", "-o", "text"}); err == nil {
		t.Fatal("mergeOutput accepted conflicting trailing -o json -o text")
	}
	// Leading json + trailing auto resolves to json, not auto.
	got, err := mergeOutput(outputSpec{mode: "json", explicit: true, json: true}, &cliFlags{output: "auto"}, map[string]bool{"output": true}, []string{"-o", "auto"})
	if err != nil || got != "json" {
		t.Fatalf("mergeOutput leading json + trailing auto = %q %v, want json nil", got, err)
	}
	// --json flag vs explicit text output. The effective boolean is
	// f.jsonOut, not presence in explicit: '--json=false' visits "json"
	// with a false value under a4f9e0f, so both halves are set here.
	if _, err := mergeOutput(auto, &cliFlags{output: "text", jsonOut: true}, map[string]bool{"output": true, "json": true}); err == nil {
		t.Fatal("mergeOutput accepted --json with --output text")
	}
	// Bogus FlagSet value rejected even without trailing args.
	if _, err := mergeOutput(auto, &cliFlags{output: "yaml"}, map[string]bool{"output": true}); err == nil {
		t.Fatal("mergeOutput accepted bogus -o yaml")
	}
	// Clean text selection passes through.
	got, err = mergeOutput(auto, &cliFlags{output: "text"}, map[string]bool{"output": true})
	if err != nil || got != "text" {
		t.Fatalf("mergeOutput text = %q %v, want text nil", got, err)
	}
}

func TestResolvedFormatAndReportError(t *testing.T) {
	// Explicit modes are terminal-independent; only auto reads the TTY.
	// Under `go test` stdout is not a terminal, so auto resolves to json.
	if got := resolvedFormat("json"); got != "json" {
		t.Fatalf("resolvedFormat(json) = %q, want json", got)
	}
	if got := resolvedFormat("text"); got != "text" {
		t.Fatalf("resolvedFormat(text) = %q, want text", got)
	}
	if got := resolvedFormat("auto"); got != "json" && got != "text" {
		t.Fatalf("resolvedFormat(auto) = %q, want json or text only", got)
	}
	// reportError in json mode: last stderr line is the envelope with kind.
	got := captureStderr(t, func() { reportError("json", "usage", "bad flag", "see help") })
	if !strings.Contains(got, "\"kind\":\"usage\"") || !strings.Contains(got, "bad flag") || !strings.Contains(got, "see help") {
		t.Fatalf("reportError json = %q, want envelope with kind/message/hint", got)
	}
	// Text mode: single human line, no envelope, hint kept on that line
	// unless the message already carries it.
	got = captureStderr(t, func() { reportError("text", "usage", "bad flag", "see help") })
	if got != "toktop: bad flag (see help)\n" {
		t.Fatalf("reportError text = %q, want %q", got, "toktop: bad flag (see help)\n")
	}
	got = captureStderr(t, func() { reportError("text", "usage", "bad flag (see help)", "see help") })
	if got != "toktop: bad flag (see help)\n" {
		t.Fatalf("reportError text dup hint = %q, want %q", got, "toktop: bad flag (see help)\n")
	}
	// usageFail returns exitUsage, strips a duplicated prefix once, and
	// points at the help screen in both formats.
	var code int
	got = captureStderr(t, func() { code = usageFail("text", "toktop: bad flag") })
	if code != exitUsage || got != "toktop: bad flag (see 'toktop --help')\n" {
		t.Fatalf("usageFail = code %d %q, want %d single-prefix line with hint", code, got, exitUsage)
	}
	got = captureStderr(t, func() { code = usageFail("json", "toktop: bad flag") })
	if code != exitUsage || !strings.Contains(got, "\"hint\":\"see 'toktop --help'\"") {
		t.Fatalf("usageFail json = code %d %q, want hint in envelope", code, got)
	}
	// A message carrying the hint's first word mid-sentence ("seeded")
	// does not already carry the advice; the hint still appends.
	got = captureStderr(t, func() { code = usageFail("text", "a seeded one-shot run") })
	if code != exitUsage || got != "toktop: a seeded one-shot run (see 'toktop --help')\n" {
		t.Fatalf("usageFail seeded = code %d %q, want hint appended", code, got)
	}

	// writeJSONDoc appends a newline and reports marshal failure, not panic.
	var buf bytes.Buffer
	if code := writeJSONDoc(&buf, map[string]string{"a": "b"}); code != 0 || !strings.Contains(buf.String(), "\"a\":\"b\"") || !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("writeJSONDoc ok doc = code %d %q, want 0 and newline-terminated JSON", code, buf.String())
	}
	var code2 int
	stderr := captureStderr(t, func() { code2 = writeJSONDoc(&buf, func() {}) })
	if code2 != exitFailure {
		t.Fatalf("writeJSONDoc unmarshalable = code %d, want exitFailure %d (stderr %q)", code2, exitFailure, stderr)
	}
}

func TestWarnIgnoredOutput(t *testing.T) {
	cases := []struct {
		name    string
		set     map[string]bool
		f       *cliFlags
		leading outputSpec
		want    string // substring; empty = silence
	}{
		{"explicit output without once warns", map[string]bool{"output": true}, &cliFlags{}, outputSpec{mode: "auto"}, "--output has no effect without --once or snapshot"},
		{"explicit output with once silent on that line", map[string]bool{"output": true}, &cliFlags{once: true}, outputSpec{mode: "auto"}, ""},
		{"leading explicit without once warns", map[string]bool{}, &cliFlags{}, outputSpec{mode: "text", explicit: true}, "--output has no effect"},
		{"leading json flag alone does not warn output line", map[string]bool{}, &cliFlags{}, outputSpec{mode: "json", explicit: true, json: true}, ""},
		{"plain replaced by explicit json output", map[string]bool{"output": true}, &cliFlags{once: true, plain: true, jsonOut: true}, outputSpec{mode: "json", explicit: true}, "--plain has no effect with --output json"},
		{"plain replaced by piped json warns json line", map[string]bool{}, &cliFlags{once: true, plain: true, jsonOut: true}, outputSpec{mode: "auto"}, "--plain has no effect with --json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := captureStderr(t, func() { warnIgnoredOutput(tc.set, tc.f, tc.leading) })
			if tc.want == "" {
				if got != "" {
					t.Fatalf("warnIgnoredOutput() = %q, want silence", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("warnIgnoredOutput() = %q, want mention of %q", got, tc.want)
			}
		})
	}
}

// runSchema: the schema command is always JSON on success and a usage
// envelope on a bogus/unknown path. Pinning the exit codes and the
// prefix filter matters: a consumer codegens from this document, so a
// filter that returned everything (or nothing) would mislead silently.
// Previously 0% covered (dispatch only via main).
func TestRunSchemaFiltersAndRejects(t *testing.T) {
	var buf bytes.Buffer
	if code := runSchema(&buf, nil, "auto"); code != 0 {
		t.Fatalf("runSchema() code = %d, want 0; buf=%q", code, buf.String())
	}
	if !strings.Contains(buf.String(), "\"clispec\":\"0.3\"") {
		t.Fatalf("runSchema() doc missing clispec 0.3: %q", buf.String()[:min(200, len(buf.String()))])
	}
	if !strings.Contains(buf.String(), "\"name\":\"snapshot\"") {
		t.Fatalf("runSchema() doc missing snapshot command")
	}
	buf.Reset()
	if code := runSchema(&buf, []string{"snapshot"}, "auto"); code != 0 {
		t.Fatalf("runSchema(snapshot) code = %d, want 0", code)
	}
	var doc struct {
		Commands []struct{ Name string } `json:"commands"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("runSchema(snapshot) not JSON: %v: %q", err, buf.String())
	}
	if len(doc.Commands) != 1 || doc.Commands[0].Name != "snapshot" {
		t.Fatalf("runSchema(snapshot) commands = %+v, want exactly [snapshot]", doc.Commands)
	}
	// Unknown path: usage exit, envelope on stderr, nothing on stdout doc.
	buf.Reset()
	var code int
	stderr := captureStderr(t, func() { code = runSchema(&buf, []string{"bogus-cmd"}, "text") })
	if code != exitUsage {
		t.Fatalf("runSchema(bogus) code = %d, want exitUsage %d", code, exitUsage)
	}
	if !strings.Contains(stderr, "bogus-cmd") {
		t.Fatalf("runSchema(bogus) stderr = %q, want the named path", stderr)
	}
	// An explicit empty word names no command, like `help ''`: joining it
	// produced the no-argument path, so the whole document printed where
	// every sibling subcommand refuses.
	buf.Reset()
	stderr = captureStderr(t, func() { code = runSchema(&buf, []string{""}, "text") })
	if code != exitUsage || buf.Len() != 0 {
		t.Fatalf("runSchema(empty) code = %d stdout = %q, want exitUsage and silence", code, buf.String())
	}
	if !strings.Contains(stderr, "no command") {
		t.Fatalf("runSchema(empty) stderr = %q, want the named path", stderr)
	}
	// An unknown flag beside --help/--version answers the screen, as at
	// the top level and in update/completion.
	buf.Reset()
	if code := runSchema(&buf, []string{"--bogus", "--help"}, "auto"); code != 0 {
		t.Fatalf("runSchema(--bogus --help) code = %d, want 0", code)
	}
	if !strings.Contains(buf.String(), "Usage:") {
		t.Fatalf("runSchema(--bogus --help) did not print the help screen: %q", buf.String()[:min(200, len(buf.String()))])
	}
	buf.Reset()
	if code := runSchema(&buf, []string{"--bogus", "--version"}, "auto"); code != 0 {
		t.Fatalf("runSchema(--bogus --version) code = %d, want 0", code)
	}
	if !strings.HasPrefix(buf.String(), "toktop ") {
		t.Fatalf("runSchema(--bogus --version) did not print the version: %q", buf.String())
	}
	// filterCommands prefix: "snap" must not match "snapshot" (only exact or prefix+' ').
	cmds := newSchema("v").Commands
	if got := filterCommands(cmds, "snap"); len(got) != 0 {
		t.Fatalf("filterCommands(snap) = %d commands, want 0 (partial word must not match)", len(got))
	}
}
