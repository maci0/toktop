// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// FuzzParseRetryAfter drives the Retry-After header parser with arbitrary
// gateway bytes. The header is engine-controlled and drives the 429/5xx
// backoff floor that gates every later billed probe POST, so the oracle
// is independent of the implementation: every answer must sit inside the
// documented floor..cap band, an integer spelling inside int64 must
// compute the same clamped seconds, and a well-formed HTTP-date spelling
// must compute the same whole-second-rounded wait against the pinned
// clock the probe layer already stamps on. Parsing the same header twice
// must agree, or one wave's backoff could differ from the next wave's for
// the identical gateway answer.
func FuzzParseRetryAfter(f *testing.F) {
	// A fixed instant makes the date form deterministic; the fuzzer
	// still varies the header around it.
	origin := time.Date(2026, 1, 2, 3, 4, 5, 500_000_000, time.UTC)
	for _, seed := range []string{
		"",
		" ",
		"0",
		"15",
		"30",
		"300",
		"301",
		"-1",
		"+30",
		"030",
		"9223372036854775807",
		"9223372036854775808",
		"-9223372036854775808",
		"999999999999999999999999999",
		"30.5",
		"1e3",
		"0x1e",
		"Wed, 21 Oct 2015 07:28:00 GMT",
		origin.Add(30 * time.Second).Format(http.TimeFormat),
		origin.Add(-time.Minute).Format(http.TimeFormat),
		origin.Add(2 * time.Hour).Format(http.TimeFormat),
		"Fri, 02 Jan 2026 03:04:35 GMT",
		"02 Jan 2026 03:04:35 GMT",
		"Friday, 02-Jan-26 03:04:35 GMT",
		"garbage",
		"30 garbage",
		"  30  ",
		"\t30\r\n",
		strings.Repeat("9", 512),
		strings.Repeat("a", 512),
	} {
		f.Add(seed)
	}
	f.Add("Fri, 02 Jan 2026 03:04:35.500 GMT")
	f.Add("Fri, 02 Jan 2026 03:05:05 GMT")

	f.Fuzz(func(t *testing.T, header string) {
		SetNow(func() time.Time { return origin })
		t.Cleanup(func() { SetNow(nil) })

		// Header.Get canonicalizes and joins multiples; a single raw
		// value is the input the parser sees.
		resp := &http.Response{Header: make(http.Header)}
		resp.Header.Set("Retry-After", header)
		got := parseRetryAfter(resp)

		if got < retryAfterDefault || got > retryAfterMax {
			t.Fatalf("Retry-After %q = %v, outside %v..%v", header, got, retryAfterDefault, retryAfterMax)
		}
		if gotAgain := parseRetryAfter(resp); gotAgain != got {
			t.Fatalf("Retry-After %q = %v then %v, not deterministic", header, got, gotAgain)
		}

		v := strings.TrimSpace(header)
		// Delay-seconds oracle: an int64 spelling clamps exactly as
		// documented, computed here from the integer itself.
		if secs, err := strconv.ParseInt(v, 10, 64); err == nil && v != "" {
			wantSecs := min(max(secs, int64(retryAfterDefault/time.Second)), int64(retryAfterMax/time.Second))
			if want := time.Duration(wantSecs) * time.Second; got != want {
				t.Fatalf("Retry-After %q = %v, want %v from integer %d", header, got, want, secs)
			}
			return
		}
		// HTTP-date oracle: ParseTime reads the same three RFC 9110
		// forms; the wait to that instant from the pinned clock,
		// rounded up to the next whole second, then floored and capped.
		if v != "" {
			if when, err := http.ParseTime(v); err == nil {
				d := when.Sub(origin)
				if rem := d % time.Second; rem > 0 {
					d += time.Second - rem
				}
				want := min(max(d, retryAfterDefault), retryAfterMax)
				if got != want {
					t.Fatalf("Retry-After %q = %v, want %v from date %v", header, got, want, when)
				}
				return
			}
		}
		// Anything else -- empty, non-integers past int64, malformed
		// dates, a bare sign or decimal -- refused to the floor.
		if got != retryAfterDefault {
			t.Fatalf("Retry-After %q = %v, want floor %v", header, got, retryAfterDefault)
		}
	})
}
