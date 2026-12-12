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
	"strconv"
	"strings"
	"sync"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"
)

// LocaleEnvVars returns every environment variable the display locale
// is read from, in precedence order: LC_NUMERIC, LC_COLLATE and LC_TIME
// each win for their own category, then LC_ALL wins over LANG, as POSIX
// requires.
// Named here beside the reader, so --help, the README table and the
// near-miss check cannot drift from the names this code actually reads.
// A func, not a var: a mutable exported slice let any caller reorder or
// append to the precedence this package parses with.
func LocaleEnvVars() []string {
	return []string{"LC_NUMERIC", "LC_COLLATE", "LC_TIME", "LC_ALL", "LANG"}
}

// agentCollatorPool hands out collators built once per pool slot from the
// process locale. Collation is per comparison dear, so the locale is
// resolved once and shared.
//
// A *collate.Collator is NOT safe for concurrent use: CompareString writes
// into the two iterators the struct embeds (_iter), so two Summarize calls
// racing on one shared collator interleave those writes and compare against
// whichever input the other goroutine set last, scrambling the tie-break
// order (proven under -race: colltab.Iter.SetInputString racing itself via
// CompareNames). The collator is therefore pooled: each compare takes a
// collator out exclusively, compares, and returns it, so no two goroutines
// ever touch one collator's iterators at once. Pooling keeps the expensive
// table lookup in New amortized across comparisons while giving every
// goroutine its own scratch iterators.
var agentCollatorPool = sync.Pool{
	New: func() any { return collate.New(collateTagOnce()) },
}

var numericTagOnce = sync.OnceValue(func() language.Tag {
	return displayTagFromEnvLookup("LC_NUMERIC", os.Getenv)
})
var collateTagOnce = sync.OnceValue(func() language.Tag {
	return displayTagFromEnvLookup("LC_COLLATE", os.Getenv)
})
var timeTagOnce = sync.OnceValue(func() language.Tag {
	return displayTagFromEnvLookup("LC_TIME", os.Getenv)
})

// NumericTag is the locale the dashboard renders numbers in. POSIX gives
// LC_NUMERIC precedence over LC_ALL over LANG for this category alone, so
// LC_NUMERIC=de_DE with LANG=en_US renders decimals with a comma while
// names still collate as English.
func NumericTag() language.Tag { return numericTagOnce() }

// TimeTag is the locale the dashboard renders clock stamps in. POSIX gives
// LC_TIME precedence over LC_ALL over LANG for this category alone, so
// LC_TIME=ar_EG with LANG=en_US renders the header digits in Arabic-Indic
// forms while decimals stay Latin.
func TimeTag() language.Tag { return timeTagOnce() }

func displayTagFromEnvLookup(category string, getenv func(string) string) language.Tag {
	// Every category falls through LC_ALL, then LANG, as POSIX requires.
	envs := []string{"LC_ALL", "LANG"}
	if category != "" {
		envs = append([]string{category}, envs...)
	}
	for _, env := range envs {
		v := TrimASCIIWS(getenv(env))
		if v == "" {
			continue
		}
		// POSIX spellings: "en_US.UTF-8", "de_DE@euro", "C", "POSIX".
		v = strings.SplitN(v, ".", 2)[0]
		v = strings.SplitN(v, "@", 2)[0]
		v = strings.ReplaceAll(v, "_", "-")
		if v == "" {
			// A value that is nothing but a codeset or modifier
			// (".UTF-8", "@euro") names no language at this level:
			// fall through to the next variable rather than pinning
			// the category to the root, the same rule an empty
			// value follows.
			continue
		}
		// C and POSIX are valid values, not malformed ones: they pin
		// this category to the root and stop the fallthrough, so
		// LC_ALL=C over a de_DE LANG still reads as the root here.
		if strings.EqualFold(v, "C") || strings.EqualFold(v, "POSIX") {
			return language.Und
		}
		if tag, err := language.Parse(v); err == nil {
			return tag
		}
		// A malformed value names no language either, so it falls
		// through like an empty one: LC_NUMERIC=garbage over a
		// de_DE LANG reads de-DE numeric formatting, not the root.
		// Pinning here would silently drop every user whose shell
		// exports a value this parser rejects.
		continue
	}
	return language.Und
}

// CompareNames orders two display names as a reader of the display locale
// would: case and accents are secondary, so "Éclair" sits beside "eclair"
// instead of after every ASCII name, and "ß" collates with "ss" instead of
// after "z". It is the tie-break sortRates uses, where the byte order it
// replaced put every name outside ASCII behind "zebra", and the order the
// host strip prints driver keys in, for the same reason. Exported because
// the strip lives in ui, which renders names core collates.
func CompareNames(a, b string) int {
	c := agentCollatorPool.Get().(*collate.Collator)
	res := c.CompareString(a, b)
	agentCollatorPool.Put(c)
	if res != 0 {
		return res
	}
	return strings.Compare(a, b)
}

// FormatInt renders v as a plain integer in the numeric locale: the
// locale's digits, no grouping. It is the count a CLI help line or a
// validation error names beside the dashboard's own counts, so the
// operator reads one digit script across the help screen and the frame.
// Grouping stays off for the same reason the dashboard keeps it off: a
// bound is a value to type back. Root and English keep the strconv fast
// path; any other locale renders through x/text/number.
var numPrinterOnce = sync.OnceValue(func() *message.Printer {
	return message.NewPrinter(NumericTag())
})

// invariantFastTag reports whether tag's number patterns are the root
// ones the strconv fast paths produce: "." decimal, Latin digits, "%"
// after the digits. Base language alone does not settle it: en-150
// renders "1,5" and en-u-nu-arab renders Arabic-Indic digits, both
// with base "en", so the fast path is taken only for a tag whose
// rendered decimal, percent and zero all match the invariant
// spellings. Checked against the printer's own output, so a numbering
// system or region the pattern data adds later is never assumed
// invariant from its language alone.
func invariantFastTag(tag language.Tag) bool {
	if tag.IsRoot() {
		return true
	}
	p := message.NewPrinter(tag)
	if p.Sprintf("%v", number.Decimal(0, number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0))) != "0" {
		return false
	}
	if p.Sprintf("%v", number.Decimal(1.5, number.NoSeparator(), number.MinFractionDigits(1), number.MaxFractionDigits(1))) != "1.5" {
		return false
	}
	return p.Sprintf("%v", number.Percent(0.42, number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0))) == "42%"
}

func FormatInt(v int64) string {
	if invariantFastTagOnce() {
		return strconv.FormatInt(v, 10)
	}
	return numPrinterOnce().Sprintf("%v", number.Decimal(v,
		number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0)))
}

var invariantFastTagOnce = sync.OnceValue(func() bool {
	return invariantFastTag(NumericTag())
})

// InvariantNumericFast reports whether the numeric locale renders the
// invariant number spellings (see invariantFastTag). The ui package
// frame-budget fast path keys off it, so a region or numbering system
// whose patterns differ from the root (en-150, en-u-nu-arab) renders
// through x/text/number instead of the strconv path.
func InvariantNumericFast() bool { return invariantFastTagOnce() }

// FormatUint is FormatInt for an unsigned count (an audit-loss tally can
// exceed int64 in principle, and wrapping it to a negative display would
// misstate the loss). Same locale digits, no grouping.
func FormatUint(v uint64) string {
	if invariantFastTagOnce() {
		return strconv.FormatUint(v, 10)
	}
	return numPrinterOnce().Sprintf("%v", number.Decimal(v,
		number.NoSeparator(), number.MinFractionDigits(0), number.MaxFractionDigits(0)))
}
