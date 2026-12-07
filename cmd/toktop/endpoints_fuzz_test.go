// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package main

import (
	"net"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
)

// FuzzLocalHost drives localHost, the predicate behind two warnings: a
// cleartext --add endpoint is exempt from the bearer-in-cleartext warning
// only when localHost says the host is this machine, and a routable
// --ingest bind (an unauthenticated endpoint) is named only when
// localHost says it is not. A remote host that only looks local —
// "localhost.evil.com", a decomposed or long-s spelling, a trailing-dot
// or suffix trick — suppresses the cleartext warning and sends the
// bearer token across the network unremarked; a local host misread as
// remote only costs a spurious warning line, so the dangerous direction
// is the false positive.
func FuzzLocalHost(f *testing.F) {
	for _, seed := range []string{
		"localhost",
		"LOCALHOST",
		"LocalHost",
		"127.0.0.1",
		"127.0.0.5",
		"::1",
		"0.0.0.0",
		"10.0.0.5",
		"192.168.1.1",
		"169.254.169.254",
		"example.com",
		"localhost.evil.com",
		"notlocalhost",
		"localhost.",
		"foo.localhost",
		"foo.LOCALHOST.",
		"localhost..",
		".localhost",
		"localho\u017ft",
		"localhos\u1d00t",
		"cafe\u0301.localhost",
		"caf\u00e9.localhost",
		"\u212aocalhost",
		"0177.0.0.1",
		"2130706433",
		"127.1",
		"127.0.0.1.",
		"::ffff:127.0.0.1",
		"fe80::1",
		"256.0.0.1",
		"",
		" ",
		"localhost ",
		" localhost",
		"local host",
		"localhost\x00.evil.com",
		"localhost\n.evil.com",
		"localhost:8000",
		"[::1]",
		"%zz",
		"\u00e9",
		"e\u0301",
		strings.Repeat("a", 300) + ".localhost",
		strings.Repeat("localhost.", 50),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, host string) {
		got := localHost(host)
		if again := localHost(host); again != got {
			t.Fatalf("localHost(%q) is not deterministic: %v then %v", host, got, again)
		}
		if !got {
			return
		}
		// Oracle: independent reading of the same contract.
		if ip := net.ParseIP(host); ip != nil {
			if !ip.IsLoopback() {
				t.Fatalf("localHost(%q) = true for non-loopback IP %s", host, ip)
			}
			return
		}
		name := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(host, ".")))
		if name == "localhost" || strings.HasSuffix(name, ".localhost") {
			return
		}
		t.Fatalf("localHost(%q) = true, oracle folds to %q", host, name)
	})
}

// FuzzRoutableBind drives routableBind over listen addresses. A false
// negative — a wildcard or remote bind the warning misses — leaves the
// unauthenticated ingest endpoint reachable without a startup line
// naming it; a false positive only costs a spurious warning. The
// contract: an unparseable address reads local (no port to split), an
// empty host binds every interface, and a loopback host is local.
func FuzzRoutableBind(f *testing.F) {
	for _, seed := range []string{
		"127.0.0.1:8420",
		"localhost:8420",
		"[::1]:8420",
		":8420",
		"0.0.0.0:8420",
		"[::]:8420",
		"192.168.1.5:8420",
		"box.internal:8420",
		"localhost.evil.com:8420",
		"127.0.0.1",
		"127.0.0.1:",
		"127.0.0.1:99999",
		"127.0.0.1:abc",
		"",
		":",
		"::",
		"[::1]",
		"a:b:c",
		"ローカルホスト:8420",
		"localho\u017ft:8420",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, addr string) {
		got := routableBind(addr)
		if again := routableBind(addr); again != got {
			t.Fatalf("routableBind(%q) is not deterministic: %v then %v", addr, got, again)
		}
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			if got {
				t.Fatalf("routableBind(%q) = true for an address with no host:port split", addr)
			}
			return
		}
		want := host == "" || !localHost(host)
		if got != want {
			t.Fatalf("routableBind(%q) = %v, oracle %v (host %q)", addr, got, want, host)
		}
		if got && host != "" {
			// A routable verdict on a named host must not be a loopback
			// IP the fold waved through: localHost already refused it.
			if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
				t.Fatalf("routableBind(%q) names loopback IP %s routable", addr, ip)
			}
		}
	})
}
