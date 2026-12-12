package ingest

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
)

// routes builds the served handler: the endpoint table behind the security
// headers, the request id and the 404/405 guards. Kept apart from newServer
// so a test drives the same chain the listener runs, not a hand-built
// approximation of it.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	for _, e := range ingestEndpoints {
		mux.HandleFunc(e.primary()+" "+e.path, func(w http.ResponseWriter, r *http.Request) {
			e.handle(s, w, r)
		})
	}
	return s.wrap(mux)
}

type ctxRequest struct{}

// requestState carries the counts a request accumulated, so a panic after
// some events were recorded still reports how many the feed actually took.
type requestState struct {
	id       string
	accepted int
	stored   int
}

func setSecurityHeaders(h http.Header) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
}

// loopbackHost returns whether host names this machine over loopback:
// a loopback literal, localhost, or a name under the reserved .localhost
// suffix. Shared by the loopback-bind guard and the wildcard-bind peer guard.
func loopbackHost(host string) bool {
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, "]"), "[")
	if name == "" {
		return false
	}
	if ip := net.ParseIP(name); ip != nil {
		return ip.IsLoopback()
	}
	// The name form a browser or a curl on the same box uses for this
	// endpoint. Folded ASCII over NFC, the way every other host
	// comparison in the tree folds one: localhost is an ASCII literal and
	// strings.ToLower would also fold runes whose lowercase form is
	// ASCII, so a U+212A in the name would satisfy a compare the operator
	// never wrote.
	// The trailing dot is the fully-qualified spelling of the same
	// name, trimmed the way endpoints.localHost trims it, so a sender
	// naming localhost. reaches the same endpoint as localhost.
	folded := core.FoldASCII(norm.NFC.String(strings.TrimSuffix(name, ".")))
	return folded == "localhost" || strings.HasSuffix(folded, ".localhost")
}

// loopbackHostGuard returns the Host check for a listener bound to ln, or nil
// when the listener is not loopback-only.
//
// The Origin check in handlePost stops a page on another site from forging
// rows into the feed, and DNS rebinding defeats it: a page that resolves its
// own name to 127.0.0.1 for one fetch is same-origin with this endpoint, so
// the browser sends no Origin at all and the request sails past the guard. The
// Host header is what a rebound request still carries, and it carries the
// attacker's name, so this is the check that closes it.
//
// Only a loopback listener gets one. A --ingest bound to a routable address is
// reached under whatever name the operator's peers use for the box, and an
// allowlist there would refuse the very traffic the operator asked for; that
// bind is already the state main warns about, and the rebinding page reaches
// it only through the loopback interface anyway.
func loopbackHostGuard(addr net.Addr) func(string) bool {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || !tcp.IP.IsLoopback() {
		return nil
	}
	// A listener bound to the wildcard reports a nil IP, and IsLoopback is
	// false for it, so this covers only an explicit loopback bind.
	return loopbackHost
}

// loopbackPeerHostGuard reports whether a request arriving over the
// wildcard listener from a loopback peer names another host. A wildcard
// bind listens on loopback too, so returning nil there left the rebound
// request (attacker Host, no Origin, loopback peer) unguarded while an
// explicit 127.0.0.1 bind refused it. Routable peers keep any Host, so
// the operator's peers still reach the endpoint under their own name.
func loopbackPeerHostGuard(remoteAddr, host string) bool {
	if !peerIsLoopback(remoteAddr) {
		return true
	}
	return loopbackHost(host)
}

func peerIsLoopback(remoteAddr string) bool {
	h, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		h = remoteAddr
	}
	h = strings.TrimSuffix(strings.TrimSuffix(h, "]"), "[")
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// wrap is the single ingest handler: security headers, request id, panic
// recover, and the 404/405 rejections with their audit lines. Both come
// from the endpoint table, so the 404 lists exactly what is served and a 405
// names the methods the path takes. A request that passes both guards is
// logged by its own handler, which knows the counts.
func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w.Header())
		id := s.incomingRequestID(r)
		w.Header().Set("X-Request-Id", id)
		state := &requestState{id: id}
		r = r.WithContext(context.WithValue(r.Context(), ctxRequest{}, state))

		// Every answer this chain writes is bounded, and the bound is cleared
		// on the way out. handlePost re-arms before its own answers (its
		// audit line names a refused arm, and so does this chain's, below);
		// the rejections decided here --
		// 403/404/405 and the recovered panic -- are writes too, and a peer
		// that stops reading one would otherwise pin this goroutine to the
		// OS TCP timeout. Clearing matters as much as arming: net/http only
		// clears the deadline after the handler that set one through
		// ResponseController on the success path, so a rejected POST that
		// armed and left it armed handed the next request on the keep-alive
		// connection an already-expired write deadline.
		_, _, writeBound := s.bodyBounds()
		rc := http.NewResponseController(w)
		// A refused arm leaves the rejections below unbounded (a peer that
		// stops reading pins this goroutine to the OS TCP timeout), so the
		// refusal rides each audit line the way handlePost's arm failure
		// does, rather than being dropped here.
		var writeArm []any
		if aerr := rc.SetWriteDeadline(time.Now().Add(writeBound)); aerr != nil {
			writeArm = []any{"write_deadline_unarmed", logcfg.RedactedField(aerr.Error(), logcfg.FieldCap)}
		}
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()

		// The request duration rides the server's clock, not the wall clock:
		// in demo mode SetNow holds the simulated timeline, so a harness
		// POST's audit line replays with the timeline's duration (zero while
		// the clock stands) instead of however long the process took. The
		// write deadline above stays wall-clock — it expires against a
		// socket the OS owns, not against the timeline.
		start := s.instant()
		defer func() {
			recov := recover()
			if recov == nil {
				return
			}
			if recov == http.ErrAbortHandler {
				panic(recov)
			}
			// The recovered value and the stack are the only two audit payloads
			// in this package that reach the line untrimmed. Every other sink
			// here folds a home into "~" and clips to a snippet, because the
			// audit stream outlives the run and gets pasted into issues. A
			// panic is the one place this process quotes text it did not
			// author: the handlers below decode event fields off the wire, so
			// a panic raised while holding one carries whatever the sender
			// wrote, and a stack frame names the file and line it unwound
			// through. Folding both is what keeps an account name out of a log
			// line that a bug report would carry with it. The fold is the
			// sender's, not the local one: a frame is a path on the machine
			// that built the binary, and the recovered value is whatever
			// account the poster named.
			s.logRequest(r, state.id, http.StatusInternalServerError, state.accepted, state.stored, core.Age(s.instant(), start),
				foldSenderHome(core.Snippet([]byte(fmt.Sprintf("panic: %v", recov)))),
				append([]any{"stack", logcfg.Field(foldSenderHome(string(debug.Stack())), 2048)}, writeArm...)...)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}()

		// Ahead of the routing table, not after it: a rebound request must
		// learn nothing about what this endpoint serves, so the 404's
		// endpoint list and the 405's Allow header are both downstream of
		// this. It sits ahead of the method guard too, since only the POST
		// handler reads the Origin header and putting it here is what
		// covers /healthz as well.
		if (s.hostGuard != nil && !s.hostGuard(r.Host)) || (s.wildcardBind && !loopbackPeerHostGuard(r.RemoteAddr, r.Host)) {
			http.Error(w, "host is not this machine; refusing a request addressed to another name", http.StatusForbidden)
			s.logRequest(r, id, http.StatusForbidden, 0, 0, core.Age(s.instant(), start), "host refused", writeArm...)
			return
		}
		// The guard resolves the escaped path the mux matches on, not r.URL.Path
		// alone: an escaped spelling of a served path ("/v1%2fevents") decodes to
		// the served path for the mux but stays escaped in a hand-built URL.Path
		// (only RawPath carries the escape), and over the wire URL.Path is
		// already decoded while RawPath keeps the escape -- so guarding on either
		// one alone answers the mux's bare "404 page not found", no endpoint
		// list and a second error envelope, where the plain spelling answers the
		// one-line reason. escapedPath agrees with the mux on both shapes.
		e, known := lookupEndpoint(escapedPath(r))
		if !known {
			msg := notFoundMessage()
			http.Error(w, msg, http.StatusNotFound)
			s.logRequest(r, id, http.StatusNotFound, 0, 0, core.Age(s.instant(), start), msg, writeArm...)
			return
		}
		// The mux would answer a wrong method with the same status and Allow
		// header, but a body that names no method. Answering here keeps both
		// rejections in one error envelope: a plain-text line the caller can
		// act on, the way the 404 names the endpoints.
		if !e.serves(r.Method) {
			w.Header().Set("Allow", e.allow())
			msg := fmt.Sprintf("method not allowed; %s accepts %s, not %s", e.path, e.allow(), r.Method)
			http.Error(w, msg, http.StatusMethodNotAllowed)
			// The reason the caller was given, not a label naming the class of
			// it. handlePost logs its rejections the same way, so a harness
			// whose POST was refused could quote a line that named neither
			// which path was misspelled nor which methods it takes: the 404
			// body lists both endpoints, and the operator read a line that
			// said neither.
			s.logRequest(r, id, http.StatusMethodNotAllowed, 0, 0, core.Age(s.instant(), start), msg, writeArm...)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// escapedPath is the path the guard looks a request up by, resolved the way
// the mux resolves it: per segment. The mux decodes each segment, so
// "/v1/%65vents" is the served path and "/v1%2fevents" -- one segment whose
// escape decodes to a slash -- is not, and guarding on the whole decoded path
// lets the second spelling past the guard to the mux's bare "404 page not
// found" while the first is refused. Resolving segment by segment makes the
// guard and the mux agree on every spelling: known iff a served path's
// segments decode to the request's segments. A request built by hand with no
// RawPath (Path already decoded, the over-the-wire shape) resolves per
// segment the same way, so both shapes take the one-line answer.
func escapedPath(r *http.Request) string {
	raw := r.URL.EscapedPath()
	if raw == "" {
		raw = r.URL.Path
	}
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "/")
	for i, seg := range parts {
		if p, err := url.PathUnescape(seg); err == nil {
			parts[i] = p
		}
	}
	joined := strings.Join(parts, "/")
	// A segment whose escape decodes to a slash ("v1%2fevents" -> "v1/events")
	// rejoins into a served spelling the mux never matches on, one segment
	// against two: returning the raw spelling keeps the lookup unknown, so
	// the guard answers the one-line 404 instead of passing the request to
	// the mux's bare one. Only a spelling whose decoded segments are a served
	// path's segments, count for count, is one the mux serves.
	for _, e := range ingestEndpoints {
		want := strings.Split(e.path, "/")
		if len(parts) != len(want) {
			continue
		}
		match := true
		for i := range want {
			if parts[i] != want[i] {
				match = false
				break
			}
		}
		if match {
			return joined
		}
	}
	return raw
}

// traceParentID returns the trace id a sender's W3C traceparent names, or
// "" when it sent none (or one that does not parse). Only the trace id is
// carried onto the access line: it is the join key into the sender's trace
// backend, and the flags and parent span id add nothing to an operator
// pivoting from this log line. The value is hex by construction (validated
// below before it is logged), so no fold or cap is needed for characters
// outside [0-9a-f]; an all-zero trace id is the W3C "invalid" sentinel and
// is treated as absent.
func traceParentID(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("Traceparent"))
	if v == "" {
		return ""
	}
	parts := strings.Split(v, "-")
	if len(parts) < 3 {
		return ""
	}
	id := parts[1]
	if len(id) != 32 {
		return ""
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return ""
		}
	}
	if strings.Trim(id, "0") == "" {
		return ""
	}
	return id
}

// maxRequestID bounds the request id this endpoint echoes and logs. The
// sender's value is single-lined and capped here, so a long or control-laden
// header cannot ride into the audit line or the answer's headers. A sender
// that sends more than this gets the first maxRequestID characters back
// rather than its own value, so the cap is stated in the README.
const maxRequestID = 64

// incomingRequestID is the caller's own id when it sent one, and a counter
// derived name when it did not. The counter is per server and starts at one,
// so a request sequence replayed against a fresh server produces the same
// transcript twice: the ids land in the answer's headers and in the audit
// line, and a run that cannot be replayed cannot be diffed against a
// baseline. The id is a correlation handle, not a secret, and it is minted
// only when the sender supplied nothing to correlate against. The toktop-
// prefix marks an id this run minted rather than one the sender echoed.
func (s *Server) incomingRequestID(r *http.Request) string {
	// The home fold, not the audit handler's: a sender on another host
	// names a path under its own $HOME, and the id is echoed in the response
	// header and written to the audit line, which outlives the run. The
	// event id from the same sender is folded for the same reason
	// (eventFromWire).
	if v := logcfg.Field(foldSenderHome(r.Header.Get("X-Request-Id")), maxRequestID); v != "" {
		return v
	}
	return fmt.Sprintf("toktop-%012d", s.reqSeq.Add(1))
}

// requestID is the id this request is answered and logged under: the one the
// wrap chain stamped into its context, or one minted now for a handler
// driven outside that chain.
func (s *Server) requestID(r *http.Request) string {
	if state, ok := r.Context().Value(ctxRequest{}).(*requestState); ok && state.id != "" {
		return state.id
	}
	return s.incomingRequestID(r)
}

// logRequest writes the one audit line a finished request produces, success
// and rejection alike. accepted counts events decoded off the wire, stored how
// many the feed took: a replayed POST after a lost 202 differs from a first
// send only in stored.
//
// A Server built as a literal rather than through newServer carries no logger
// (newServer substitutes a discarding one for a nil argument), so the nil
// check is what keeps such a handler from panicking on its first request.
func (s *Server) logRequest(r *http.Request, reqID string, status, accepted, stored int, d time.Duration, errMsg string, extra ...any) {
	if s.log == nil {
		return
	}
	// The sender's home fold, the note's and the request id's: the path is
	// sender-shaped text like any other, and a client addressing a path it
	// read off its own file system (a webhook target, a debug URL) writes the
	// account that owns $HOME into a 404 line. The audit log is the copy that
	// outlives the run and gets pasted into an issue.
	attrs := []any{
		"req", reqID,
		"method", logcfg.Field(r.Method, 16),
		"path", logcfg.Field(foldSenderHome(r.URL.Path), 64),
		"remote", logcfg.Remote(r.RemoteAddr),
		"status", status,
		"accepted", accepted,
		"stored", stored,
		"duration", d.Round(time.Microsecond),
	}
	// A sender carrying a W3C traceparent (an otel-instrumented agent
	// gateway, a tracing proxy) gets its trace id on the access line,
	// so this request pivots to that trace and back without a second
	// system to join on. Absent when the sender sent none: a blank
	// field on every line is noise, and the req id above already
	// correlates the request itself.
	if tp := traceParentID(r); tp != "" {
		attrs = append(attrs, "traceparent", tp)
	}
	if errMsg != "" {
		attrs = append(attrs, "error", logcfg.Field(errMsg, logcfg.FieldCap))
	}
	attrs = append(attrs, extra...)
	level := slog.LevelInfo
	switch {
	case status >= 500:
		level = slog.LevelError
	case status >= 400 || errMsg != "":
		level = slog.LevelWarn
	}
	s.log.Log(r.Context(), level, "toktop: ingest", attrs...)
}

type statusWriter struct {
	http.ResponseWriter
	status int
	err    error
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		w.err = err
	}
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
