// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"slices"
	"strings"
	"testing"
)

// outputFuzzTokens is the vocabulary the argv scanners below are driven
// with: every accepted spelling of -o/--output/--json, the missing-value
// and conflicting neighbours, "--", and ordinary positional words. Fuzzing
// raw bytes instead would almost never assemble a flag spelling, so the
// seeds spell the forms out and the fuzzer mutates the choice among them.
var outputFuzzTokens = []string{
	"--json", "-json", "--json=true", "--json=false", "--json=1", "--json=0",
	"--json=", "--json=yes", "--json=\x00",
	"--output", "-o", "-output", "--output=json", "--output=text",
	"--output=auto", "--output=yaml", "--output=", "-o=json", "-o=text",
	"-o=auto", "-o=", "-output=json", "--output==json",
	"json", "text", "auto", "yaml", "",
	"--", "-", "--bogus", "snapshot", "help",
}

// fuzzOutputArgs builds one argv from fuzzer-chosen token indices. The
// length is capped so a seed stays a command line, and an index past the
// vocabulary wraps rather than panicking the harness.
func fuzzOutputArgs(idx []byte) []string {
	n := len(idx)
	if n > 8 {
		n = 8
	}
	args := make([]string, 0, n)
	for i := range n {
		args = append(args, outputFuzzTokens[int(idx[i])%len(outputFuzzTokens)])
	}
	return args
}

// FuzzOutputArgvScans drives the three argv scans behind -o/--output/--json
// selection (peelLeadingOutput, scanOutputFlags via dropOutputFlagsMode and
// absorbOutput) with arbitrary flag sequences. This selection decides
// whether a scripted consumer gets JSON or text, and whether a conflict is
// a usage error or a silently wrong format: the scans must agree with each
// other on every sequence, a mode they accept must be one the format
// resolver knows, and "rest" must reconstruct the input minus the consumed
// flags. The fuzzed argv is untrusted in the same sense every CLI flag is:
// a wrapper script assembling arguments from captured output must not be
// able to turn a JSON consumer's run into a text run (or a panic) by
// smuggling a second output flag past the scan.
func FuzzOutputArgvScans(f *testing.F) {
	for _, seed := range [][]string{
		{"--json", "snapshot"},
		{"-o", "text", "--json"},
		{"--json=false", "-o", "text"},
		{"-o", "json", "-o", "text"},
		{"--output=yaml"},
		{"--output"},
		{"--", "--json"},
		{"snapshot", "-o", "json", "--", "-o", "text"},
		{"--json=true", "--json=false", "--output=auto"},
		{},
	} {
		idx := make([]byte, len(seed))
		for i, tok := range seed {
			idx[i] = byte(slices.Index(outputFuzzTokens, tok))
		}
		f.Add(idx)
	}
	f.Fuzz(func(t *testing.T, idx []byte) {
		args := fuzzOutputArgs(idx)

		// peelLeadingOutput: an accepted spec names a known mode, and the
		// peeled rest plus the consumed leading flags tile the input -
		// every element of rest comes from args, in order, and rest is a
		// suffix of args (peeling only takes a prefix).
		rest, spec, perr := peelLeadingOutput(args)
		if perr == nil {
			if spec.mode != "auto" && spec.mode != "text" && spec.mode != "json" {
				t.Fatalf("peelLeadingOutput(%q) accepted mode %q", args, spec.mode)
			}
			if spec.json && spec.mode != "json" {
				t.Fatalf("peelLeadingOutput(%q) = %+v: json set but mode is not json", args, spec)
			}
			if !isSuffix(args, rest) {
				t.Fatalf("peelLeadingOutput(%q) rest %q is not a suffix", args, rest)
			}
			// Deterministic: peeling the same argv twice agrees.
			rest2, spec2, perr2 := peelLeadingOutput(args)
			if perr2 != nil || spec2 != spec || !slices.Equal(rest2, rest) {
				t.Fatalf("peelLeadingOutput(%q) not deterministic: (%q,%+v,%v) then (%q,%+v,%v)",
					args, rest, spec, perr, rest2, spec2, perr2)
			}
		}

		// dropOutputFlagsMode and absorbOutput are two callers of one scan;
		// they must agree on whether the sequence is an error and, when it
		// is not, on the mode the scan selects. A sequence the peel accepts
		// may still conflict later in the argv, so no agreement is demanded
		// between peel and the scan - only that both scans share an answer.
		dropRest, dropMode, derr := dropOutputFlagsMode(args)
		absorbed, aerr := absorbOutput(outputSpec{mode: "auto"}, args)
		if (derr == nil) != (aerr == nil) {
			t.Fatalf("scans disagree on %q: drop err=%v, absorb err=%v", args, derr, aerr)
		}
		if derr == nil {
			if absorbed.modeName() != dropMode {
				t.Fatalf("scans disagree on %q: drop mode %q, absorb mode %q", args, dropMode, absorbed.modeName())
			}
			// No output flag survives before a "--" terminator; past one
			// everything is positional data the scan must keep whole.
			for _, a := range dropRest {
				if a == "--" {
					break
				}
				if isOutputFlagToken(a) {
					t.Fatalf("dropOutputFlagsMode(%q) kept output flag %q in rest %q", args, a, dropRest)
				}
			}
			// Rest reconstructs the input: consumed output flags removed,
			// everything else kept in order, "--" included in rest.
			if want := withoutOutputFlags(args); !slices.Equal(dropRest, want) {
				t.Fatalf("dropOutputFlagsMode(%q) rest = %q, want %q", args, dropRest, want)
			}
		}
	})
}

// isSuffix reports whether suffix is a suffix of args.
func isSuffix(args, suffix []string) bool {
	if len(suffix) > len(args) {
		return false
	}
	return slices.Equal(args[len(args)-len(suffix):], suffix)
}

// isOutputFlagToken reports whether a is an output flag the scan consumes
// (a bare --json/-json or a --json=<v> spelling). Values taken as the
// argument of -o/--output are not flags themselves.
func isOutputFlagToken(a string) bool {
	if a == "--json" || a == "-json" {
		return true
	}
	_, isForm, _ := parseJSONBool(a)
	return isForm
}

// withoutOutputFlags recomputes dropOutputFlagsMode's rest from the input
// text alone: output-flag spellings and their separate values are removed
// up to "--", which and everything after it is kept whole.
func withoutOutputFlags(args []string) []string {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			return rest
		}
		if isOutputFlagToken(a) {
			continue
		}
		switch {
		case a == "--output" || a == "-o" || a == "-output":
			i++
		case strings.HasPrefix(a, "--output=") || strings.HasPrefix(a, "-output=") || strings.HasPrefix(a, "-o="):
		default:
			rest = append(rest, a)
		}
	}
	return rest
}
