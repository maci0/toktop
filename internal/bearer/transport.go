// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

// The one transport every long-lived engine client shares (poll, scan,
// probe, update), and the proxy rule it runs under. Kept apart from the
// token scoping in bearer.go and the body handling in body.go: a reader
// asking why an engine poll may not use the environment proxy lands here
// rather than inside the drain loop.

package bearer

import (
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
)

// EngineTransport returns the one transport every long-lived engine client
// shares (poll, scan, probe, update). Naming the shared pool in one place
// keeps idle connections pooled once rather than per client if a client is
// ever given its own transport clone: separate clones would each keep up
// to MaxIdleConnsPerHost idle connections aging out independently, and a
// discovered engine that never answers again would pin its half-dead
// connection in each pool that touched it. One transport, one pool, one
// idle timeout: a connection a peer closed mid-poll is evicted once and
// the next poll redials instead of reusing a corpse from a second pool.
//
// Proxy is confined to the hosts selfupdate fetches: engine polls target
// loopback, LAN, or SSH-forwarded addresses named by the operator or
// discovered on the local network, and routing those through an
// HTTP_PROXY/HTTPS_PROXY from the environment would hand a cleartext
// engine request (bearer included, on --add origins) to whatever the
// environment names as a proxy, and could never reach a LAN engine
// through a proxy in any case. GitHub release fetches keep the
// environment proxy: they are https to a fixed allowlist, and a proxy
// is the only egress on some networks. Every other host goes direct.
var engineTransport = func() *http.Transport {
	tr := &http.Transport{Proxy: engineProxy}
	if d, ok := http.DefaultTransport.(*http.Transport); ok {
		if clone := d.Clone(); clone != nil {
			clone.Proxy = engineProxy
			tr = clone
		}
	}
	return tr
}()

func EngineTransport() *http.Transport { return engineTransport }

// proxyEligible reports whether req may use the environment proxy: only
// https to the selfupdate hosts (github.com, api.github.com,
// *.githubusercontent.com, the allowlist in internal/selfupdate). All
// engine traffic goes direct.
func proxyEligible(req *http.Request) bool {
	if req.URL.Scheme != "https" {
		return false
	}
	// NFC + trailing-dot fold like every other host allowlist in the tree
	// (selfupdate, collector): "api.github.com." with the root dot spelled
	// out is the same host and must take the same proxy decision, or the
	// release fetch goes direct on a network that only has egress through
	// the proxy.
	host := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(req.URL.Hostname(), ".")))
	return host == "github.com" || host == "api.github.com" || strings.HasSuffix(host, ".githubusercontent.com")
}

func engineProxy(req *http.Request) (*url.URL, error) {
	if !proxyEligible(req) {
		return nil, nil
	}
	return http.ProxyFromEnvironment(req)
}
