// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"math"
	"testing"
	"time"
)

func TestSatCoercions(t *testing.T) {
	if got := SatInt(2.7); got != 2 {
		t.Errorf("SatInt(2.7) = %d, want 2", got)
	}
	if got := SatUint(8192); got != 8192 {
		t.Errorf("SatUint(8192) = %d", got)
	}
	for _, v := range []float64{0, -5, math.NaN()} {
		if got := SatInt(v); got != 0 {
			t.Errorf("SatInt(%v) = %d, want 0", v, got)
		}
		if got := SatUint(v); got != 0 {
			t.Errorf("SatUint(%v) = %d, want 0", v, got)
		}
	}
	if SatInt(1e300) != math.MaxInt || SatUint(1e300) != math.MaxUint64 {
		t.Error("huge magnitudes must saturate, not wrap")
	}
}

func TestSatMilliRoundsVendorTemperatures(t *testing.T) {
	// 59.9 in binary is 59899.999... milli-degrees: truncating lands at
	// 59899, below the 60000 warn band the displayed "60°" implies.
	for _, tc := range []struct {
		deg  float64
		want int
	}{
		{59.9, 59900},
		{79.9999, 80000},
		{60.0, 60000},
		{65.0004, 65000},
		{0, 0},
		{-5, 0},
		{math.NaN(), 0},
	} {
		if got := SatMilli(tc.deg); got != tc.want {
			t.Errorf("SatMilli(%v) = %d, want %d", tc.deg, got, tc.want)
		}
	}
	if got := SatMilli(1e300); got != 0 {
		t.Errorf("SatMilli(1e300) = %d, want 0 (absurd magnitude is no reading)", got)
	}
	if got := SatMilli(201); got != 0 {
		t.Errorf("SatMilli(201C) = %d, want 0 past the plausible ceiling", got)
	}
}

func TestSatMilliCAndSatLoadBounds(t *testing.T) {
	for _, tc := range []struct {
		mc int
		ok bool
	}{
		{45000, true}, {0, true}, {-5000, true}, {MaxSaneMilliC, true},
		{MinSaneMilliC, true}, {MaxSaneMilliC + 1, false},
		{MinSaneMilliC - 1, false}, {math.MaxInt, false}, {math.MinInt, false},
	} {
		if got, ok := SatMilliC(tc.mc); ok != tc.ok || (ok && got != tc.mc) {
			t.Errorf("SatMilliC(%d) = %d,%v, want ok=%v", tc.mc, got, ok, tc.ok)
		}
	}
	for _, tc := range []struct{ in, want float64 }{
		{0, 0}, {3.5, 3.5}, {MaxSaneLoad, MaxSaneLoad}, {1e6, MaxSaneLoad},
		{1e300, MaxSaneLoad}, {-1, 0}, {math.NaN(), 0}, {math.Inf(1), 0},
	} {
		if got := SatLoad(tc.in); got != tc.want {
			t.Errorf("SatLoad(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestSatPctClampsToHundred(t *testing.T) {
	for _, tc := range []struct{ in, want float64 }{
		{0, 0}, {42.5, 42.5}, {100, 100}, {250, 100}, {1e300, 100},
		{-5, 0}, {math.NaN(), 0}, {math.Inf(1), 100},
	} {
		if got := SatPct(tc.in); got != tc.want {
			t.Errorf("SatPct(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestSatAddU64(t *testing.T) {
	tests := []struct {
		a, b, want uint64
	}{
		{0, 0, 0},
		{5, 7, 12},
		{math.MaxUint64, 0, math.MaxUint64},
		{math.MaxUint64, 1, math.MaxUint64}, // must saturate, not wrap to 0
		{0, math.MaxUint64, math.MaxUint64},
		{1 << 40, 1 << 40, 1 << 41},
	}
	for _, tc := range tests {
		if got := SatAddU64(tc.a, tc.b); got != tc.want {
			t.Errorf("SatAddU64(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestMulSatU64(t *testing.T) {
	tests := []struct {
		a, b, want uint64
	}{
		{0, 0, 0},
		{1, 0, 0}, // a zero factor yields zero rather than dividing by it
		{3, 4096, 12288},
		{1 << 20, 1 << 20, 1 << 40},
		{math.MaxUint64, 4096, math.MaxUint64}, // must saturate, not wrap small
		{^uint64(0) >> 10, 1 << 10, (^uint64(0) >> 10) << 10},
		{^uint64(0)>>10 + 1, 1 << 10, math.MaxUint64},
	}
	for _, tc := range tests {
		if got := MulSatU64(tc.a, tc.b); got != tc.want {
			t.Errorf("MulSatU64(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// TestUsedPct is the division both the SYS strip and the plain report render:
// a zero total is "no reading", not a division by zero, and the result is a
// plain percentage clamped to 0..100 (used>total saturates: a corrupt used>total must not render
// as "125%" beside a full bar, the same rule SatPct applies at the vendor
// boundary — see TestUsedPctClampsOverTotal).
func TestUsedPct(t *testing.T) {
	for _, tc := range []struct {
		used, total uint64
		want        float64
	}{
		{0, 0, 0},
		{5, 0, 0}, // no denominator: 0, never +Inf
		{0, 100, 0},
		{1, 4, 25},
		{3, 4, 75},
		{4, 4, 100},
		{5, 4, 100}, // over-full saturates at 100, clamps to 100 (SatPct rule d30376b added); a corrupt used>total must not render over 100%, like the MAX cases in TestUsedPctClampsOverTotal
		{1, 3, float64(1) / float64(3) * 100},
	} {
		if got := UsedPct(tc.used, tc.total); got != tc.want {
			t.Errorf("UsedPct(%d, %d) = %v, want %v", tc.used, tc.total, got, tc.want)
		}
	}
}

// Clamp01 is the fraction rule the sparkline and heat paths share: NaN and
// everything non-positive collapse to 0, anything above 1 to 1. Before the
// NaN guard a NaN factor indexed the 256-entry linearChannel table out of
// bounds (see TestFadeClampsFactorToUnitRange in internal/ui).
func TestClamp01(t *testing.T) {
	for _, tc := range []struct{ in, want float64 }{
		{math.NaN(), 0},
		{math.Inf(-1), 0},
		{-0.5, 0},
		{0, 0},
		{0.25, 0.25},
		{1, 1},
		{1.5, 1},
		{math.Inf(1), 1},
	} {
		if got := Clamp01(tc.in); got != tc.want {
			t.Errorf("Clamp01(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// ClampFloat is the demo's bounded-jitter helper and deliberately imposes
// no NaN rule (its doc says so): min/max propagate the other operand, so a
// NaN input survives as NaN for the caller that fed simulated values to
// decide. Pinning that here keeps a future "helpful" NaN-to-zero edit from
// silently changing the demo's contract.
func TestClampFloat(t *testing.T) {
	for _, tc := range []struct{ in, lo, hi, want float64 }{
		{-1, 0, 10, 0},
		{0, 0, 10, 0},
		{5, 0, 10, 5},
		{10, 0, 10, 10},
		{11, 0, 10, 10},
		{50, 20, 95, 50},
		{1, 20, 95, 20},
		{100, 20, 95, 95},
		{math.Inf(1), 0, 10, 10},
		{math.Inf(-1), 0, 10, 0},
	} {
		if got := ClampFloat(tc.in, tc.lo, tc.hi); got != tc.want {
			t.Errorf("ClampFloat(%v, %v, %v) = %v, want %v", tc.in, tc.lo, tc.hi, got, tc.want)
		}
	}
	if got := ClampFloat(math.NaN(), 0, 10); !math.IsNaN(got) {
		t.Errorf("ClampFloat(NaN, 0, 10) = %v, want NaN (no NaN rule by design)", got)
	}
}

// ClampPct bounds a derived CPU percentage in core itself; the procs
// package tests its own call site, but the NaN/negative collapse and the
// 100-core ceiling belong to this helper's contract.
func TestClampPct(t *testing.T) {
	for _, tc := range []struct{ in, want float64 }{
		{math.NaN(), 0},
		{math.Inf(-1), 0},
		{-1, 0},
		{0, 0},
		{55.5, 55.5},
		{100 * 1024, 100 * 1024},
		{100*1024 + 1, 100 * 1024},
		{math.Inf(1), 100 * 1024},
		{1e300, 100 * 1024},
	} {
		if got := ClampPct(tc.in); got != tc.want {
			t.Errorf("ClampPct(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestContainsAny(t *testing.T) {
	if !ContainsAny("vllm:requests_running", "running", "waiting") {
		t.Error("matching substring not found")
	}
	if ContainsAny("ollama:model_loaded", "running", "waiting") {
		t.Error("absent substrings reported as found")
	}
	if ContainsAny("anything") {
		t.Error("no substrings must not match")
	}
}

func TestSatAddPos(t *testing.T) {
	tests := []struct {
		a, b, want int64
	}{
		{0, 0, 0},
		{5, 7, 12},
		{-1, 5, 5}, // a negative leg is not a count
		{5, -1, 5},
		{math.MaxInt64, 0, math.MaxInt64},
		{math.MaxInt64, 1, math.MaxInt64}, // must saturate, not wrap negative
		{1 << 40, 1 << 40, 1 << 41},
	}
	for _, tc := range tests {
		if got := satAddPos(tc.a, tc.b); got != tc.want {
			t.Errorf("satAddPos(%d, %d) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

// ClampEventTokens has a boundary table; ClampEventSpan divides by its result
// as a rate denominator, so the drop rule (zero, not the nearest bound) is
// what keeps a sender's bogus duration from reading as a plausible rate.
func TestClampEventSpanDropsRatherThanPullsBack(t *testing.T) {
	tests := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{"zero", 0, 0},
		{"in range", time.Second, time.Second},
		{"at the bound", MaxEventSpan, MaxEventSpan},
		{"one past the bound", MaxEventSpan + time.Nanosecond, 0},
		{"negative", -time.Nanosecond, 0},
		{"max duration", time.Duration(math.MaxInt64), 0},
	}
	for _, tc := range tests {
		if got := ClampEventSpan(tc.in); got != tc.want {
			t.Errorf("ClampEventSpan(%s) = %s, want %s", tc.name, got, tc.want)
		}
	}
}

// The vendor constants are the spelling of GPUDevice.Vendor, and that string
// reaches the --json report, the --plain report and the keys of
// SysSample.Drivers. Renaming one is a change an upgrading reader can observe,
// so the values are pinned here rather than only at the parser that writes
// them, and the set is pinned closed so a new vendor cannot appear in a parser
// without a rank and a renderer to go with it.
func TestVendorConstantsAreThePinnedSet(t *testing.T) {
	want := map[string]string{
		VendorNvidia: "nvidia",
		VendorAMD:    "amd",
		VendorIntel:  "intel",
		VendorApple:  "apple",
	}
	got := []string{VendorNvidia, VendorAMD, VendorIntel, VendorApple}
	if len(got) != len(want) {
		t.Fatalf("%d vendor constants, want the %d pinned values", len(got), len(want))
	}
	for _, v := range got {
		if pinned, ok := want[v]; !ok {
			t.Errorf("vendor %q is not one of the pinned vendors", v)
		} else if pinned != v {
			t.Errorf("vendor constant %q, want the published spelling %q", v, pinned)
		}
	}
}

func TestUsedPctClampsOverTotal(t *testing.T) {
	for _, tc := range []struct{ used, total, want uint64 }{
		{0, 100, 0},
		{50, 100, 50},
		{100, 100, 100},
		{250, 100, 100},
		{math.MaxUint64, 1, 100},
		{5, 0, 0},
	} {
		if got := UsedPct(tc.used, tc.total); got != float64(tc.want) {
			t.Errorf("UsedPct(%d, %d) = %v, want %v", tc.used, tc.total, got, tc.want)
		}
	}
}

func TestSatPowerBoundsVendorReadings(t *testing.T) {
	for _, tc := range []struct{ in, want float64 }{
		{0, 0}, {310, 310}, {MaxSanePowerW, MaxSanePowerW},
		{1e6, MaxSanePowerW}, {1e300, MaxSanePowerW},
		{-5, 0}, {math.NaN(), 0}, {math.Inf(1), 0}, {math.Inf(-1), 0},
	} {
		if got := SatPower(tc.in); got != tc.want {
			t.Errorf("SatPower(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// SatTokPS and SatTTFTms are the vendor-boundary clamps for engine
// throughput and TTFT means with no documented range: a finite 1e300 gauge
// saturates at the ceiling (so it never reaches the renderings or the
// JSON report unbounded), while NaN/negative/+Inf collapse to no reading.
// The provider classify tests pin the saturation through classify; this
// pins the helpers' own contract at the exact ceiling, one past it, and
// the non-finite collapses, so a change to a ceiling constant or a dropped
// IsInf guard fails here even if a call site masks it.
func TestSatTokPSAndSatTTFTmsBounds(t *testing.T) {
	for _, tc := range []struct{ in, want float64 }{
		{0, 0}, {42.5, 42.5}, {MaxSaneTokPS, MaxSaneTokPS},
		{MaxSaneTokPS + 1, MaxSaneTokPS}, {1e300, MaxSaneTokPS},
		{-5, 0}, {math.NaN(), 0}, {math.Inf(1), 0}, {math.Inf(-1), 0},
	} {
		if got := SatTokPS(tc.in); got != tc.want {
			t.Errorf("SatTokPS(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct{ in, want float64 }{
		{0, 0}, {250, 250}, {MaxSaneTTFTms, MaxSaneTTFTms},
		{MaxSaneTTFTms + 1, MaxSaneTTFTms}, {1e300, MaxSaneTTFTms},
		{-5, 0}, {math.NaN(), 0}, {math.Inf(1), 0}, {math.Inf(-1), 0},
	} {
		if got := SatTTFTms(tc.in); got != tc.want {
			t.Errorf("SatTTFTms(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
