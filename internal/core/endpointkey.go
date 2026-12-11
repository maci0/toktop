// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"net"
	"net/url"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// EndpointKey is the identity form of an endpoint address: NFC-composed,
// scheme and host ASCII-folded, trailing dot on the host and explicit
// default port dropped, trailing slashes on the path trimmed. A trailing
// dot, an explicit default port, and a trailing slash name no different
// engine (attach polls the slash-trimmed form, and DNS treats the dot as
// the root), so without the fold "http://example.com:11434",
// "http://example.com.:11434/" and "http://EXAMPLE.com:11434" kept separate
// baselines and histories for one engine and summed its tokens twice.
//
// The fold is shared because two callers must agree on what "the same
// endpoint" means: the collector keys per-provider state by it, and
// parseAdd refuses a duplicate --add by it. Two copies of this fold could
// drift so the collector polled one engine once while parseAdd admitted
// the second spelling: the stated reason for the fold was exactly that
// split. One implementation keeps the mirrors from diverging; the fold
// stops at the host, so a case-sensitive path stays distinct.
//
// A value that does not parse as a URL with a host keys on its
// NFC-composed, slash-trimmed bytes, so a duplicate of an unparsable
// stored value is still caught.
func EndpointKey(addr string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(addr), "/")
	composed := norm.NFC.String(trimmed)
	u, err := url.Parse(composed)
	if err != nil || u.Host == "" {
		return composed
	}
	host := FoldASCII(norm.NFC.String(strings.TrimSuffix(u.Hostname(), ".")))
	// CanonicalPort drops leading zeros, so "080" is the explicit default
	// port below and "011434" is 11434: the one numeric form, folded here
	// so a direct caller of this shared fold agrees with the wrappers
	// that canonicalised before delegating.
	port := CanonicalPort(u.Port())
	if port == "" || (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u.Scheme = FoldASCII(u.Scheme)
	u.Host = host
	u.User = nil
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String()
}
