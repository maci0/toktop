// Locale detection for the user-facing ordering and number formatting
// this program makes: agent names tied on rate, which sortRates orders,
// and the dashboard's decimals and percents, which internal/ui renders.
// There is no catalog and no locale setting to switch: the locale is
// read once from the environment the operator already has, following
// POSIX category precedence, falling back to the root collation.
//
// The detection is beside the ordering it serves, in core, because the
// sort lives here and the UI only renders its result. An unknown or
// malformed value is the root locale, never an error: a dashboard that
// refused to start over a LANG it could not parse would be worse than one
// that orders Éclair after zebra.

package core

import (
	"os"
	"strings"
	"sync"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// LocaleEnvVars returns every environment variable the display locale
// is read from, in precedence order: LC_NUMERIC and LC_COLLATE each win
// for their own category, then LC_ALL wins over LANG, as POSIX requires.
// Named here beside the reader, so --help, the README table and the
// near-miss check cannot drift from the names this code actually reads.
// A func, not a var: a mutable exported slice let any caller reorder or
// append to the precedence this package parses with.
func LocaleEnvVars() []string {
	return []string{"LC_NUMERIC", "LC_COLLATE", "LC_ALL", "LANG"}
}

// localeFallbackEnvVars is the chain every category falls through:
// LC_ALL, then LANG, as POSIX requires.
func localeFallbackEnvVars() []string { return []string{"LC_ALL", "LANG"} }

// agentCollator is built once, lazily, from the process locale. Collation
// is per comparison dear, so the built collator is shared; it is safe for
// concurrent use.
var agentCollator = sync.OnceValue(func() *collate.Collator {
	return collate.New(displayTag())
})

var numericTagOnce = sync.OnceValue(func() language.Tag {
	return displayTagFromEnvCategory("LC_NUMERIC")
})
var collateTagOnce = sync.OnceValue(func() language.Tag {
	return displayTagFromEnvCategory("LC_COLLATE")
})

// NumericTag is the locale the dashboard renders numbers in. POSIX gives
// LC_NUMERIC precedence over LC_ALL over LANG for this category alone, so
// LC_NUMERIC=de_DE with LANG=en_US renders decimals with a comma while
// names still collate as English.
func NumericTag() language.Tag { return numericTagOnce() }

func displayTag() language.Tag { return collateTagOnce() }

func displayTagFromEnvCategory(category string) language.Tag {
	return displayTagFromEnvLookup(category, os.Getenv)
}

func displayTagFromEnvLookup(category string, getenv func(string) string) language.Tag {
	envs := append([]string(nil), localeFallbackEnvVars()...)
	if category != "" {
		envs = append([]string{category}, envs...)
	}
	for _, env := range envs {
		v := strings.TrimSpace(getenv(env))
		if v == "" {
			continue
		}
		// POSIX spellings: "en_US.UTF-8", "de_DE@euro", "C", "POSIX".
		v = strings.SplitN(v, ".", 2)[0]
		v = strings.SplitN(v, "@", 2)[0]
		v = strings.ReplaceAll(v, "_", "-")
		if v == "" || strings.EqualFold(v, "C") || strings.EqualFold(v, "POSIX") {
			return language.Und
		}
		if tag, err := language.Parse(v); err == nil {
			return tag
		}
		return language.Und
	}
	return language.Und
}

// compareNames orders two agent names as a reader of the display locale
// would: case and accents are secondary, so "Éclair" sits beside "eclair"
// instead of after every ASCII name, and "ß" collates with "ss" instead of
// after "z". It is the tie-break sortRates uses, where the byte order it
// replaced put every name outside ASCII behind "zebra".
func compareNames(a, b string) int {
	if c := agentCollator().CompareString(a, b); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
