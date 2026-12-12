// Package ingest runs a tiny HTTP endpoint (loopback by default; --ingest
// can bind it wider) so agents, harnesses and scripts can push token-usage
// events that toktop renders live.
//
// One concern per file: server.go is the listener and the clock, endpoints.go
// the route table, middleware.go the chain every request passes, post.go the
// POST handler and the bounds on its body, stream.go the decode loop,
// event.go the wire format those decode into, and health.go the liveness
// probe.
package ingest

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
)

// Server accepts POST /v1/events (single object or newline-delimited stream)
// and GET or HEAD /healthz.
type Server struct {
	rec core.AgentRecorder
	// nowMu guards now, which every request goroutine reads through instant
	// and SetNow writes. Without it a SetNow after Serve started would race
	// the handler stamping the event in flight.
	nowMu sync.RWMutex
	now   func() time.Time // event stamps; defaults to time.Now. I/O deadlines stay wall-clock.
	// reqSeq names the requests that arrive without an X-Request-Id, so a
	// replay of the same requests mints the same ids. Zero value is ready.
	reqSeq  atomic.Uint64
	serveMu sync.Mutex
	served  bool
	srv     http.Server
	ln      net.Listener
	addr    string
	// hostGuard refuses a request whose Host names something other than the
	// loopback interface, and is nil when the listener was bound wider (an
	// explicit --ingest on a routable address), where the host is whatever
	// the operator's peers call it and no allowlist is right. Set in
	// newServer; nil on a Server built as a literal, which skips the check.
	hostGuard func(host string) bool
	// wildcardBind is true when the listener took the unspecified address:
	// it covers loopback too, so wrap applies the Host check to loopback
	// peers there while routable peers keep any Host.
	wildcardBind bool
	log          *slog.Logger
	// healthMu guards healthDegraded, the latch that keeps a probe running
	// every second from writing an audit line per check while the endpoint
	// refuses every event. A transition into saturation and the one back out
	// are logged; the steady state either way is not. Zero value is ready.
	healthMu       sync.Mutex
	healthDegraded bool
	// healthUnwritten latches the same way for a probe whose answer never
	// reached the prober. A peer that stopped reading costs one line per
	// episode, not one per check, and the latch is what makes the line
	// affordable the same way it is for the degraded crossing.
	healthUnwritten bool
	// Body bounds, fixed at construction. They were package vars the request
	// path read directly, which put mutable state on that path: every body
	// read and every error string read them while a test wrote them, and the
	// OpenAPI spec test wrote one against a live server. Per-server fields
	// written before Serve leave the handler goroutines reading an immutable
	// value, and a test that wants different bounds builds a different server.
	// The defaultBodyIdle and friends constants are what a zero field falls
	// back to, so they are defaults and not a second way to set a bound.
	// The keep-alive idle bound is not one of them: it never varied per
	// server, so it stays the package constant the http.Server is built with.
	// Absolute deadlines, so they stay on the wall clock and not on now.
	maxEventLifetime     time.Duration
	bodyIdleTimeout      time.Duration
	responseWriteTimeout time.Duration
}

// Body-bound defaults. Protocol limits rather than deployment tunables: a
// peer that stalls mid-body would otherwise pin an fd and a goroutine until
// the OS TCP timeout, and IdleTimeout does not apply mid-request. The absolute
// deadline caps total lifetime; each successful read extends the deadline up
// to that end, so slow-but-alive NDJSON streams keep working while silent ones
// are reaped. Tests shrink these per server, not per process.
const (
	defaultMaxEventLife = 10 * time.Minute
	defaultBodyIdle     = time.Minute
	// defaultResponseWrite bounds writing the status line and the tiny JSON
	// body after the request has been read. Without it a peer that stops
	// reading pins the handler goroutine until the OS TCP timeout.
	defaultResponseWrite = 30 * time.Second
)

// bodyBounds are the stream and answer deadlines a request runs under, with
// the defaults standing in for a Server built as a literal rather than
// through newServer. A zero here is a deadline already in the past, which
// would time out the first read and the first write before the peer had sent
// anything.
func (s *Server) bodyBounds() (life, idle, write time.Duration) {
	life, idle, write = s.maxEventLifetime, s.bodyIdleTimeout, s.responseWriteTimeout
	if life == 0 {
		life = defaultMaxEventLife
	}
	if idle == 0 {
		idle = defaultBodyIdle
	}
	if write == 0 {
		write = defaultResponseWrite
	}
	return life, idle, write
}

// idleTimeout reaps keep-alive connections that sit between requests. Without
// it a vanished peer holds an fd and a goroutine for the life of the dashboard.
// A peer that goes silent mid-body is a different bound: progressBody applies
// the server's bodyIdleTimeout per read and maxEventLifetime to the stream as
// a whole. The endpoint is localhost-bound by default but can be exposed via
// --ingest.
const idleTimeout = 2 * time.Minute

// readHeaderTimeout bounds a request's header read. A peer that opens a
// connection and sends nothing would otherwise hold a goroutine until
// IdleTimeout, long after it stopped doing anything.
const readHeaderTimeout = 5 * time.Second

// maxHeaderBytes is the request-header budget, below net/http's 1 MiB
// default. An event POST carries a short header, so the extra room would
// only be there for a peer sending something this endpoint does not read.
const maxHeaderBytes = 16 << 10

// New binds addr and returns a server that Serve will accept on. The listen
// happens here so Addr reports the actual bound port (including :0) before
// Serve runs.
func New(addr string, rec core.AgentRecorder) (*Server, error) {
	return newServer(addr, rec, logcfg.Logger())
}

func newServer(addr string, rec core.AgentRecorder, lg *slog.Logger) (*Server, error) {
	// A server with no recorder answers 202 for every event and shows none of
	// them, and /healthz still says ok. Refuse the construction instead, so
	// the caller reports it at startup rather than the endpoint looking fine
	// while every POST is discarded.
	if rec == nil {
		return nil, errors.New("ingest needs a recorder")
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	if lg == nil {
		lg = slog.New(slog.DiscardHandler)
	}
	s := &Server{rec: rec, now: time.Now, ln: ln, addr: ln.Addr().String(), log: lg}
	s.maxEventLifetime = defaultMaxEventLife
	s.bodyIdleTimeout = defaultBodyIdle
	s.responseWriteTimeout = defaultResponseWrite
	s.hostGuard = loopbackHostGuard(ln.Addr())
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok && tcp.IP != nil && tcp.IP.IsUnspecified() {
		s.wildcardBind = true
	}
	s.srv = http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		// net/http interpolates conn.RemoteAddr into panic and handshake
		// lines. That is the same peer address logcfg.Remote redacts: personal
		// data when --ingest is bound off loopback.
		ErrorLog: slog.NewLogLogger(logcfg.RedactHandler{Handler: lg.Handler()}, slog.LevelError),
	}
	return s, nil
}

// SetNow overrides the clock used to stamp events that arrive without a
// timestamp and to clamp stamps that sit far from arrival. It does not date
// any deadline: the read deadlines a POST arms around its body and the
// response write bound expire against sockets the OS owns and stay on wall
// time, so a pinned origin in the past does not reap every POST at its first
// read. Safe to call while Serve is running: the write is taken under the
// same lock every handler reads it under. Demo mode passes the simulated
// clock so harness POSTs stay on the seeded timeline.
func (s *Server) SetNow(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	s.nowMu.Lock()
	s.now = fn
	s.nowMu.Unlock()
}

func (s *Server) instant() time.Time {
	s.nowMu.RLock()
	fn := s.now
	s.nowMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

// Addr returns the actual bound address (useful when starting on :0).
func (s *Server) Addr() string { return s.addr }

// errServeInProgress is what a second concurrent Serve is refused with. A
// Server is built for one serve: its listener, request sequence and health
// latches all belong to that one.
var errServeInProgress = errors.New("ingest: already serving")

// Serve runs the ingest endpoint until Close. A Close from any goroutine is
// reported as a nil error, since that is how a run ends.
//
// A second Serve while the first is live is refused with
// errServeInProgress and starts nothing. http.Server.Serve accepts on the
// same listener from every goroutine that calls it, so two loops would
// divide one endpoint's requests between them: each accept loop's error
// handling and connection accounting interleave on one http.Server, a
// Close can return while the other loop still accepts, and a restart
// attempt after Close revives a listener the caller believes stopped. This
// is the claim internal/collector's Run takes, for the same reason and over
// the same kind of state. The claim is never released: a Server is built
// once per endpoint (newServer binds its listener), so a Serve after the
// first one returned is refused rather than reviving a closed listener.
//
// Any other failure ends the endpoint for good, so it is audited here rather
// than left to the caller: an accept error that only reached an ad hoc
// stderr write lost the level floor and the addr redaction every other ingest
// line has, and under the alt screen a feed that stops accepting is a feed
// that silently stops.
func (s *Server) Serve() error {
	s.serveMu.Lock()
	if s.served {
		s.serveMu.Unlock()
		return errServeInProgress
	}
	s.served = true
	s.serveMu.Unlock()
	err := s.srv.Serve(s.ln)
	if err == http.ErrServerClosed {
		return nil
	}
	if err != nil && s.log != nil {
		s.log.Error("toktop: ingest stopped",
			"addr", s.addr,
			"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
	}
	return err
}

// Close stops the endpoint and releases the listener. It is idempotent, and
// in-flight requests are dropped rather than drained: nothing posted to this
// endpoint outlives the process that receives it.
func (s *Server) Close() error {
	err := s.srv.Close()
	// Serve is the only path that tracks ln on the http.Server. Close
	// before Serve (or racing it) would otherwise leave the listen fd
	// bound until process exit.
	if s.ln != nil {
		if cerr := s.ln.Close(); cerr != nil && !errors.Is(cerr, net.ErrClosed) && err == nil {
			err = cerr
		}
	}
	return err
}
