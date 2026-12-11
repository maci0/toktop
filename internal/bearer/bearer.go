// Package bearer carries one process-wide optional Bearer token applied to
// engine HTTP requests (routers like OmniRoute require API keys even for
// model listing). The token is scoped: it rides requests only to
// destinations admitted via Allow, which callers reserve for endpoints the
// operator named explicitly (--add). Discovery probes a list of well-known
// localhost ports on spec, and whatever answers there is entitled to nothing,
// so a hostile listener on a scanned port cannot harvest a gateway API key
// that was never meant for it. Set once at startup, before discovery spawns
// goroutines.
//
// The package also owns the plumbing the polling and discovery clients share:
// the redirect policy they run under (CheckRedirect), which confines a chain
// to the origin it started on for the same reason, the one transport they
// share (EngineTransport, in transport.go), and the body handling that
// keeps a connection reusable (DrainAndClose, StatusError, in body.go). The
// probe client swaps in http.ErrUseLastResponse: a redirect it would time.
package bearer

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/maci0/toktop/internal/core"
	"golang.org/x/text/unicode/norm"
)

var (
	mu      sync.RWMutex
	tok     string
	allowed = map[string]bool{}
)

// Usable reports whether a token can be stored and sent as an Authorization
// header, applying the same rule Set does. It is what lets a caller name the
// credential as refused without having attempted to send it, so a record
// written before the token is installed cannot claim a token that Set would
// have turned down.
//
// tokenText is the one fold both sides apply: surrounding whitespace comes
// off, and a leading U+FEFF with it. TrimSpace does not remove the BOM
// (unicode.IsSpace reports false for it), so a token pasted from a Windows
// editor or saved by one starts with \ufeffsk-... and every request sent
// "Bearer \ufeffsk-..." and answered 401, with the startup line still
// reading bearer=set: nothing anywhere names the invisible prefix. The
// rest of the tree strips the same mark at every other text boundary
// (utf8BOM for transcript lines, SanitizeText for agent names); a token is
// no different, and a BOM-only token folds to empty, which sends nothing.
func tokenText(token string) string {
	return strings.TrimSpace(strings.TrimPrefix(token, "\ufeff"))
}

// Fold is tokenText exported for the readers that decide whether a token
// source carries a token at all. A TrimSpace-only reader here disagrees
// with Set about a BOM-only value: it reads non-blank, wins the precedence
// chain or claims bearer=set, and Set then folds it to empty and sends
// nothing. One fold, named beside the store it feeds, so the resolver and
// the blank-variable warnings cannot drift from Set again.
func Fold(token string) string { return tokenText(token) }

func Usable(token string) bool {
	return !strings.ContainsAny(tokenText(token), "\r\n")
}

// Set stores the token applied to allowed engine requests. Tokens containing
// CRLF or newline characters are refused to prevent HTTP header injection.
// A refusal is returned, not silently downgraded to "no token": an operator
// who supplied a credential must not watch every request come back 401
// without being told the credential was refused.
func Set(token string) error {
	token = tokenText(token)
	if !Usable(token) {
		return errors.New("bearer token contains CR or LF, refusing to send it as a header")
	}
	mu.Lock()
	tok = token
	mu.Unlock()
	return nil
}

// Allow admits one engine base URL as a token destination: every request
// bound for its origin may carry the Authorization header. Meant for
// endpoints the operator pointed at explicitly (--add); discovered or
// forwarded candidates never qualify. A base that yields no http/https
// origin is reported rather than skipped, since the operator authorized that
// destination and would otherwise get an unauthenticated 401.
func Allow(base string) error {
	o := origin(base)
	if o == "" {
		return fmt.Errorf("cannot derive an http origin from %q for bearer token use", base)
	}
	mu.Lock()
	allowed[o] = true
	mu.Unlock()
	return nil
}

// Apply sets the Authorization header when a token is configured and the
// request is bound for an allowed destination, and stamps the request's
// correlation id so the engine can join a toktop audit line to the request
// it answered. The stamp is unconditional: the id is not a credential, it
// admits nothing, and a request made without a token still benefits from
// the join. A request the caller already stamped keeps its own value, so a
// caller that names the logical operation across retries does not have the
// name replaced per attempt.
func Apply(req *http.Request) {
	StampCorrelation(req)
	mu.RLock()
	t := tok
	mu.RUnlock()
	if t == "" || !admits(req.URL) {
		return
	}
	req.Header.Set("Authorization", "Bearer "+t)
}

// StampCorrelation sets X-Request-Id on req when the caller has not stamped
// one, minting a fresh correlation id per request. It is the one minting
// site for outgoing engine requests, so a poll, a discovery scan and a probe
// generation each carry an id an engine log can be joined on, and a retry
// that rebuilds the request gets a new one rather than reusing the failed
// attempt's. The header is set directly rather than through a RoundTripper
// so a redirect chain carries the first request's id, the way the credential
// does. The id is hex from crypto/rand; when that read fails the request
// goes unstamped rather than failing over a correlation handle, the same
// fallback the probe's Idempotency-Key takes.
func StampCorrelation(req *http.Request) {
	if req == nil || req.Header == nil || req.Header.Get("X-Request-Id") != "" {
		return
	}
	if id := newCorrelationID(); id != "" {
		req.Header.Set("X-Request-Id", id)
	}
}

// CorrelationID is the X-Request-Id a response answers: the id
// StampCorrelation set on the request that produced it, read back off
// resp.Request. It is "" when nothing stamped the request, which is the
// answer every caller that renders a failure without one wants. The id is
// the join key into the engine's own log: StampCorrelation mints it "so an
// engine log can be joined on", and a failure line that never spells it
// leaves that join to timestamp guessing. Exported because
// internal/selfupdate spells it from outside this package on its non-200
// paths; RequestID is the same read off the request before a response.
func correlationID(resp *http.Response) string { return CorrelationID(resp) }

// CorrelationID is correlationID exported for callers outside this package
// that render a non-200 producer's own failure line (selfupdate).
func CorrelationID(resp *http.Response) string {
	if resp == nil || resp.Request == nil || resp.Request.Header == nil {
		return ""
	}
	return resp.Request.Header.Get("X-Request-Id")
}

// RequestID is the X-Request-Id the request itself carries: the id
// StampCorrelation set on it, readable before any response exists. It is
// "" when nothing stamped the request. A transport failure (connection
// refused, timeout, reset) answers with no response at all, and a wrapped
// transport error's text never spells the stamped id, so the join key
// minted to reach the engine side of the failure is lost exactly on the
// failures an operator is most likely hunting: did the request reach the
// engine, and what did it log under this id in the seconds before the
// socket died? RequestID spells it, in the same "(request %s)" form
// StatusError takes, so one join key reads the same whatever the failure
// mode.
func RequestID(req *http.Request) string {
	if req == nil || req.Header == nil {
		return ""
	}
	return req.Header.Get("X-Request-Id")
}

// RequestSuffix renders id as the "(request %s)" tail a failure line
// carries, or "" when there is no id to spell. It is the one rendering
// both the non-200 path (StatusError) and the transport path share, so
// the correlation id reads identically in either failure mode.
func RequestSuffix(id string) string {
	if id == "" {
		return ""
	}
	return fmt.Sprintf(" (request %s)", id)
}

func newCorrelationID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// CheckRedirect is the redirect policy for every engine request, so it carries
// both the credential rule and the destination rule.
//
// A hop off the original origin is refused rather than followed. Every engine
// request starts from an address nobody authenticated as a toktop peer: a
// scanned loopback port, or a port forwarded over ssh from a remote host the
// operator merely wants to watch. Answering a poll with a redirect would make
// that listener a confused deputy, turning a read of 127.0.0.1:8080 into a
// request to any URL the operator's host can reach, including cloud instance
// metadata and services on the operator's LAN, and surfacing the answer in the
// dashboard. Confining the chain to one origin also covers the https to http
// downgrade the origin comparison treats as a different origin, so no engine
// token is ever sent in cleartext to a hop that chose the scheme.
//
// The Authorization header needs no stripping for the same reason: a hop that
// leaves the origin is never made, and a hop within it lands on the origin
// Apply already admitted or already refused. The hop count stays capped.
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) == 0 {
		// No request to redirect away from, so there is no origin to leave.
		// net/http never calls this with an empty chain; it is here so a
		// direct caller cannot index an empty slice to find out.
		return nil
	}
	from, to := originOf(via[0].URL), originOf(req.URL)
	if to == "" {
		return fmt.Errorf("refusing redirect from %s to a non-http destination", from)
	}
	if from != to {
		return fmt.Errorf("refusing redirect from %s to %s", from, to)
	}
	return nil
}

func admits(u *url.URL) bool {
	o := originOf(u)
	if o == "" {
		return false
	}
	mu.RLock()
	defer mu.RUnlock()
	return allowed[o]
}

func origin(raw string) string {
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil {
		return ""
	}
	return originOf(u)
}

// originOf renders a URL's scheme://host:port identity. Both sides of the
// comparison go through it, so spelling differences (default port, host
// case, IPv6 brackets) collapse. The host is case-folded (FoldCase, the
// fold strings.EqualFold and remote.foldHost compare by and the one
// core.EndpointKey keys by), not ASCII-folded: a host label that carries
// an IDN in U-label form folds its accented capitals only there, so
// "CAFÉ.example" admitted under "café.example" still matched nothing and
// the token stayed home. Simple folding keeps the distinctions a full
// mapping erases — U+0130 stays itself, SS stays itself — so no label
// reaches an entry by a mapping its producer never wrote, which is the
// one direction a wrong fold must not err in. A trailing dot is the DNS
// root and names the same host (remote.foldHost drops it for the same
// reason): without the fold an admitted "http://example.com/" never
// matched a request to "http://example.com.:8080", and the token stayed
// home behind a 401 that blamed the key.
func originOf(u *url.URL) string {
	if u == nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	port := core.CanonicalPort(u.Port())
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		default:
			port = "80"
		}
	}
	host := core.FoldCase(norm.NFC.String(strings.TrimSuffix(u.Hostname(), ".")))
	return u.Scheme + "://" + net.JoinHostPort(host, port)
}
