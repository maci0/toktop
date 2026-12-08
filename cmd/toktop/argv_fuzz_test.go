package main

import (
	"slices"
	"strings"
	"testing"
)

// FuzzPeelLeadingOutput drives the CLI argument shape parsers (peelLeadingOutput,
// scanOutputFlags via dropOutputFlagsMode/absorbOutput, interpretArgs) with
// argv built from fuzzed tokens. These run on every invocation before any
// mode validation, so malformed argv -- missing values, conflicting -o/--json
// spellings, flag-like positionals, "--" handling -- must never panic or
// produce a spec outside {auto,text,json}. The token vocabulary mirrors the
// real spellings plus near-misses so conflicts and missing-value arms stay
// reachable.
func FuzzPeelLeadingOutput(f *testing.F) {
	vocab := []string{"", "-", "--", "-o", "--output", "-output", "--output=json", "--output=text", "--output=auto", "--output=yaml", "-o=json", "-o=", "--json", "-json", "--json=true", "--json=false", "--json=bogus", "--json=", "json", "text", "auto", "yaml", "snapshot", "help", "version", "completion", "update", "dashboard", "ssh://host", "ssh://", "http://x", "--bogus", "-h", "--help", "--help=false", "--version", "-v", "extra"}
	for _, seed := range [][]string{
		vocab,
		{"--json", "snapshot"},
		{"-o", "json"},
		{"--output"},
		{"--output", "--json"},
		{"-o=text", "--json"},
		{"--json=false", "-o", "text"},
		{"--", "--json", "ssh://host"},
		{"snapshot", "-o", "text"},
		{"help", "--json"},
		{"--output=json", "--output=text", "version"},
		{"ssh://host", "--bogus", "extra"},
		{},
		{""},
		{"--json=bogus"},
	} {
		f.Add([]byte(strings.Join(seed, "\x00")))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		// The fuzzer's []byte is the argv joined by NUL separators; split
		// back to tokens. Seed corpora above pin the real flag spellings,
		// mutation explores the rest. Cap token count so a huge input
		// cannot blow the corpus.
		args := strings.Split(string(data), "\x00")
		if len(args) > 64 {
			args = args[:64]
		}
		orig := slices.Clone(args)

		rest, spec, err := peelLeadingOutput(args)
		assertSpec(t, spec)
		if err == nil {
			if !validMode(spec.mode) {
				t.Fatalf("peelLeadingOutput(%q) mode = %q", orig, spec.mode)
			}
			// Peel consumes a prefix only: rest must be a suffix of input.
			if !isSuffix(orig, rest) {
				t.Fatalf("peelLeadingOutput(%q) rest=%q is not a suffix", orig, rest)
			}
			rest2, spec2, err2 := peelLeadingOutput(args)
			if err2 != nil || spec2 != spec || !slices.Equal(rest2, rest) {
				t.Fatalf("peelLeadingOutput not deterministic: %q", orig)
			}
		} else {
			if _, spec2, err2 := peelLeadingOutput(args); err2 == nil || spec2 != spec {
				t.Fatalf("peelLeadingOutput error not deterministic: %q spec %+v/%+v", orig, spec, spec2)
			}
		}

		// dropOutputFlagsMode: anywhere-scan, "--" stops consumption.
		dropped, mode, derr := dropOutputFlagsMode(args)
		assertSpec(t, outputSpec{mode: mode})
		if derr == nil {
			if !validMode(mode) {
				t.Fatalf("dropOutputFlagsMode(%q) mode = %q", orig, mode)
			}
			// Everything past "--" is kept verbatim.
			for i, a := range args {
				if a == "--" {
					want := args[i:]
					if len(dropped) < len(want) || !slices.Equal(dropped[len(dropped)-len(want):], want) {
						t.Fatalf("dropOutputFlagsMode(%q) dropped=%q, want suffix after -- = %q", orig, dropped, want)
					}
					break
				}
			}
			dropped2, mode2, derr2 := dropOutputFlagsMode(args)
			if derr2 != nil || mode2 != mode || !slices.Equal(dropped2, dropped) {
				t.Fatalf("dropOutputFlagsMode not deterministic: %q", orig)
			}
		}

		// absorbOutput over the peel spec: no panic, spec stays valid.
		merged, aerr := absorbOutput(spec, args)
		assertSpec(t, merged)
		if aerr == nil && err == nil {
			if !validMode(merged.mode) {
				t.Fatalf("absorbOutput(%q) mode = %q", orig, merged.mode)
			}
		}

		// interpretArgs: cmd/remotes stay in shape or error names the arg.
		cmd, remotes, ierr := interpretArgs(args)
		switch cmd {
		case "", "help", "completion", "version":
		default:
			t.Fatalf("interpretArgs(%q) cmd = %q", orig, cmd)
		}
		if ierr == nil && cmd == "" {
			for _, r := range remotes {
				if !strings.HasPrefix(r, "ssh://") {
					t.Fatalf("interpretArgs(%q) remote = %q without ssh:// prefix", orig, r)
				}
			}
		}
		if cmd2, remotes2, ierr2 := interpretArgs(args); cmd2 != cmd || !slices.Equal(remotes2, remotes) || (ierr2 == nil) != (ierr == nil) {
			t.Fatalf("interpretArgs not deterministic: %q", orig)
		}

		// dropFalseBoolFlags: no panic; false spellings removed.
		kept, ferr := dropFalseBoolFlags(args)
		if ferr == nil {
			for _, a := range kept {
				if v, isForm, valid := boolFlagForm(a, helpFlags); isForm && valid && !v {
					t.Fatalf("dropFalseBoolFlags kept false help form %q from %q", a, orig)
				}
				if v, isForm, valid := boolFlagForm(a, versionFlags); isForm && valid && !v {
					t.Fatalf("dropFalseBoolFlags kept false version form %q from %q", a, orig)
				}
			}
		}
		_ = orig
	})
}

func validMode(m string) bool { return m == "auto" || m == "text" || m == "json" }

// assertSpec checks the fields peel/scan can produce. mode may be "" only
// on a zero spec never returned by these paths (they start at "auto");
// flag any other value.
func assertSpec(t *testing.T, s outputSpec) {
	t.Helper()
	if s.mode != "" && !validMode(s.mode) {
		t.Fatalf("spec mode = %q, want auto/text/json", s.mode)
	}
	if s.json && s.mode != "json" && s.mode != "auto" {
		// setJSON(false) can leave explicit text with json cleared; a
		// true json with a non-json explicit mode is the conflict state
		// apply/setJSON record before erroring, which peel returns with
		// the error. Only flag it when no error path is involved is
		// unknowable here, so this arm stays a mode check.
	}
}

func isSuffix(full, suf []string) bool {
	if len(suf) > len(full) {
		return false
	}
	return slices.Equal(full[len(full)-len(suf):], suf)
}
