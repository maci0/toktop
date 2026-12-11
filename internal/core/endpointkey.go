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
// scheme ASCII-folded and host case-folded, trailing dot on the host and
// explicit default port dropped, trailing slashes on the path trimmed. A
// trailing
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
//
// The fold is idempotent by construction: the public entry re-applies
// the one-pass fold to its own output until it stops moving. The two
// callers meet exactly there — parseAdd admits under the key, the
// collector later keys the stored value again — so a key a second pass
// would still move ("//0? #" stored as "//0? ", re-keyed "//0?") would
// split one engine by which caller saw it first. Each pass only
// removes trailing space/slashes, dots, userinfo or a default port, so
// it terminates in a pass or two; an already-canonical address pays
// one comparison.
func EndpointKey(addr string) string {
	key := endpointKeyOnce(addr)
	for {
		next := endpointKeyOnce(key)
		if next == key {
			return key
		}
		key = next
	}
}

// endpointKeyOnce is one pass of the identity fold.
func endpointKeyOnce(addr string) string {
	// Repeated to a fixed point: "0 /" trims to "0 " slash-first and
	// "/ /" to "/" space-first, and either stored key re-read keys
	// differently, so one pass of each was not idempotent on
	// space/slash alternation at the tail.
	// ASCII trims only: an endpoint pasted with a U+00A0 edge names a host
	// with that rune in it, not the bare host beside it, and folding it
	// away here would key two endpoints the dial keeps apart as one.
	trimmed := addr
	for {
		next := TrimASCIIWS(strings.TrimRight(TrimASCIIWS(trimmed), "/"))
		if next == trimmed {
			break
		}
		trimmed = next
	}
	composed := norm.NFC.String(trimmed)
	u, err := url.Parse(composed)
	if err != nil || u.Host == "" {
		return composed
	}
	// A host of nothing but dots ("...", the root label alone) trims to
	// empty: keep it verbatim rather than keying it as hostless, which
	// would store it under the bare scheme and fold every dot-only host
	// onto one identity. Idempotence holds either way; distinctness is
	// what the empty form would lose.
	hostname := u.Hostname()
	if trimmed := strings.TrimRight(hostname, "."); trimmed != "" {
		hostname = trimmed
	}
	// The host is case-folded (FoldCase, the fold strings.EqualFold and
	// remote.foldHost compare by), not ASCII-folded: a host label may
	// carry an IDN in U-label form, and FoldASCII leaves É alone, so
	// "CAFÉ.example" and "café.example" keyed as two endpoints for one
	// engine, billed twice. Simple folding keeps the distinctions a full
	// mapping erases (U+0130 stays itself, SS stays itself), the same
	// ruling foldHost makes for ssh targets. It is the identity key only:
	// the stored address, and the URL polled through it, keep their case,
	// so the dial still sees the spelling the operator wrote.
	host := FoldCase(norm.NFC.String(hostname))
	// A host that folds to nothing (empty hostname with only a port,
	// "//:11434") likewise keys verbatim: stripping its port below
	// would store it as the empty key, folding every port-only
	// spelling onto one identity.
	if host == "" {
		return composed
	}
	// The scheme is folded before the default-port test below: url.Parse
	// keeps "HTTP" as written, so testing the raw scheme kept ":80" on an
	// uppercase spelling while the stored key (scheme folded) dropped it
	// on re-key, and one engine split into two baselines by spelling.
	scheme := FoldASCII(u.Scheme)
	// CanonicalPort drops leading zeros, so "080" is the explicit default
	// port below and "011434" is 11434: the one numeric form, folded here
	// so a direct caller of this shared fold agrees with the wrappers
	// that canonicalised before delegating.
	port := CanonicalPort(u.Port())
	if port == "" || (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u.Scheme = scheme
	u.Host = host
	u.User = nil
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	key := u.String()
	// A folded host can still be unrepresentable (a bare ":" hostname
	// bracket-wrapped above parses as no address at all). Such a value
	// keys on its composed bytes, the unparsable arm's rule, rather
	// than storing a key no caller can read back as the address it
	// names — the key must survive the write/read boundary intact.
	if ku, err := url.Parse(key); err != nil || ku.Host == "" {
		return composed
	}
	return key
}
