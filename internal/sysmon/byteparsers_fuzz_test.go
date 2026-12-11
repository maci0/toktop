//go:build linux

package sysmon

import (
	"math"
	"strings"
	"testing"
)

// FuzzParseLoadavgBytesEquivalence drives the byte-form loadavg and
// uptime readers (parseLoadavgBytes, parseUptimeBytes) over arbitrary
// /proc bytes, and holds each to the string form the remote vitals
// path uses (ParseLoadavg, ParseUptimeSecs). The two spellings of the
// same file are separate code selected only by where the bytes were
// read -- local /proc/loadavg and /proc/uptime take the byte path, a
// peer's dump takes the string path -- so a drift between them would
// report one host under two different numbers depending on how it was
// reached. Non-finite and negative readings must collapse to zero on
// both paths, and the uptime must never go negative.
func FuzzParseLoadavgBytesEquivalence(f *testing.F) {
	for _, seed := range []string{
		"1.5 0.7 0.3 3/5123 4242\n",
		"183729.42 17931.13",
		"nan +Inf -1",
		"1e999 1_000 0x1p-2",
		"18446744073709551615 0.0000000000000000000001 1.7976931348623157e308",
		"",
		"   \t\r\n  ",
		"\xff\xfe 1.0",
		"1.0\x001.0 2.0",
		"9999999999999999999999999999999999999999 0 0",
		"-0 0.0 +0",
		strings.Repeat("9", 5000),
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		l1, l5, l15 := parseLoadavgBytes(b)
		for i, v := range []float64{l1, l5, l15} {
			if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("parseLoadavgBytes(%q) load[%d] = %v, want finite non-negative", b, i, v)
			}
		}
		// The string path is the oracle: same bytes, same readings.
		s1, s5, s15 := ParseLoadavg(string(b))
		if s1 != l1 || s5 != l5 || s15 != l15 {
			t.Fatalf("loadavg paths disagree on %q: bytes %v/%v/%v string %v/%v/%v",
				b, l1, l5, l15, s1, s5, s15)
		}
		if again1, again5, again15 := parseLoadavgBytes(b); again1 != l1 || again5 != l5 || again15 != l15 {
			t.Fatalf("parseLoadavgBytes(%q) is not deterministic", b)
		}

		up := parseUptimeBytes(b)
		if up < 0 {
			t.Fatalf("parseUptimeBytes(%q) = %v, want non-negative", b, up)
		}
		// ParseUptimeSecs parses its whole argument, so the string
		// oracle is the first field -- the spelling the remote path
		// (parseVitals) feeds it and the one /proc/uptime carries.
		first := ""
		if fields := strings.Fields(string(b)); len(fields) > 0 {
			first = fields[0]
		}
		if want := ParseUptimeSecs(first); want != up {
			t.Fatalf("uptime paths disagree on %q: bytes %v string(first field %q) %v", b, up, first, want)
		}
		if again := parseUptimeBytes(b); again != up {
			t.Fatalf("parseUptimeBytes(%q) is not deterministic: %v then %v", b, up, again)
		}
		// The first field alone, as /proc/uptime spells it, must survive
		// being re-read: a saturating duration is a fixed point, and a
		// plain one round-trips through its decimal spelling.
		if fields := strings.Fields(string(b)); len(fields) > 0 {
			if solo := parseUptimeBytes([]byte(fields[0])); solo != up {
				// ParseUptimeSecs trims and parses the whole string;
				// a first field carrying a NUL or invalid byte is
				// rejected by both paths, so equality above already
				// covered it. A mismatch here means the byte path
				// read past the first field.
				t.Fatalf("parseUptimeBytes(%q) = %v, first field alone = %v", b, up, solo)
			}
		}
	})
}
