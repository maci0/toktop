package main

import (
	"flag"
	"slices"
)

// This file gives unknown-flag and unknown-word errors a "did you mean"
// suggestion, the way the environment pass already does for a mistyped
// TOKTOP_* name (nearestName, validate.go). An unknown flag is the most
// common spelling mistake at this CLI (`--demmo`, `--outpu json`) and the
// flag package's answer names nothing that would work; the help-hint tests
// pin that a name with no near neighbour stays bare, so the suggestion is
// offered only on a unique near match and never guesses between two.

// flagSuggestionNames are every flag spelling an unknown-flag error at the
// top level can be measured against: the top-level set plus the global
// output flags and the help/version spellings main peels before parsing.
// The subcommand sets are their own; flagSuggestion takes the set to use.
func flagSuggestionNames(fs *flag.FlagSet) []string {
	names := []string{"help", "version", "output", "json"}
	if fs != nil {
		fs.VisitAll(func(f *flag.Flag) {
			if !slices.Contains(names, f.Name) {
				names = append(names, f.Name)
			}
		})
	}
	slices.Sort(names)
	return names
}

// nearestNameWithin is nearestName with a caller-chosen distance budget.
// nearestName itself keeps its env-pass budget (2 edits, names of 8+
// characters); flag and command words are shorter, so a budget sized to
// the word is the same "one mistype" idea at their length: a single edit
// for a word of four or fewer characters, two for a longer one. A
// transposition counts as one edit (editDistance), so `--interval` typed
// `--itnerval` is distance 1. The unique-nearest rule is nearestName's:
// a word equally close to two candidates gets no suggestion.
func nearestNameWithin(name string, known []string, maxDist int) (string, bool) {
	if slices.Contains(known, name) {
		return "", false
	}
	best, bestDist, tied := -1, 0, false
	for i, k := range known {
		d := editDistance(name, k)
		if d > maxDist {
			continue
		}
		switch {
		case best < 0 || d < bestDist:
			best, bestDist, tied = i, d, false
		case d == bestDist:
			tied = true
		}
	}
	if best < 0 || tied {
		return "", false
	}
	return known[best], true
}

// suggestionBudget is the edit budget for a word of this length: one
// mistype. Four characters or fewer leave one edit; a longer word can
// carry two and still read as the same word.
func suggestionBudget(word string) int {
	if len([]rune(word)) <= 4 {
		return 1
	}
	return 2
}

// flagMisspellingHint appends " (did you mean --name?)". name is the bare
// flag name as written (dashes already stripped by the caller).
func flagMisspellingHint(name string, known []string) string {
	if name == "" {
		return ""
	}
	if want, ok := nearestNameWithin(name, known, suggestionBudget(name)); ok {
		return " (did you mean --" + want + "?)"
	}
	return ""
}

// wordSuggestion appends "did you mean X?" for a mistyped subcommand word,
// topic or shell.
// The suggestion is printed through reportedField at the call site when the
// word is operator-supplied; the candidate names are this program's own.
func wordSuggestion(word string, known []string) (string, bool) {
	return nearestNameWithin(word, known, suggestionBudget(word))
}

// flagSuggestion is flagMisspellingHint against a FlagSet's names.
func flagSuggestion(name string, fs *flag.FlagSet) string {
	return flagMisspellingHint(name, flagSuggestionNames(fs))
}
