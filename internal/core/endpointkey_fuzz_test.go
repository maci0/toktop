// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// composedEndpoint is EndpointKey's unparsable-arm input preparation:
// trim space and trailing slashes, NFC-compose. Kept as an independent
// oracle for the fallback arm rather than derived from EndpointKey's
// own output.
func composedEndpoint(addr string) string {
	s := addr
	for {
		next := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s), "/"))
		if next == s {
			break
		}
		s = next
	}
	return norm.NFC.String(s)
}

// FuzzEndpointKey drives the endpoint identity fold with arbitrary
// address spellings. EndpointKey is the one function two callers must
// agree on: the collector keys per-provider baselines/history by it and
// parseAdd refuses a duplicate --add by it, so a spelling that folds
// inconsistently between writes (a key that changes when re-keyed, a
// distinct engine folded onto another's key, a port spelling that
// survives the fold) splits one engine into two baselines or drops a
// second engine as a duplicate. Addresses arrive from CLI flags, stored
// config, and Unicode-normalizing terminals, so the input is untrusted
// in shape even when its author is the operator.
//
// Invariants per EndpointKey's documented fold:
//   - Idempotence: a key re-keyed is itself. This is the property the
//     two callers rely on across the write/read boundary: what parseAdd
//     admitted under a key must key identically when the collector
//     later reads it back. The pair assertion runs before and after
//     the fold vs. re-fold of the stored key.
//   - The fold stops at the host: a case-sensitive path survives
//     verbatim (modulo trailing slashes), while scheme and host are
//     ASCII-folded.
//   - An explicit default port for the (folded) scheme is dropped,
//     including zero-padded spellings; a non-default port keeps its
//     numeric value in CanonicalPort form.
//   - Userinfo (and any password in it) never reaches a key.
//   - A value that does not parse as a URL with a host keys on its
//     NFC-composed, slash-trimmed bytes, so a duplicate of an
//     unparsable stored value is still caught.
func FuzzEndpointKey(f *testing.F) {
	for _, seed := range []string{
		"http://example.com:11434/v1",
		"http://example.com.:11434/v1/",
		"http://EXAMPLE.com:11434/v1",
		"http://example.com:80/v1",
		"https://example.com:443/v1",
		"HTTP://Example.COM:080/v1/",
		"HTTPS://EXAMPLE.COM:0443/v1",
		"http://example.com:011434/v1",
		"http://caf\u00e9.example:11434",
		"http://cafe\u0301.example:11434",
		"http://user:secret@example.com:11434/v1",
		"http://[2001:db8::1]:11434/",
		"http://[2001:DB8::1]:11434",
		"http://127.0.0.1:11434",
		"http://localhost:11434/V1",
		"not a url/",
		"cafe\u0301-mon",
		"",
		"   ",
		"http://example.com:99999999999999999999999/v1",
		"http://example.com:notaport/v1",
		"http://example.com:/v1",
		"http://\u212a.example:11434",
		"http://example.com:11434?query=1#frag",
		"http://example.com:11434//v1//",
		"http://a..b.:80/",
		"http://example.com...:80/",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, addr string) {
		key := EndpointKey(addr)

		// Pair assertion across the write/read boundary the fold
		// crosses: the stored key, read back as an address by the
		// other caller, keys to itself. Determinism (same input twice)
		// is asserted on the source spelling too.
		if again := EndpointKey(key); again != key {
			t.Fatalf("EndpointKey is not idempotent: EndpointKey(%q) = %q, re-keyed %q", addr, key, again)
		}
		if again := EndpointKey(addr); again != key {
			t.Fatalf("EndpointKey(%q) is not deterministic: %q then %q", addr, key, again)
		}

		u, err := url.Parse(composedEndpoint(addr))
		if err != nil || u.Host == "" || u.Hostname() == "" {
			if want := composedEndpoint(addr); key != want {
				t.Fatalf("EndpointKey(%q) = %q, want composed bytes %q", addr, key, want)
			}
			return
		}

		// Userinfo (and any password in it) never reaches a folded key:
		// the parsed key carries no user at all. (A substring check
		// would false-fire when user text coincides with host text; a
		// composed-bytes fallback key legitimately re-parses with the
		// source userinfo, checked at the fallback below.)
		ku, kerr := url.Parse(key)
		if kerr == nil && ku.User != nil && key != composedEndpoint(addr) {
			t.Fatalf("EndpointKey(%q) = %q keeps userinfo %q", addr, key, ku.User.String())
		}
		if kerr != nil || ku.Host == "" {
			// The unparsable-fold fallback: an unrepresentable folded
			// host keys on the composed bytes instead.
			if want := composedEndpoint(addr); key != want {
				t.Fatalf("EndpointKey(%q) = %q, want composed bytes %q (unrepresentable fold)", addr, key, want)
			}
			return
		}
		// A composed-bytes fallback key (folded host unrepresentable,
		// so EndpointKey returned the source bytes) carries source
		// spellings verbatim; every remaining assert is about the
		// folded form, so verify the fallback claim once here: the
		// folded candidate must genuinely fail to re-parse. (An
		// already-canonical source also keys to its composed bytes;
		// its folded candidate parses, so it falls through.)
		if key == composedEndpoint(addr) && composedEndpoint(addr) != foldedCandidate(u) {
			hn := u.Hostname()
			if trimmed := strings.TrimRight(hn, "."); trimmed != "" {
				hn = trimmed
			}
			want := FoldASCII(norm.NFC.String(hn))
			if !foldedHostUnparseable(u, want) {
				t.Fatalf("EndpointKey(%q) = %q fell back to composed bytes but the folded host %q re-parses", addr, key, want)
			}
			return
		}
		scheme := FoldASCII(u.Scheme)
		if ku.Scheme != scheme {
			t.Fatalf("EndpointKey(%q) scheme = %q, want folded %q", addr, ku.Scheme, scheme)
		}
		// The fold stops at the host: path case is significant, only
		// trailing slashes are trimmed.
		if want := strings.TrimRight(u.Path, "/"); ku.Path != want {
			t.Fatalf("EndpointKey(%q) path = %q, want %q (fold stops at the host)", addr, ku.Path, want)
		}
		// Hostname: ASCII-folded, NFC-composed, no trailing dot —
		// except a host that is nothing but dots, kept verbatim so
		// distinct dot-only hosts do not fold onto one identity, and
		// except a composed-bytes fallback key (checked below).
		if strings.HasSuffix(ku.Hostname(), ".") && strings.Trim(ku.Hostname(), ".") != "" && key != composedEndpoint(addr) {
			t.Fatalf("EndpointKey(%q) = %q kept a trailing-dot host", addr, key)
		}
		hostname := u.Hostname()
		if trimmed := strings.TrimRight(hostname, "."); trimmed != "" {
			hostname = trimmed
		}
		if want := FoldASCII(norm.NFC.String(hostname)); ku.Hostname() != want {
			// The one tolerated mismatch: the folded candidate was
			// unrepresentable (e.g. hostname "A:"), so the key fell
			// back to the composed bytes. Verify that claim rather
			// than trusting it: rebuild the folded host the documented
			// way and require it to fail url.Parse.
			if key == composedEndpoint(addr) && foldedHostUnparseable(u, want) {
				return
			}
			t.Fatalf("EndpointKey(%q) host = %q, want folded %q", addr, ku.Hostname(), want)
		}
		// Ports: an explicit default port for the folded scheme
		// (any zero-padding) is dropped; every other spelled port
		// keeps its numeric value in canonical form. A fallback key
		// (composed bytes) keeps its source spelling — the port check
		// above already verified the fallback claim where it applies.
		if p := u.Port(); p != "" && key != composedEndpoint(addr) {
			canon := CanonicalPort(p)
			isDefault := (scheme == "http" && canon == "80") || (scheme == "https" && canon == "443")
			if isDefault {
				if ku.Port() != "" {
					t.Fatalf("EndpointKey(%q) = %q kept default port %q", addr, key, ku.Port())
				}
			} else if ku.Port() != canon {
				t.Fatalf("EndpointKey(%q) port = %q, want canonical %q of %q", addr, ku.Port(), canon, p)
			}
		}
	})
}

// foldedHostUnparseable reports whether the folded host for u, built
// the documented way (JoinHostPort when a port survives, brackets
// around a colon host otherwise), fails to re-parse — the condition
// under which EndpointKey falls back to the composed bytes.
func foldedHostUnparseable(u *url.URL, wantHost string) bool {
	_, err := url.Parse(foldedCandidateHost(u, wantHost))
	return err != nil
}

// foldedCandidateHost builds EndpointKey's folded host for u.
func foldedCandidateHost(u *url.URL, wantHost string) string {
	scheme := FoldASCII(u.Scheme)
	port := CanonicalPort(u.Port())
	if port == "" || (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	host := wantHost
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	cand := *u
	cand.Scheme = scheme
	cand.Host = host
	cand.User = nil
	cand.Path = strings.TrimRight(u.Path, "/")
	cand.RawPath = ""
	return cand.String()
}

// foldedCandidate is EndpointKey's full folded rendering of u: the
// value a successful fold returns, against which a composed-bytes
// fallback is distinguishable from an already-canonical source.
func foldedCandidate(u *url.URL) string {
	hn := u.Hostname()
	if trimmed := strings.TrimRight(hn, "."); trimmed != "" {
		hn = trimmed
	}
	return foldedCandidateHost(u, FoldASCII(norm.NFC.String(hn)))
}

// FuzzCanonicalPort drives the port-spelling fold on its own, so
// mutations reach zero-padded, overflowing and non-decimal spellings
// directly instead of needing a valid URL synthesized around them.
// Callers compare identities by this fold (origin, endpoint key, add
// dedupe), so two spellings of one port must agree, an overflowing or
// non-decimal spelling must pass through untouched (identity folds
// invent no port), and the result must be a fixed point.
func FuzzCanonicalPort(f *testing.F) {
	for _, seed := range []string{
		"", "0", "80", "080", "00080", "443", "0443", "11434", "011434",
		"65535", "65536", "999999999999999999999999999",
		"18446744073709551615", "18446744073709551616",
		"-1", "+80", " 80", "80 ", "8_0", "0x50", "abc", "8a0", "\u0668\u0660",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, port string) {
		got := CanonicalPort(port)
		if again := CanonicalPort(got); again != got {
			t.Fatalf("CanonicalPort(%q) = %q, re-folded %q: not a fixed point", port, got, again)
		}
		if again := CanonicalPort(port); again != got {
			t.Fatalf("CanonicalPort(%q) is not deterministic: %q then %q", port, got, again)
		}
		if port == "" {
			if got != "" {
				t.Fatalf("CanonicalPort(%q) = %q, want empty untouched", port, got)
			}
			return
		}
		for i := 0; i < len(port); i++ {
			if port[i] < '0' || port[i] > '9' {
				// Non-decimal spelling: returned unchanged, so a
				// fold never invents a port from one.
				if got != port {
					t.Fatalf("CanonicalPort(%q) = %q, want the non-decimal spelling untouched", port, got)
				}
				return
			}
		}
		n, err := strconv.Atoi(port)
		if err != nil {
			// Overflow: returned unchanged.
			if got != port {
				t.Fatalf("CanonicalPort(%q) = %q, want the overflowing spelling untouched", port, got)
			}
			return
		}
		if want := strconv.Itoa(n); got != want {
			t.Fatalf("CanonicalPort(%q) = %q, want %q (leading zeros dropped, value kept)", port, got, want)
		}
	})
}
