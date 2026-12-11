package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
)

// --add endpoint and --ingest listen address parsing, and the cleartext and
// routability warnings they feed.

// routableBind reports whether a bound listen address is reachable from
// beyond this host: a wildcard or non-loopback interface rather than
// loopback. The ingest endpoint authenticates nothing, so such a bind is
// worth naming at startup instead of leaving the widening silent.
func routableBind(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false // no port to split: treat as local, not as an alarm
	}
	return host == "" || !localHost(host) // ":port" binds every interface
}

// localHost reports whether a host names this machine only. A literal loopback
// address, "localhost", and any name under the reserved .localhost suffix are
// local; every other name is treated as routable without a lookup, so
// `--ingest box.internal:8420` is named at startup rather than staying silent
// because the name did not parse as an IP.
// A name that does resolve to loopback (ip6-localhost and friends) costs one
// extra warning line; the reverse mistake is a publicly reachable endpoint
// nobody was told about.
func localHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	// Folded the way the rest of the tree folds a host label
	// (core.FoldASCII over the NFC-composed form), not with strings.ToLower:
	// the needles are ASCII literals, and ToLower also folds runes whose
	// lowercase is ASCII. The composed form matters because the check decides
	// whether a cleartext --add is exempt from the insecure-endpoint warning.
	name := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(host, ".")))
	return name == "localhost" || strings.HasSuffix(name, ".localhost")
}

// warnInsecureAdd names a --add endpoint that would receive the bearer token
// in cleartext: plain HTTP to a host that is not this machine. Loopback
// endpoints are exempt, as are the local engines discovery finds on their own.
func warnInsecureAdd(adds []string) {
	for _, raw := range adds {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "http" || localHost(u.Hostname()) {
			continue
		}
		fmt.Fprintf(os.Stderr, "toktop: warning: %s is plain http, so the bearer token crosses the network in cleartext\n", operatorText(u.Host))
	}
}

func parseAdd(v string, target *[]string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return errors.New("empty URL")
	}
	if err := validateAddURL(v); err != nil {
		return err
	}
	// One poll per endpoint. Each --add builds its own provider, and the
	// dashboard sums them, so the same URL named twice reads as double the
	// tokens. Compared the way the collector keys the poll (collector.
	// endpointKey): composed to NFC (a macOS terminal hands the operator the
	// NFD spelling of an accented host), host case-folded, trailing dot and
	// explicit default port dropped, trailing slashes trimmed. Without the
	// fold "http://EXAMPLE.com:80/v1" and "http://example.com./v1/" slipped
	// this check as two endpoints while the collector polled one engine once
	// and the dashboard never knew which spelling was refused.
	endpoint := addKey(v)
	for _, seen := range *target {
		if addKey(seen) == endpoint {
			return fmt.Errorf("duplicate --add endpoint %q", v)
		}
	}
	*target = append(*target, v)
	return nil
}

// addKey is parseAdd's identity form of an endpoint: core.EndpointKey, the
// one fold the collector keys polls by, so a duplicate named here and the
// poll keyed there cannot disagree about which spelling refused it, and a
// duplicate check and the poll key cannot drift apart. EndpointKey trims
// surrounding space and trailing slashes itself, so an unparsable stored
// value still keys on its trimmed bytes and a duplicate of it is caught.
//
// The port spelling is canonicalised (core.CanonicalPort) before that
// delegation, because EndpointKey keeps u.Port()'s spelling: without it
// "http://example.com:080/v1" slipped this check as a second endpoint
// while "http://example.com/v1" was already named. A value that does not
// parse as a URL with a host falls through to EndpointKey, which keys it
// on its composed, slash-trimmed bytes, so a duplicate of it is caught.
func addKey(v string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(v), "/")
	u, err := url.Parse(norm.NFC.String(trimmed))
	if err != nil || u.Host == "" {
		return core.EndpointKey(v)
	}
	port := core.CanonicalPort(u.Port())
	if port == u.Port() {
		return core.EndpointKey(v)
	}
	u.Host = net.JoinHostPort(u.Hostname(), port)
	return core.EndpointKey(u.String())
}

// validateAddURL rejects values that cannot be polled as an OpenAI-compatible
// engine: missing scheme, non-http(s), no host, or credentials anywhere in
// the URL (userinfo, query, fragment; those belong in --bearer /
// $TOKTOP_BEARER, not in argv or logs).
func validateAddURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("URL must be http:// or https://, got %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("URL must be http:// or https://, got %q", raw)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("URL missing host, got %q", raw)
	}
	if port := u.Port(); port != "" {
		if err := parsePort("URL", port); err != nil {
			return err
		}
	}
	if u.User != nil {
		return errors.New("URL must not contain userinfo; set --bearer or $TOKTOP_BEARER")
	}
	// A query or fragment is refused for the same reason, and because the
	// value never works: every request is built by appending a path to the
	// base, so "?api_key=..." is both a credential in argv (readable from
	// process listings) and one the audit log, the dashboard and the
	// --plain and --json reports all echo whole. The token belongs in
	// --bearer or $TOKTOP_BEARER, which are never printed.
	if u.RawQuery != "" || u.ForceQuery {
		return errors.New("URL must not contain a query string; set --bearer or $TOKTOP_BEARER")
	}
	if u.Fragment != "" {
		return errors.New("URL must not contain a fragment")
	}
	return nil
}
