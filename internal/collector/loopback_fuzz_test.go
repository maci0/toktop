// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
)

// FuzzLoopbackPort drives loopbackPort, the predicate that decides whether
// an engine's listen port may be matched against the local process table.
// A true answer attaches this host's PIDs, RSS and GPU numbers to the
// engine, so a remote address that only looks loopback (a long-s or
// decomposed "localhost", a lookalike suffix, an IP spelled past the range)
// steals another machine's process stats, and a port outside 1..65535
// attaches the wrong process or none at all. The input is the provider's
// Addr: operator --add URLs and SSH-forwarded endpoints, both untrusted
// spellings of a host that the fold has to agree on everywhere in the tree.
func FuzzLoopbackPort(f *testing.F) {
	for _, seed := range []string{
		"http://127.0.0.1:11434",
		"http://127.0.0.5:8000",
		"http://[::1]:8000",
		"https://[::1]",
		"http://localhost:11434",
		"http://LOCALHOST:11434",
		"https://LocalHost",
		"http://localho\u017ft:11434",
		"http://localhost.evil.com:8000",
		"http://notlocalhost:8000",
		"http://example.com:8000",
		"http://10.0.0.5:8000",
		"http://169.254.169.254:80",
		"http://:8000",
		"http://127.0.0.1:8000/%zz",
		"http://127.0.0.1",
		"https://example.com",
		"http://127.0.0.1:abc",
		"http://127.0.0.1:0",
		"http://127.0.0.1:-1",
		"http://127.0.0.1:65536",
		"http://127.0.0.1:99999999999999999999",
		"http://127.0.0.1:+80",
		"http://127.0.0.1:0080",
		"http://[::ffff:127.0.0.1]:8080",
		"http://[0:0:0:0:0:0:0:1]:8080",
		"http://[fe80::1%25eth0]:8080",
		"http://localhost.:8000",
		"http://localhost%2e:8000",
		"http://LOCALHOST%00.evil.com:8000",
		"http://caf\u00e9:8000",
		"http://cafe\u0301:8000",
		"http://\u212aocalhost:8000",
		"http://127.0.0.1.:8000",
		"http://0177.0.0.1:8000",
		"http://2130706433:8000",
		"fake://x",
		"localhost:8000",
		"",
		" ",
		"http://127.0.0.1:8000 ",
		"http://127.0.0.1:8000\n",
		"http://ho st:8000",
		"http://%zz/",
		"://",
		"http://[::1",
		"http://user@127.0.0.1:8000",
		"http://user:pass@localhost:8000",
		"http://127.0.0.1:8000/path?query#frag",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, addr string) {
		port, loopback := loopbackPort(addr)

		// Determinism: a frame asks twice, so the two answers must agree.
		if port2, loopback2 := loopbackPort(addr); port2 != port || loopback2 != loopback {
			t.Fatalf("loopbackPort(%q) is not deterministic: (%d,%v) then (%d,%v)", addr, port, loopback, port2, loopback2)
		}

		if port != 0 && (port < 1 || port > 65535) {
			t.Fatalf("loopbackPort(%q) = port %d, outside the TCP range", addr, port)
		}

		u, err := url.Parse(addr)
		if err != nil {
			if port != 0 || loopback {
				t.Fatalf("loopbackPort(%q) = (%d,%v) for a URL url.Parse rejects: %v", addr, port, loopback, err)
			}
			return
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			if port != 0 || loopback {
				t.Fatalf("loopbackPort(%q) = (%d,%v) for non-http(s) scheme %q", addr, port, loopback, u.Scheme)
			}
			return
		}

		// Port oracle mirrors httpPort's contract: a hostport with an
		// explicit port (SplitHostPort succeeds, port may be empty or
		// bogus after a colon) yields that port only when it parses
		// in-range, else 0; no port part yields the scheme default.
		wantPort := 80
		if u.Scheme == "https" {
			wantPort = 443
		}
		if _, ps, serr := net.SplitHostPort(u.Host); serr == nil {
			if n, perr := strconv.Atoi(ps); perr == nil && n >= 1 && n <= 65535 {
				wantPort = n
			} else {
				wantPort = 0
			}
		}
		if port != wantPort {
			t.Fatalf("loopbackPort(%q) = port %d, oracle %d (hostport %q)", addr, port, wantPort, u.Host)
		}

		// Loopback oracle, independent of the implementation's fold:
		// only an IP that IsLoopback, or a host that folds (NFC over the
		// trailing-dot-trimmed spelling, ASCII fold) to exactly
		// "localhost" or a name under the reserved ".localhost" suffix,
		// may pass — the rulings endpoints.localHost and
		// ingest.loopbackHostGuard make (2050f8b2), so the same engine
		// spelled either way is judged alike. A host that merely ends in
		// "localhost" without the dot, carries the long s, or
		// decomposes around it must not.
		host := u.Hostname()
		wantLoopback := false
		if ip := net.ParseIP(host); ip != nil {
			wantLoopback = ip.IsLoopback()
		} else if folded := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(host, "."))); folded == "localhost" || strings.HasSuffix(folded, ".localhost") {
			wantLoopback = true
		}
		if loopback != wantLoopback {
			t.Fatalf("loopbackPort(%q) = loopback %v, oracle %v (host %q)", addr, loopback, wantLoopback, host)
		}
		// loopback with port 0 is inert: the only caller gates on
		// port > 0 before touching the process table (health.go), so
		// the pair (0, true) for an unusable explicit port attaches
		// nothing. The misattribution is loopback on a remote host,
		// which the oracle above already refuses.
		// The misattribution shape: loopback true for a host that is
		// neither a loopback IP nor the folded localhost literal or
		// a name under the reserved suffix.
		if loopback {
			if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
				if folded := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(host, "."))); folded != "localhost" && !strings.HasSuffix(folded, ".localhost") {
					t.Fatalf("loopbackPort(%q) accepted non-loopback host %q as loopback", addr, host)
				}
			}
		}
		if strings.Contains(addr, "\u017f") && loopback {
			// U+017F folds onto "s" under EqualFold; an ASCII fold must
			// keep it out. (Covered by the oracle, kept explicit for the
			// seed that names it.)
			t.Fatalf("loopbackPort(%q) accepted long-s localhost as loopback", addr)
		}
	})
}
