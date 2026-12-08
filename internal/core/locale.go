// Locale detection for the one user-facing ordering this program makes:
// agent names tied on rate, which sortRates orders, and the header the
// dashboard draws them in. There is no catalog and no locale setting to
// switch: the locale is read once from the environment the operator already
// has, LC_ALL then LANG, falling back to the root collation.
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

// LocaleEnvVars are the environment variables the display locale is read
// from, in precedence order: LC_ALL wins over LANG, as POSIX requires.
// Named here beside the reader, so --help, the README table and the
// near-miss check cannot drift from the names this code actually reads.
var LocaleEnvVars = []string{"LC_ALL", "LANG"}

// agentCollator is built once, lazily, from the process locale. Collation
// is per comparison dear, so the built collator is shared; it is safe for
// concurrent use.
var agentCollator = sync.OnceValue(func() *collate.Collator {
	return collate.New(displayTag())
})

var displayTagOnce = sync.OnceValue(displayTagFromEnv)

// DisplayTag is the locale the dashboard orders names in: the operator's
// LANG (LC_ALL wins, as POSIX requires), matched against the root so an
// unknown language still collates by its script instead of failing.
func DisplayTag() language.Tag { return displayTagOnce() }

func displayTag() language.Tag { return DisplayTag() }

func displayTagFromEnv() language.Tag {
	for _, env := range LocaleEnvVars {
		v := strings.TrimSpace(os.Getenv(env))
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

// CompareNames orders two agent names as a reader of the display locale
// would: case and accents are secondary, so "Éclair" sits beside "eclair"
// instead of after every ASCII name, and "ß" collates with "ss" instead of
// after "z". It is the tie-break sortRates uses, where the byte order it
// replaced put every name outside ASCII behind "zebra".
func CompareNames(a, b string) int {
	if c := agentCollator().CompareString(a, b); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
