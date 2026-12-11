// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CanonicalPort renders a URL port spelling in its one numeric form,
// dropping leading zeros: "080" and "80" name one port, and an identity
// key (an endpoint, an origin) that kept the spelling held one engine
// apart from itself. A port that is not a plain decimal number, or that
// overflows an int, is returned unchanged: identity folds must not
// invent a port a producer never wrote, and a caller that validates
// ports rejects those spellings on its own path. Empty stays empty, so
// the caller's default-port rule still applies.
func CanonicalPort(port string) string {
	if port == "" {
		return port
	}
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return port
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil {
		return port
	}
	return strconv.Itoa(n)
}

// ContainsAny reports whether s contains any of subs. The engine and host
// parsers match the same field-name vocabulary, so the helper lives here
// rather than once per package.
func ContainsAny(s string, subs ...string) bool {
	return slices.ContainsFunc(subs, func(sub string) bool { return strings.Contains(s, sub) })
}

// SatInt coerces a float a vendor reported into an int, saturating at the
// type's bounds. NaN and non-positive values collapse to zero: every counter
// these parsers read is a magnitude, and an absent or negative one is not a
// measurement.
func SatInt(v float64) int {
	if !(v > 0) { // also catches NaN: every comparison with it is false
		return 0
	}
	if v >= math.MaxInt {
		return math.MaxInt
	}
	return int(v)
}

// maxSaneMilliC is the largest plausible silicon temperature in
// milli-degrees: no chip runs past 200°C, and a sensor file or vendor
// feed reporting 1e300 (or a milli-degree count near MaxInt) has no
// measurement to report. MilliC is an int with the 0-means-absent
// sentinel every renderer checks, so an absurd magnitude must not
// saturate to MaxInt and render as a crit-band 9223372036854776°.
// minSaneMilliC is the matching floor: hwmon legitimately reports
// sub-zero ambient (a cold-start sensor can read -5°C), but -273.15°C
// is absolute zero and anything below it is junk, not a measurement.
const (
	maxSaneMilliC = 200_000
	minSaneMilliC = -100_000
)

// SatMilliC bounds a milli-degree count a sensor already reported in
// milli-degrees into [minSaneMilliC, maxSaneMilliC], reporting false
// outside it so the caller drops the reading rather than rendering a
// spoofed extreme. The integer hwmon path needs this where SatMilli
// does not: it parses the stored unit directly, so MaxInt milliC
// would otherwise reach fmtTempC as a 16-digit temperature.
func SatMilliC(mc int) (int, bool) {
	if mc < minSaneMilliC || mc > maxSaneMilliC {
		return 0, false
	}
	return mc, true
}

// SatMilli rounds a vendor temperature in degrees to milli-degrees, the
// unit GPUDevice.MilliC and TempReading.MilliC store. Plain SatInt would
// truncate: 59.9C arrives as 59899.999... in binary and lands at 59899,
// and 79.9999C at 79999, so a reading the display rounds to 60° (or 80°)
// still classifies below the warn (or crit) band drawn beside it. Rounding
// to the nearest milli-degree makes the stored value match what both the
// band and fmtTempC read. Non-positive and NaN collapse to zero, SatInt's
// rule. A magnitude past maxSaneMilliC likewise collapses to zero: it is
// not absent, but no rendering of it is usable, and zero is the absent
// sentinel every renderer already drops.
func SatMilli(deg float64) int {
	if !(deg > 0) || math.IsInf(deg, 0) {
		return 0
	}
	mc := SatInt(math.Round(deg * 1000))
	if mc > maxSaneMilliC {
		return 0
	}
	if out, ok := SatMilliC(mc); ok {
		return out
	}
	return 0
}

// maxSaneLoad is the largest plausible load average: a runnable-queue
// average on any real host stays within a few times its core count, and
// 1e5 leaves generous headroom over a thousand-core box while still
// bounding a corrupt /proc/loadavg field. Load1/5/15 carry no documented
// range, so finite() alone admits 1e300; that value then reaches fmtDec
// as a ~300-digit string and the JSON report verbatim, the same
// unbounded rendering SatPower bounds for watts.
const maxSaneLoad = 100_000

// SatLoad clamps a load average into [0, maxSaneLoad], collapsing NaN,
// negatives and +Inf to zero the way SatPower does.
func SatLoad(v float64) float64 {
	if !(v > 0) || math.IsInf(v, 0) {
		return 0
	}
	return min(v, maxSaneLoad)
}

// SatPct clamps a percentage a vendor publishes into 0..100. The fields it
// feeds are documented 0..100 (UtilPct, KVPct), and flexF/posFinite only
// drop non-positive and non-finite values: a rocm-smi or nvidia-smi util
// spike of 250, or a cache gauge of 1e300, would otherwise render as
// "250%" beside a bar clamped to full. NaN collapses to zero the way
// clamp01 does elsewhere.
func SatPct(v float64) float64 {
	if !(v > 0) {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

// SatUint is SatInt for the unsigned counts engines and vendor tools publish
// as floats (ctx_size, VRAM sizes); same rationale.
func SatUint(v float64) uint64 {
	if !(v > 0) {
		return 0
	}
	if v >= float64(math.MaxUint64) {
		return math.MaxUint64
	}
	return uint64(v)
}

// SatAddU64 adds two counts saturating at MaxUint64: the rule every counter
// sum in the tree follows, because a wrapped sum reads as no CPU used at all,
// a small allocation, or a plausible-looking byte count a remote host never
// measured. Agent token totals saturate at MaxInt64 (satAddPos) and agentusage
// saturates at its own token ceiling, so those carry their own helpers.
func SatAddU64(a, b uint64) uint64 {
	if b > math.MaxUint64-a {
		return math.MaxUint64
	}
	return a + b
}

// MulSatU64 multiplies two counts saturating at MaxUint64, and reads a zero
// factor as zero. Every byte count the tree derives from a page count or a
// KiB column is a product of that, and the remote vitals path feeds this
// parser text from another host: a wrapped product reads as a few kilobytes
// where the host measured an absurd amount.
func MulSatU64(a, b uint64) uint64 {
	if b == 0 {
		return 0
	}
	if a > math.MaxUint64/b {
		return math.MaxUint64
	}
	return a * b
}

// satAddPos adds two non-negative counts, saturating at MaxInt64. Agent token
// totals accumulate one event per retained sample from several producers,
// some of which report whatever their transcript file happened to hold, so
// the sum must not wrap to a negative total.
func satAddPos(a, b int64) int64 {
	if a < 0 {
		a = 0
	}
	if b < 0 {
		b = 0
	}
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// UsedPct returns used as a percentage of total, 0 when total is 0. Both
// the SYS strip and the plain report compute this division, each guarding
// total against zero in a different place; one helper keeps the rounding
// (a plain float division, truncated only by the caller's formatting) and
// the zero-total rule in one place.
//
// The result is clamped to 0..100: a corrupt used > total (a saturating
// byte conversion, a wrapped vendor count) must not render as "250%" beside
// a full bar, the same rule SatPct applies at the vendor boundary.
func UsedPct(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return SatPct(float64(used) / float64(total) * 100)
}

// SatAddSpan sums two model-time spans saturating at MaxEventSpan rather
// than wrapping. agentusage accumulates spans the same way; core.Summarize
// sums event spans with a plain + which wraps negative on large inputs and
// then disables the span-based rate. One ceiling, because the event
// boundary already caps a single span at MaxEventSpan.
func SatAddSpan(a, b time.Duration) time.Duration {
	if a <= 0 || b <= 0 {
		return min(max(a, b, 0), MaxEventSpan)
	}
	if a > MaxEventSpan-b {
		return MaxEventSpan
	}
	// Both legs positive and in range: the plain sum cannot wrap.
	return a + b
}

// Clamp01 bounds v to [0, 1], collapsing NaN and negatives to zero: a
// vendor-reported or derived fraction that is not positive is not a
// measurement, so the rendering that asked for it shows nothing rather than
// a negative bar. One helper because three packages clamp fractions the
// same way and a missing NaN guard in one of them showed a bar where the
// others showed nothing.
func Clamp01(v float64) float64 {
	if !(v > 0) { // also catches NaN: every comparison with it is false
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ClampFloat bounds v to [lo, hi]. Unlike Clamp01 it imposes no NaN rule:
// min/max propagate the other operand past a NaN, so callers feeding it
// simulated or already-validated values keep their own reading of one.
func ClampFloat(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

// clampPctMax is the ceiling on a derived CPU percentage. Many-core boxes
// legitimately exceed 100% of one core, so the cap is far above it; it exists
// to bound a runaway multiplier, not to describe a real load.
const clampPctMax = 100 * 1024

// ClampPct bounds a derived CPU percentage. Counter resets must not read as
// negative load, and a runaway multiplier must stay bounded; many-core boxes
// legitimately exceed 100% of one core.
func ClampPct(v float64) float64 {
	if !(v > 0) { // also catches NaN: every comparison with it is false
		return 0
	}
	return min(v, clampPctMax)
}

// MaxSanePowerW is the largest plausible GPU board power, in watts: no
// shipping accelerator draws more than a few kilowatts, and a vendor parser
// that yields 1e300 has no measurement to report. PowerW is a float64 with
// no documented range (unlike UtilPct's 0..100), so flexF/posFinite admit
// any finite positive value; that value then reaches fmtDec, whose 'f'
// rendering of 1e300 is a ~300-digit string, and the JSON report verbatim.
const MaxSanePowerW = 100_000

// SatPower clamps a vendor power reading into [0, MaxSanePowerW], collapsing
// NaN, negatives and +Inf to zero the way posFinite does, so a corrupt or
// absent reading stays absent rather than saturating to a plausible board
// draw the hardware never reported.
func SatPower(v float64) float64 {
	if !(v > 0) || math.IsInf(v, 0) {
		return 0
	}
	return min(v, MaxSanePowerW)
}

// MaxSaneTokPS is the largest plausible engine throughput, in tokens per
// second: no local engine generates more than a few hundred thousand tok/s
// even in aggregate, and a metrics gauge of 1e300 has no measurement to
// report. DirectOutPS carries no documented range, so finite() alone admits
// any finite positive value; that value then reaches fmtRate and the JSON
// report verbatim, the same unbounded rendering SatPower bounds for PowerW.
// The ceiling is generous headroom over any real fleet aggregate, not a
// description of one engine.
const MaxSaneTokPS = 100_000_000

// SatTokPS clamps an engine-reported throughput gauge into
// [0, MaxSaneTokPS], collapsing NaN, negatives and +Inf to zero the way
// SatPower does, so a corrupt reading reads as no throughput rather than a
// rate no counter could have produced.
func SatTokPS(v float64) float64 {
	if !(v > 0) || math.IsInf(v, 0) {
		return 0
	}
	return min(v, MaxSaneTokPS)
}

// MaxSaneTTFTms is the largest plausible time-to-first-token, in
// milliseconds: a queue-backed engine can legitimately wait minutes for a
// first token, but no request waits a day, and a mean computed as 1e300 has
// no measurement to report. TTFTms carries no documented range, so finite()
// alone admits it; that value then reaches fmtMs and the JSON report
// verbatim.
const MaxSaneTTFTms = 24 * 60 * 60 * 1000 // one day

// MaxSaneCtxMax is the largest plausible context window an engine can
// report, in tokens: the largest deployed windows are a few million, so a
// reported length past this, up to the int64 a listing field can carry,
// is a junk or hostile count, not a model. CtxMax renders verbatim in the
// dashboard and the --json report, so the unbounded int64 decode bound the
// listing paths had would let one engine claim a 2^63-token window as
// fact. The ceiling is an order of magnitude over any shipped window, so
// no real model collapses.
const MaxSaneCtxMax = 100_000_000

// SatCtxMax bounds an engine-reported context length into
// [0, MaxSaneCtxMax], collapsing a past-ceiling count to zero (the absent
// sentinel every renderer already drops) rather than clamping it to a
// plausible-but-invented window, the way SatPower treats a corrupt gauge.
func SatCtxMax(n uint64) uint64 {
	if n > MaxSaneCtxMax {
		return 0
	}
	return n
}

// SatTTFTms clamps an engine-reported TTFT mean into [0, MaxSaneTTFTms],
// collapsing NaN, negatives and +Inf to zero the way SatPower does.
func SatTTFTms(v float64) float64 {
	if !(v > 0) || math.IsInf(v, 0) {
		return 0
	}
	return min(v, MaxSaneTTFTms)
}
