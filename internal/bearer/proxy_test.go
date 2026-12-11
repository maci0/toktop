// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package bearer

import (
	"net/http"
	"net/url"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// Engine polls target loopback, LAN, or SSH-forwarded addresses, some
// cleartext with a bearer attached (--add origins). Routing those through
// HTTP_PROXY/HTTPS_PROXY from the environment would hand the request to
// whatever the environment names as a proxy. Only the selfupdate hosts
// (github.com, api.github.com, *.githubusercontent.com over https) keep
// the environment proxy, as the one egress those fetches may need.
func TestEngineTransportProxiesOnlySelfupdateHosts(t *testing.T) {
	// proxyEligible is the gate; http.ProxyFromEnvironment caches the
	// environment once per process, so the proxied arm is pinned by the
	// predicate rather than by re-reading the env here.
	tr := EngineTransport()
	proxied := []string{
		"https://api.github.com/repos/o/r/releases/latest",
		"https://github.com/o/r/releases/download/v1/x",
		"https://objects.githubusercontent.com/x",
		// The trailing-root-dot and case spellings fold to the same
		// trust decision as the bare host, as every other gate in the
		// tree folds them.
		"https://github.com./o/r/releases/download/v1/x",
		"https://API.GITHUB.COM./repos/o/r/releases/latest",
		"https://objects.githubusercontent.com./x",
	}
	direct := []string{
		"http://192.168.1.5:11434/api",
		"http://127.0.0.1:11434/",
		"http://localhost:11434/api",
		"https://192.168.1.5:8443/v1",
		"https://evilgithub.com.example/x",
		"https://github.com.evil.example/x",
		"http://api.github.com/x",
	}
	for _, raw := range proxied {
		req, _ := http.NewRequest("GET", raw, nil)
		if !proxyEligible(req) {
			t.Errorf("%s: not proxy-eligible; want the environment proxy path", raw)
		}
		// The transport must not refuse it outright: with no proxy in the
		// test environment ProxyFromEnvironment answers nil, which is
		// still a direct dial, not an error.
		if _, err := tr.Proxy(req); err != nil {
			t.Errorf("%s: transport proxy error %v", raw, err)
		}
	}
	for _, raw := range direct {
		req, _ := http.NewRequest("GET", raw, nil)
		p, err := tr.Proxy(req)
		if err != nil || p != nil {
			t.Errorf("%s: proxy = %v, %v; want direct", raw, p, err)
		}
	}
	// The root-dot and NFD spellings are the same host, folded the way
	// every other host allowlist in the tree folds one.
	for _, host := range []string{"api.github.com.", "API.GITHUB.COM.", norm.NFD.String("api.github.com")} {
		req := &http.Request{URL: &url.URL{Scheme: "https", Host: host}}
		if !proxyEligible(req) {
			t.Errorf("%s: not proxy-eligible; want the environment proxy path", host)
		}
	}
	req := &http.Request{URL: &url.URL{Scheme: "https", Host: "github.com.evil.example."}}
	if proxyEligible(req) {
		t.Errorf("github.com.evil.example.: proxy-eligible; want direct")
	}
}
