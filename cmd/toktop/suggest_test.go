package main

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

// A mistyped flag is the commonest spelling mistake at this CLI, and the
// flag package's answer names nothing that would work. These pin the
// suggestion on the paths a reader reaches: the top-level parse (text and
// JSON envelope), the subcommand parses, and the hand-rolled words
// (subcommand, help topic, shell, schema command). A name with no unique
// near neighbour stays bare: --bogus is nobody's mistype.
func TestUnknownFlagSuggestsNearest(t *testing.T) {
	cases := []struct {
		name string
		run  func(t *testing.T) (code int, stderr string)
		want string
		not  string
	}{
		{
			name: "top-level text",
			run: func(t *testing.T) (int, string) {
				var code int
				got := captureStderr(t, func() { code = runMainArgs(t, []string{"-o", "text", "--demmo", "--once"}) })
				return code, got
			},
			want: "did you mean --demo?",
		},
		{
			name: "top-level json",
			run: func(t *testing.T) (int, string) {
				var code int
				got := captureStderr(t, func() { code = runMainArgs(t, []string{"-o", "json", "--outpu", "json", "--once"}) })
				return code, got
			},
			want: "did you mean --output?",
		},
		{
			name: "update",
			run: func(t *testing.T) (int, string) {
				var code int
				got := captureStderr(t, func() { code = runUpdate(context.Background(), io.Discard, []string{"--chek"}) })
				return code, got
			},
			want: "did you mean --check?",
		},
		{
			name: "completion shell",
			run: func(t *testing.T) (int, string) {
				var code int
				got := captureStderr(t, func() { code = runCompletion(io.Discard, []string{"bas"}) })
				return code, got
			},
			want: `did you mean "bash"?`,
		},
		{
			// The flag package spells the name "-hel"; the suggestion
			// must measure the bare name, or a one-edit typo of a short
			// flag reads as two edits and gets nothing.
			name: "short typo top-level",
			run: func(t *testing.T) (int, string) {
				var code int
				got := captureStderr(t, func() { code = runMainArgs(t, []string{"--hel"}) })
				return code, got
			},
			want: "did you mean --help?",
		},
		{
			name: "no near neighbour stays bare",
			run: func(t *testing.T) (int, string) {
				var code int
				got := captureStderr(t, func() { code = runMainArgs(t, []string{"--bogus"}) })
				return code, got
			},
			not: "did you mean",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, got := tc.run(t)
			if code != 2 {
				t.Fatalf("code = %d, want 2 (stderr %q)", code, got)
			}
			if tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("stderr = %q, want %q", got, tc.want)
			}
			if tc.not != "" && strings.Contains(got, tc.not) {
				t.Fatalf("stderr = %q, must not contain %q", got, tc.not)
			}
		})
	}
}

// runMainArgs runs the top-level dispatch the way main does, over args
// without the program name. Tests in this package that drive runMain
// re-point os.Args; this keeps the suggestion cases on the same path
// without each one restating that.
func runMainArgs(t *testing.T, args []string) int {
	t.Helper()
	old := os.Args
	t.Cleanup(func() { os.Args = old })
	os.Args = append([]string{"toktop"}, args...)
	return runMain()
}

func TestMistypedSubcommandAndTopicSuggest(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"subcommand word", []string{"snapsho"}, "did you mean toktop snapshot?"},
		{"help topic", []string{"help", "updte"}, `did you mean \"update\"?`},
		{"schema command", []string{"schema", "snapsho"}, "did you mean 'toktop schema snapshot'?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var code int
			got := captureStderr(t, func() { code = runMainArgs(t, tc.args) })
			if code != 2 {
				t.Fatalf("code = %d, want 2 (stderr %q)", code, got)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("stderr = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHelpUsageListsEveryTopic(t *testing.T) {
	var buf strings.Builder
	if err := usage(&buf); err != nil {
		t.Fatal(err)
	}
	want := "help [update|version|completion|schema|snapshot|dashboard|help]"
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("usage() help line missing %q", want)
	}
}

func TestFlagSuggestionBudgetAndTie(t *testing.T) {
	// Distance 2 on a long word still reads as one mistype; a tie gets
	// nothing, the same rule nearestName applies to env names.
	if got := flagMisspellingHint("demmo", []string{"demo"}); got != " (did you mean --demo?)" {
		t.Fatalf("hint = %q", got)
	}
	if got := flagMisspellingHint("abx", []string{"abc", "abd"}); got != "" {
		t.Fatalf("tied hint = %q, want none", got)
	}
	if got := flagMisspellingHint("bogus", []string{"demo", "once"}); got != "" {
		t.Fatalf("far hint = %q, want none", got)
	}
}
