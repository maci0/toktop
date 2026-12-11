// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package selfupdate

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// FuzzTrustedReleaseURL drives the self-update trust gate with arbitrary
// release bytes. TrustedReleaseURL is the only thing between a release
// document (or a redirect hop) and the bytes written over the running
// binary, and its second job -- printing the release page for a shell
// expansion -- makes any admitted shell metacharacter an execution.
// The oracle is independent of the gate: an admitted URL must parse to
// https on a github download host with the default port, carry no user
// info, and contain only the shell-safe byte set the gate documents.
// The pair assertion crosses the boundary the gate guards: the same
// bytes reread through githubRedirect (the download hop) must be
// refused exactly when the refusal is on trust grounds (scheme, host,
// port, userinfo), so a release URL cannot be trusted at print time
// yet admitted off-host at fetch time.
func FuzzTrustedReleaseURL(f *testing.F) {
	for _, seed := range []string{
		"https://github.com/maci0/toktop/releases/tag/v1",
		"https://api.github.com/repos/maci0/toktop/releases/1",
		"https://objects.githubusercontent.com/x?y=1",
		"https://github.com:443/x",
		"https://github.com:0443/x",
		"https://github.com:8443/x",
		"https://github.com./x",
		"https://GITHUB.COM/x",
		"HTTPS://github.com/x",
		"http://github.com/x",
		"https://github.com.evil.example/x",
		"https://evilgithub.com/x",
		"https://user:pass@github.com/x",
		"https://github.com/o/r/releases/tag/v1 x$(id)",
		"https://github.com/o/r/releases/tag/v1;id",
		"https://github.com/o/r/releases/tag/v1`id`",
		"https://github.com/o/r/releases/tag/v1|x",
		"https://github.com/o/r/releases/tag/v1&x",
		"https://github.com/o/r/releases/tag/v1'x'",
		`https://github.com/o/r/releases/tag/v1"x"`,
		"https://github.com/o/r/releases/tag/v1\\x",
		"https://github.com/o/r/releases/tag/v1é",
		"https://github.com/o/r/releases/tag/v1\x00",
		"https://github.com/o/r/releases/tag/v1%d0%b0",
		"https://api.github.com./x",
		"https://sub.githubusercontent.com.evil.example/x",
		"https://githubusercontent.com/x",
		"https://github.com@evil.example/x",
		"https://evil.example@github.com/x",
		"https://github.com:99999999999999999999/x",
		"https://github.com:0/x",
		"https://[::1]/x",
		"",
		"https://",
		"javascript:alert(1)",
		"//github.com/x",
		"https:github.com/x",
		strings.Repeat("a", 512),
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		trusted := TrustedReleaseURL(raw)

		if trustedAgain := TrustedReleaseURL(raw); trustedAgain != trusted {
			t.Fatalf("TrustedReleaseURL(%q) = %v then %v, not deterministic", raw, trusted, trustedAgain)
		}

		u, err := url.Parse(raw)
		if trusted {
			if strings.ContainsFunc(raw, func(r rune) bool {
				return r > 0x7f || !isReleaseURLByte(byte(r))
			}) {
				t.Fatalf("TrustedReleaseURL(%q) = true with non-shell-safe byte", raw)
			}
			if err != nil {
				t.Fatalf("TrustedReleaseURL(%q) = true but url.Parse: %v", raw, err)
			}
			if u.Scheme != "https" {
				t.Fatalf("TrustedReleaseURL(%q) = true with scheme %q", raw, u.Scheme)
			}
			if u.User != nil {
				t.Fatalf("TrustedReleaseURL(%q) = true with userinfo %v", raw, u.User)
			}
			if !httpsPort(u) {
				t.Fatalf("TrustedReleaseURL(%q) = true with non-default port %q", raw, u.Port())
			}
			if !githubDownloadHost(u.Hostname()) {
				t.Fatalf("TrustedReleaseURL(%q) = true with host %q", raw, u.Hostname())
			}
			host := u.Hostname()
			folded := foldHostForOracle(host)
			if folded != "github.com" && folded != "api.github.com" && !strings.HasSuffix(folded, ".githubusercontent.com") {
				t.Fatalf("TrustedReleaseURL(%q) host %q folds to %q, not a download host", raw, host, folded)
			}
		}

		// Pair across the download hop: githubRedirect is the second
		// reader of the same trust decision. A hop refused on trust
		// grounds (scheme, host, port, userinfo) must be refused
		// there too; a hop admitted there on trust grounds that the
		// independent oracle also admits must not be refused as
		// off-host. Shell-byte refusals do not bind the redirect,
		// which never prints, so they carry no pair claim.
		if err != nil || u == nil || u.Host == "" {
			return
		}
		trustRefused := u.Scheme != "https" || u.User != nil || !httpsPort(u) || !githubDownloadHost(u.Hostname())
		req, rerr := http.NewRequestWithContext(context.Background(), http.MethodGet, raw, nil)
		if rerr != nil {
			return
		}
		redirErr := githubRedirect(req, []*http.Request{req})
		if trustRefused && redirErr == nil {
			t.Fatalf("TrustedReleaseURL(%q) trust-refused but githubRedirect admitted it", raw)
		}
		if !trustRefused && redirErr != nil {
			t.Fatalf("githubRedirect(%q) refused a trust-admitted hop: %v", raw, redirErr)
		}
	})
}

func foldHostForOracle(host string) string {
	h := norm.NFC.String(strings.TrimSuffix(host, "."))
	b := []byte(h)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
