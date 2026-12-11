// Package probe fires small streaming generations at backends to measure
// time-to-first-token and decode throughput the way clients experience it.
//
// One concern per file: probe.go is the request, the budgets that bound a
// generation, and the HTTP handling both dialects share, ollama.go the Ollama
// dialect, openai.go the OpenAI-compatible one, model.go the choice of which
// model to ask, refusal.go the endings that mean no model answered at all
// rather than a turn that measured short.
package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/maci0/toktop/internal/bearer"
	"github.com/maci0/toktop/internal/core"
)

var client = &http.Client{
	Timeout:   30 * time.Second,
	Transport: bearer.EngineTransport(),
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// probeTokens sizes a probe: a few dozen tokens are plenty to time
// first-token latency and decode rate without turning a benchmark into an
// unbounded generation. The request asks the engine to stop there; the
// client also stops reading once this many content or reasoning frames have
// arrived, because some gateways ignore max_tokens/num_predict and would
// otherwise generate (and bill) until the HTTP timeout.
const probeTokens = 32

// probeSeed pins sampling so repeat probes of one engine measure the same
// generation rather than a fresh draw each wave: a regression in tok/s is
// otherwise indistinguishable from sampling noise. The reasoning shape
// drops it with temperature, since a model refusing sampling values
// refuses seed the same way.
const probeSeed int64 = 0

// probeTemp is the probe temperature. It must be 0: a seed alone does not pin
// sampling on every engine (some ignore seed, some honor it only at temp 0),
// so a non-zero temperature left most probes drawing fresh samples each
// wave and tok/s noise masquerading as regressions. Greedy decoding at a
// pinned seed is one draw. The reasoning shape drops it with the seed,
// since a model refusing sampling values refuses both the same way (see
// openaiBody).
const probeTemp = 0.0

// probeTokenTrust is the highest engine-reported eval_count /
// completion_tokens we believe. Tokenizers can overshoot the request a
// little; a billion-token usage field is junk that would poison tok/s.
const probeTokenTrust = probeTokens * 4

// probeContentBytes is a second hang-up: frame counting treats each
// SSE/NDJSON content payload as one token, so a gateway that dumps a huge
// delta in one frame would otherwise keep the connection open (and keep
// billing) until the HTTP timeout. 32 bytes per requested token is a floor,
// not a guarantee: a multibyte or base64-wrapped 32-token reply can exceed
// it, and hanging up early is the safe direction.
const probeContentBytes = probeTokens * 32

// evalDurationBandDiv sets the floor of the band a scaled engine-reported
// decode duration must land in, as a divisor of the measured round trip.
// Generation dominates a probe, so a correct reading is not a rounding error
// of the exchange; 4 keeps a genuine tail-light decode (short prompt, small
// max_tokens) from being rescaled away.
const evalDurationBandDiv = 4

// maxEvalDuration is the longest decode an engine can honestly report. A probe
// asks for probeTokens (32) of it, so a reading past this is a malformed count
// rather than a slow host, and fitEvalDuration's fallback (the measured round
// trip) describes it better than the value does.
const maxEvalDuration = 24 * time.Hour

// probeFrameMax is the third hang-up, and the only one the other two cannot
// supply. Token and byte budgets count what the engine *generated*: an engine
// that emits frames carrying no content and no reasoning trips neither, so a
// keepalive stream, a role-only first frame, or a gateway replaying empty
// choices holds the generation open, and the generation is billed, until the
// 30s client timeout. A probe needs 32 of content, so a window this wide is
// several times any well-formed stream, and reaching it without a single token
// means the exchange is not going to produce one.
const probeFrameMax = 512

// probeLineMax is the largest SSE/NDJSON frame we will buffer, and the cap on
// a whole non-stream body. probeStreamMax (128 KiB) bounds a streamed body
// overall. A 32-token completion plus wrapper JSON is hundreds of bytes; a
// megabyte line is the engine ignoring the cap in one shot, and
// bufio.Scanner only applies the hang-up after the line is fully read.
const probeLineMax = 16 << 10

const probeStreamMax = 128 << 10

// probeBufInit is the bufio fill size for a stream scan. A frame is a few
// hundred bytes, so a small buffer is read a few times per stream and never
// held for the whole response.
const probeBufInit = 4 << 10

// utf8BOM is the byte-order mark a stream may open with; see trimStreamSpace.
var utf8BOM = []byte{0xef, 0xbb, 0xbf}

// trimStreamSpace trims the ASCII whitespace an SSE line carries (space,
// tab, CR) by byte, for the per-frame trim both stream loops pay.
// bytes.TrimSpace decodes a rune at each end of every frame to reach the
// same tests; a frame's edge bytes are ASCII in every well-formed stream,
// and a multi-byte edge has no ASCII whitespace there either way, so the
// answer matches on the bytes these loops read.
func trimStreamSpace(b []byte) []byte {
	// One leading BOM (a Windows-hosted engine prefixing its stream with
	// UTF-8 BOM) is not whitespace and would otherwise reach the JSON
	// decoder on the first frame and fail the whole probe.
	b = bytes.TrimPrefix(b, utf8BOM)
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

const promptText = "Count from one to twenty as words."

// retryAfterDefault is the floor for 429/503 backoff. A missing or tiny
// Retry-After must not disable the cap: the next --probe tick would otherwise
// POST again immediately against an overloaded or billed gateway.
const retryAfterDefault = 15 * time.Second

// retryAfterMax caps engine-supplied Retry-After. A hostile header must not
// silence probes for hours.
const retryAfterMax = 5 * time.Minute

// retryAfterNotFound is the backoff on a 404 from the generation endpoint. A
// 404 there means the probed model id no longer resolves (unloaded, renamed,
// deleted) -- a state that does not heal in seconds and that the poll path
// would otherwise keep re-offering to every 10s auto-probe tick, each one a
// billed POST against a gateway. It reuses the same floor as a missing
// Retry-After, so the cadence stays bounded even when the poll listing has
// not caught up yet. The status stays exposed via Err, so a stale listing
// still names why probes stopped.
const retryAfterNotFound = retryAfterDefault

// retryAfterAuth is the backoff on a 401 or 403 from the generation endpoint.
// A missing or revoked credential is no more a seconds-long state than a dead
// model id, and the bearer token is process-wide and set once at startup, so
// no retry inside this run can heal it: without the backoff the 10s
// auto-probe tick re-POSTs the same refused generation for the life of the
// run, each one a request a gateway counts whether or not it generates. The
// status stays exposed via Err, so a wrong key still names why probes
// stopped, and the manual 'p' wave is not gated by it.
const retryAfterAuth = retryAfterDefault

// retryAfterBadRequest is the backoff once every request shape has been
// refused with 400/422. A shape walk exhausting means the request itself is
// wrong for this engine/model -- a state no cadence heals -- and without the
// backoff the --probe tick re-POSTs the whole walk (up to four requests,
// each counted by a billed gateway) every ProbeBackendGap for the life of
// the run, the same spend multiplier the 404 and 401/403 floors above close
// for their statuses. The status stays exposed via Err, and the manual 'p'
// wave is not gated by it.
const retryAfterBadRequest = retryAfterDefault

// probeClock is the clock the Retry-After date form is measured against and
// the clock every sample is stamped with. The generation's own elapsed time
// (from the monotonic start below) stays on the wall clock (real I/O): it is
// a duration the operator ran, not a position on the run's timeline. The
// Retry-After date form and the sample stamp, by contrast, are positions on
// the timeline, so a replay stepped on a seeded timeline computes the same
// backoff and the same stamp instead of a wait or an instant from whenever
// the process ran. The collector stamps its waves on its own clock too, and
// hands that clock here via SetNow, so both land on one timeline.
var probeClock = core.NewClock()

// SetNow overrides the clock the Retry-After date form is measured against
// and samples are stamped with, restoring the wall clock on a nil func.
// Safe before a wave.
func SetNow(fn func() time.Time) { probeClock.Set(fn) }

// Request is one generation to measure: which engine dialect to speak, where
// it lives, and the model to ask for. An empty Model is refused by Run.
type Request struct {
	Kind  string // core.KindOllama | openai-compatible kinds
	Base  string
	Model string
}

// Run performs one probe and returns its sample (OK=false with Err set on failure).
func Run(ctx context.Context, r Request) core.ProbeSample {
	r.Model = capModel(r.Model)
	s := core.ProbeSample{At: probeClock.Now(), Addr: r.Base, Model: r.Model}
	if r.Model == "" {
		// An empty id makes some engines load a default model (VRAM and,
		// on a billed gateway, tokens). Refuse rather than POST.
		s.Err = "no model"
		return s
	}
	if skipProbeModel(r.Model) {
		// Embedding/rerank ids take no prompt tokens and report no decode
		// rate, so a generation POST to one is billed spend for a number
		// that cannot exist. SelectModel already skips them; refusing
		// here too keeps the guard at the call site itself, so no caller
		// handing Run an engine-supplied id can spend on one.
		s.Err = "not a generation model"
		return s
	}
	start := time.Now()
	var (
		ttft    time.Duration
		tokens  int
		evalDur time.Duration
		err     error
	)
	// One key for this logical generation, minted before either dialect
	// POSTs: a shape walk or a gateway-front retry of the same probe
	// re-presents the same key, so the gateway can dedup a generation
	// whose first attempt billed before its response was lost. See
	// newProbeKey.
	idemKey := newProbeKey()
	if r.Kind == core.KindOllama {
		tokens, evalDur, ttft, err = probeOllama(ctx, r, start, idemKey)
	} else {
		tokens, ttft, err = probeOpenAI(ctx, r, start, idemKey)
	}
	total := time.Since(start)
	if err != nil {
		// Folded for the same reason collector.foldErr folds an engine
		// error: the text is engine-supplied and can echo a model or
		// config path under the operator's home, and the sample reaches
		// the frame and both reports, which are meant to be pasteable.
		// Snippet bounds it too, since a decoder error embeds the whole
		// offending literal.
		s.Err = core.Snippet([]byte(core.RedactHome(err.Error())))
		var se *httpStatusError
		if errors.As(err, &se) {
			s.RetryAfter = se.after
		}
		return s
	}
	// Windows clocks tick coarsely; instant local servers can land the whole
	// exchange inside one tick. Fall back to full-duration accounting.
	if ttft <= 0 {
		ttft = total
	}
	s.OK = true
	s.Tokens = tokens
	s.TTFTms = float64(ttft) / float64(time.Millisecond)
	// fitEvalDuration returns 0 when no scaling of the reported value is
	// believable, so the divisor is taken from the result rather than from
	// evalDur: dividing by that zero would store +Inf as the rate.
	evalDur = fitEvalDuration(evalDur, total)
	// SatTokPS: every divisor above is positive but can be a single clock
	// tick (128 trusted tokens over a 1ns decode window reads 1.28e11 tok/s),
	// and the rate is stored and rendered verbatim, like the engine gauges
	// classify already saturates at the same ceiling.
	switch {
	case evalDur > 0:
		s.TokPS = core.SatTokPS(float64(tokens) / evalDur.Seconds())
	case total > ttft && tokens > 0:
		s.TokPS = core.SatTokPS(float64(tokens) / (total - ttft).Seconds())
	case tokens > 0 && total > 0:
		s.TokPS = core.SatTokPS(float64(tokens) / total.Seconds())
	}
	return s
}

// nanoseconds converts a wire-reported count of nanoseconds to a Duration.
// A value outside the int64 nanosecond range, or a negative one, is not a
// duration: multiplying it would wrap into a plausible-looking number, and
// fitEvalDuration would then rescale that into the plausible band and report
// a throughput the engine never claimed. A value beyond maxEvalDuration is
// representable but no decode ran that long, so it returns zero and sends the
// caller to its wall-clock measurement.
func nanoseconds(n int64) time.Duration {
	if n <= 0 || n > int64(maxEvalDuration/time.Nanosecond) {
		return 0
	}
	return time.Duration(n) * time.Nanosecond
}

// fitEvalDuration normalizes the engine-reported eval_duration against the
// round trip we just measured wall-clock. The field is a bare integer with no
// unit on the wire; Ollama sends nanoseconds, but llama.cpp-derived and
// several gateway builds send microseconds or milliseconds, which reads
// 1000x or 1e6x slow. Generation dominates a probe, so the honest reading
// lands in the upper part of the measured exchange: take the finest unit whose
// scaling lands in that band.
//
// When the reported value is longer than the whole round trip, the raw
// nanosecond reading is the best one left (a fast local engine can
// legitimately report longer than the HTTP exchange around it). When every
// scaling is shorter than the band instead, the value is implausibly small in
// every unit: a decode that finishes more than four times faster than the
// request that carried it is a queued or proxied request, not a fast engine,
// and keeping the raw figure would read a microsecond report as nanoseconds
// and report throughput thousands of times too high. Refusing it leaves the
// caller on the wall-clock measurement it would use anyway.
func fitEvalDuration(reported, total time.Duration) time.Duration {
	if reported <= 0 || total <= 0 {
		return reported
	}
	lo := total / evalDurationBandDiv
	for _, unit := range []time.Duration{1, time.Microsecond, time.Millisecond} {
		if unit > 1 && reported > time.Duration(math.MaxInt64/int64(unit)) {
			continue // the rescaling would overflow
		}
		if scaled := reported * unit; scaled >= lo && scaled <= total {
			return scaled
		}
	}
	if reported > total {
		return reported
	}
	return 0
}

// overBudget reports that the client has seen enough generation to hang up.
// Frame count catches engines that ignore max_tokens one token at a time;
// byte count catches a single huge delta that would count as one frame; the
// raw frame count catches a stream that carries neither, which the other two
// cannot see. frames is every line the scanner yielded, not just the decoded
// ones: a keepalive the frame parser discards is still a billed round trip.
func overBudget(tokens, contentBytes, frames int) bool {
	return tokens >= probeTokens || contentBytes >= probeContentBytes || frames >= probeFrameMax
}

// resolveTokens picks a probe's token count. Engine-reported usage is
// preferred when it sits in a plausible band around the requested
// generation; anything outside is ignored in favour of content frames
// actually observed. Observed counts are capped at probeTokens because
// the client stops reading there.
func resolveTokens(observed, reported int) (tokens int, trustReported bool) {
	if observed <= 0 {
		return 0, false
	}
	if reported > 0 && reported <= probeTokenTrust {
		return reported, true
	}
	if observed > probeTokens {
		return probeTokens, false
	}
	return observed, false
}

// streamReadErr maps a scanner/body error onto a probe outcome. A cancelled
// caller's context is a real failure (shutdown must not mint a sample). A
// mid-stream drop after at least one token still yields a timed sample:
// hanging up is how we bound engines that ignore max_tokens, and a client
// timeout would otherwise throw away TTFT already measured. The same is true of
// a hang-up the client chose itself, which the transport reports as a
// truncation: without hungUp the deliberate close reads as the engine dying
// mid-generation, and a tokenless stream the client bounded on frame count
// would be filed as a broken engine instead of one that never answered.
func streamReadErr(ctx context.Context, err error, tokens int, hungUp bool) error {
	if err == nil {
		return nil
	}
	if ctx.Err() == nil && (hungUp || tokens > 0) {
		return nil
	}
	return scanErr(err)
}

// errFrameTooLong is the Go spelling bufio.Scanner uses when a line is longer
// than the buffer it was given, and the one line-length hang-up out of the
// three the client installs can still reach. The other two (token and byte
// budgets) are counted as frames arrive, so a frame at all of probeLineMax is
// the one the engine produces when it ignores max_tokens and answers with a
// single oversized delta. That is a billing shape, not a broken engine, and the
// raw Go string names neither: the operator reading "token too long" on a
// gateway that is working perfectly has no way to tell a misbehaving gateway
// from a dead one.
const errFrameTooLong = "token too long"

// scanErr names a scanner failure in terms of the engine's behaviour rather
// than the reader's. Every other scanner error is passed through unchanged —
// it is already an engine message or a transport failure, and rewriting it
// would lose what it said — so this is the one line-length diagnosis, not a
// general one.
func scanErr(err error) error {
	if err != nil && strings.Contains(err.Error(), errFrameTooLong) {
		return fmt.Errorf("engine ignored the %d-token cap and sent one frame over %d bytes",
			probeTokens, probeLineMax)
	}
	return err
}

// engineErrorText bounds a recognized engine error. The engine chooses the
// text, and ProbeSample keeps the last 128 samples, so an uncapped message is
// unbounded memory held across a poll cycle and an arbitrarily wide line at
// render time. core.ClampField is the cap; the unrecognized-junk path below
// gets terminal sanitization from core.Snippet instead.
func engineErrorText(s string) string {
	return core.ClampField(core.SingleLine(s), core.SnippetCap)
}

// newProbeKey mints the Idempotency-Key for one logical probe generation:
// 16 random bytes, hex-encoded. It is generated once per logical operation
// (one Run), never per attempt, so every retry of that operation carries
// the same key and a gateway honouring it collapses a retry whose first
// attempt may have generated server-side before its response was lost onto
// one billed generation. Distinct logical probes get distinct keys, so
// two separate waves are never collapsed into one. Nothing is stored
// server-side by toktop and nothing grows without bound: the key lives
// only for the duration of the one Run that minted it, and the gateway's
// retention window is its own. A generation that cannot mint a key
// (crypto/rand unavailable) POSTs without one rather than failing the
// probe outright: the header is an optimisation against duplicate billing
// on gateways that support it, not a precondition for measuring.
func newProbeKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// postJSONKeyed POSTs body carrying idemKey, the Idempotency-Key minted
// once for the logical probe this POST belongs to. An empty key POSTs
// without the header, the rand-failure fallback above.
func postJSONKeyed(ctx context.Context, url string, body []byte, idemKey string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	bearer.Apply(req)
	resp, err := client.Do(req)
	if err != nil {
		if resp != nil {
			bearer.DrainAndClose(resp.Body)
		}
		// Spell the stamped correlation id, as the provider poll path does:
		// a transport failure has no response for StatusError to read it
		// back off, and a wrapped url.Error never spells it, so without
		// this the probe sample's Err carries no join key into the
		// engine's own log for the refused/timeout/reset failures an
		// operator hunts by that id.
		return nil, fmt.Errorf("%s%s: %w", url, bearer.RequestSuffix(bearer.RequestID(req)), err)
	}
	if resp.StatusCode != http.StatusOK {
		// The snippet in the message is read for the message only, and a body
		// closed partway through goes back to TIME_WAIT rather than the idle
		// pool. A 429 or a 503 is exactly the answer an overloaded gateway gives
		// on every tick, so without the drain each one cost a fresh dial and a
		// socket to the same host for as long as the backend stayed down.
		defer bearer.DrainAndClose(resp.Body)
		se := &httpStatusError{status: resp.StatusCode, err: bearer.StatusError(url, resp)}
		// 429/503 already carried this; the rest of the transient 5xx family
		// (500/502/504 from a gateway fronting the engine) did not, so an
		// auto-probe tick re-POSTed a generation at a broken gateway every
		// ProbeBackendGap for the life of the run -- each attempt counted
		// by the gateway whether or not it generated, the same spend the
		// 404/401/400 stamps above close for their statuses. A Retry-After
		// the gateway sends on any of these is honored (floored and capped
		// by parseRetryAfter); without one the floor applies.
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			se.after = parseRetryAfter(resp)
		}
		if resp.StatusCode == http.StatusNotFound {
			se.after = retryAfterNotFound
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			se.after = retryAfterAuth
		}
		// Stamped here, where every non-200 is minted, so a terminal
		// refusal carries the same floor through both dialects: the
		// OpenAI walk consumes the intermediate 400/422s as shape
		// signals and surfaces only the last, which is this stamp.
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
			se.after = retryAfterBadRequest
		}
		// A redirect on the generation endpoint is refused by the probe
		// client (ErrUseLastResponse: replaying a POST could bill twice),
		// so it surfaces here as its status. Without the floor the cadence
		// re-POSTs the same refused generation every ProbeBackendGap for
		// the life of the run -- the same counted-request spend the 404
		// stamp closes, and no in-run change (the address is fixed at
		// startup) heals it.
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			se.after = retryAfterNotFound
		}
		return nil, se
	}
	return resp, nil
}

type httpStatusError struct {
	status int
	after  time.Duration
	err    error
}

func (e *httpStatusError) Error() string { return e.err.Error() }
func (e *httpStatusError) Unwrap() error { return e.err }

func parseRetryAfter(resp *http.Response) time.Duration {
	v := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if v == "" {
		return retryAfterDefault
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		secs = min(max(secs, int64(retryAfterDefault/time.Second)), int64(retryAfterMax/time.Second))
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		// An HTTP-date names a whole second (RFC 9110: IMF-fixdate has no
		// fraction), so the instant it names is the start of that second, and
		// the server that formatted it had already truncated to it. The wait
		// to that instant is up to a second shorter than the server meant,
		// and every client retrying at the truncated second crosses the
		// boundary together. Round the remaining wait up to the next whole
		// second: the date form then waits at least as long as the
		// delay-seconds form spelling the same intent, never less. A date
		// with a fraction (the stdlib accepts one) keeps its sub-second
		// reading, which the rounding leaves a hair long and nothing more.
		d := t.Sub(probeClock.Now())
		if rem := d % time.Second; rem > 0 {
			d += time.Second - rem
		}
		return min(max(d, retryAfterDefault), retryAfterMax)
	}
	return retryAfterDefault
}
