// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package provider

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// FuzzFastFloat pins fastFloat to strconv.ParseFloat bit-for-bit. The
// exposition value is whatever an unauthenticated engine serves on /metrics,
// and fastFloat is a hand-rolled decimal parser (integer mantissa, single
// multiply by a power of ten) standing in for ParseFloat on the common
// shapes. A mantissa/frac-digit miscount or a pow10 slip on one shape would
// silently store a wrong counter that every later rate derives from — a
// correctness bug an indirect parseProm fuzz cannot see, because it asserts
// only finiteness. Where fastFloat delegates to ParseFloat (>18 digits,
// exponent past ±22, trailing junk) the oracle is trivially equal; the
// fast path's own shapes are the ones this target exists to check, so the
// seeds spell those shapes out. The only accepted divergence is the
// documented one: fastFloat reports ErrSyntax where ParseFloat still
// returns a value with a range error for an overflow literal, and splitMetric
// rejects either way.
func FuzzFastFloat(f *testing.F) {
	for _, seed := range []string{
		"0", "1", "-1", "+1", "1.5", "-1.5", "0.1", "0.30000000000000004",
		"7.1", "1e2", "1.5e2", "2.5e-1", "1E+22", "1e-22", "1e23", "1e-23",
		"123456789012345678", "999999999999999999", "9007199254740993",
		"12345678901234567.5", "0.5", "5.", ".5", "1e308", "1e309",
		"5e-324", "1e-320", "0e999", "1e9999", "1e-9999", "1_000",
		"0x1p4", "NaN", "+Inf", "-Inf", "inf", "1e", "1e+", "+", "-",
		"1..5", "1e2.5", "12a3", "", " ", " 1", "1 ", "1,5",
		"1234567890123456789", "0.123456789012345678", "1e10000",
		"-0", "-0.0", "0e-9999", "999999999999999999999999999999",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 64 {
			t.Skip()
		}
		got, gerr := fastFloat(s)
		want, werr := strconv.ParseFloat(s, 64)
		if gerr != nil {
			// Delegated shapes keep ParseFloat's verdict verbatim, and the
			// fast path itself only errors on an empty digit run, which
			// ParseFloat also refuses. A fastFloat-only refusal of a value
			// ParseFloat accepts is the bug this target exists to catch.
			if werr == nil {
				t.Fatalf("fastFloat(%q) refused a value ParseFloat accepts: %v", s, gerr)
			}
			return
		}
		if werr != nil && math.IsInf(want, 0) {
			// Overflow literal: ParseFloat returns ±Inf with ErrRange;
			// fastFloat delegates there too, so this is only reachable if
			// the fast path produced a finite value for an infinite one.
			t.Fatalf("fastFloat(%q) = %v, ParseFloat overflows to %v", s, got, want)
		}
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("fastFloat(%q) = %v (bits %x), ParseFloat = %v (bits %x)",
				s, got, math.Float64bits(got), want, math.Float64bits(want))
		}
	})
}

// FuzzSplitMetric drives splitMetric/metricSeparator, the label-aware
// separator scan over one exposition line, against a byte-at-a-time oracle
// written from the format rather than the production memchr hops: quotes
// open only inside a label block, a backslash inside quotes escapes the
// next byte whole, and the separator is the first blank outside both. A
// wrong separator reads a label value as the sample value (or the sample
// value as a label), which mislabels a counter silently — the exact failure
// class the production comment's "74% of parseProm's CPU" rewrite risked,
// and one FuzzParsePromClassify cannot see because its assertions stop at
// finiteness. The oracle shares only fastFloat, so value parsing cannot
// hide a separator bug behind a number bug, and vice versa.
func FuzzSplitMetric(f *testing.F) {
	for _, seed := range []string{
		`a:b_c{label="x,y z"} 1.5e2`,
		`a:b_c{label="x,y z"} 1.5e2 1700000000000`,
		`a:b_c{label="x\"} y",path="z\\"} 1.5e2 1700000000000`,
		"a:b_c\t1.5e2\t1700000000000",
		"a:b_c{} \t 1.5e2 \t 1700000000000",
		`m{label="unfinished 150`,
		`m{label="a\"b"} 7`,
		`m{label="a\\"} 7`,
		`m{label="a\\\"b"} 7`,
		`m{label="} "} 7`,
		`m{label="{"} 7`,
		`m"x" 7`,
		`m} 7`,
		`m{label="x"}7`,
		`m{label="x"}{other="y"} 7`,
		`m{label="\"} 7`,
		`m{label="\\"} 7`,
		`m{} 7`,
		`m{ } 7`,
		`m{a="\\x"} 7 extra}`,
		"",
		"garbage",
		"m ",
		"m NaN",
		"m +Inf",
		"m 1_000",
		"{x} 7",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if len(line) > 512 {
			t.Skip()
		}
		name, val, ok := splitMetric(line)
		wantName, wantVal, wantOK := splitMetricOracle(line)
		if ok != wantOK {
			t.Fatalf("splitMetric(%q) ok = %v (name %q val %v), oracle %v (name %q val %v)",
				line, ok, name, val, wantOK, wantName, wantVal)
		}
		if !ok {
			return
		}
		if name != wantName || math.Float64bits(val) != math.Float64bits(wantVal) {
			t.Fatalf("splitMetric(%q) = %q, %v; oracle %q, %v", line, name, val, wantName, wantVal)
		}
		if !finite(val) {
			t.Fatalf("splitMetric(%q) accepted non-finite val %v", line, val)
		}
		// An empty name is reachable only when the line opened with a label
		// block ("{x} 7"): splitMetric rejects an empty pre-separator name,
		// then cuts at '{' and returns "". parseProm stores it under "" and
		// classify's classifiable filter drops it, so the empty family is
		// inert there — but it must be the name before the '{' or nothing.
		if againName, againVal, againOK := splitMetric(line); againOK != ok || againName != name || math.Float64bits(againVal) != math.Float64bits(val) {
			t.Fatalf("splitMetric(%q) is not deterministic", line)
		}
		// The separator the production scan found must be a blank outside
		// labels and quotes, and the name must be the text before it with
		// any label block cut off — the two halves of the contract the
		// oracle above already pins, asserted directly so a failure names
		// which half broke.
		sp := metricSeparator(line)
		if wantOK {
			if sp < 0 || sp >= len(line) || (line[sp] != ' ' && line[sp] != '\t') {
				t.Fatalf("metricSeparator(%q) = %d, not a blank", line, sp)
			}
			if cut := strings.IndexByte(line[:sp], '{'); cut >= 0 && line[:cut] != name {
				t.Fatalf("splitMetric(%q) name %q, want %q before the label block", line, name, line[:cut])
			}
		}
	})
}

// splitMetricOracle re-derives splitMetric's answer one byte at a time from
// the exposition format: outside a label block, '{' opens one and a blank
// separates; inside, '"' opens a quoted value where '\\' escapes the next
// byte whole, and '}' closes the block. It then cuts the same first value
// run splitMetric cuts and parses it with fastFloat, rejecting non-finite
// values exactly as the production path does.
func splitMetricOracle(line string) (string, float64, bool) {
	sp := -1
	inLabels, inQuotes, escaped := false, false, false
	for i := 0; i < len(line) && sp < 0; i++ {
		c := line[i]
		switch {
		case inQuotes:
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inQuotes = false
			}
		case inLabels:
			switch c {
			case '"':
				inQuotes = true
			case '}':
				inLabels = false
			}
		default:
			switch c {
			case '{':
				inLabels = true
			case ' ', '\t':
				sp = i
			}
		}
	}
	if sp < 0 {
		return "", 0, false
	}
	name := line[:sp]
	rest := strings.TrimLeft(line[sp:], " \t")
	val := rest
	if i := strings.IndexAny(val, " \t"); i >= 0 {
		val = val[:i]
	}
	if val == "" {
		return "", 0, false
	}
	v, err := fastFloat(val)
	if err != nil || name == "" || !finite(v) {
		return "", 0, false
	}
	if i := strings.IndexByte(name, '{'); i >= 0 {
		name = name[:i]
	}
	return name, v, true
}
