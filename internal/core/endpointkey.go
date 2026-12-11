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
// engine, so without the fold "http://example.com:11434",
// "http://example.com.:11434/" and "http://EXAMPLE.com:11434" kept separate
// baselines and histories for one engine. A value that does not parse as a
// URL with a host keys on its NFC-composed, slash-trimmed bytes, so a
// duplicate of an unparsable stored value is still caught.
func EndpointKey(addr string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(addr), "/")
	composed := norm.NFC.String(trimmed)
	u, err := url.Parse(composed)
	if err != nil || u.Host == "" {
		return composed
	}
	host := FoldASCII(norm.NFC.String(strings.TrimSuffix(u.Hostname(), ".")))
	port := u.Port()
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
