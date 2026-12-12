package ingest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
	"golang.org/x/text/unicode/norm"
)

// hasAgentID reports whether events already contain this id, NFC-folded:
// the same membership check core's own tests pin, repeated here so a test
// does not widen core's exported surface for a membership question only
// tests ask.
func hasAgentID(events []core.AgentEvent, id string) bool {
	if id == "" {
		return false
	}
	id = norm.NFC.String(id)
	return slices.ContainsFunc(events, func(e core.AgentEvent) bool { return norm.NFC.String(e.ID) == id })
}

// memRecorder collects the events the handler records. RecordAgent runs on
// the serving goroutine, so the append and the signal that releases the test
// are one ordered pair: a test that receives the signal sees every event
// appended before it, and reading rec.evs directly after that is not a race.
// Spinning on rec.count() from the test goroutine was both the race and a
// one-second wall-clock budget that could expire on a loaded runner.
//
// It refuses a repeated id, the way the collector's own RecordAgent does. A
// recorder that took everything made every handler's `if rec.RecordAgent(ev)
// { stored++ }` true, so `stored` tracked `accepted` for reasons the test
// asserted rather than reasons the handler decided, and the two branches of a
// mid-stream failure's "received, N recorded" message had no test at all.
type memRecorder struct {
	mu   sync.Mutex
	evs  []core.AgentEvent
	seen chan struct{}
}

func (m *memRecorder) RecordAgent(ev core.AgentEvent) bool {
	m.mu.Lock()
	if hasAgentID(m.evs, ev.ID) {
		m.mu.Unlock()
		return false
	}
	if m.seen == nil {
		m.seen = make(chan struct{}, 1)
	}
	m.evs = append(m.evs, ev)
	m.mu.Unlock()
	select {
	case m.seen <- struct{}{}:
	default: // a pending signal already covers this append
	}
	return true
}

// count reports how many events have been recorded.
func (m *memRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.evs)
}

// wait blocks until n events have been recorded or the budget runs out, and
// reports whether the count was reached.
func (m *memRecorder) wait(n int, budget time.Duration) bool {
	m.mu.Lock()
	if m.seen == nil {
		m.seen = make(chan struct{}, 1)
	}
	seen := m.seen
	reached := len(m.evs) >= n
	m.mu.Unlock()
	if reached {
		return true
	}
	deadline := time.After(budget)
	for {
		select {
		case <-seen:
		case <-deadline:
			return m.count() >= n
		}
		if m.count() >= n {
			return true
		}
	}
}

// post sends body and returns the status code, draining the response so
// keep-alive connections are reusable.
func post(t *testing.T, url, body string) int {
	t.Helper()
	code, _ := postBody(t, url, body)
	return code
}

// postBody sends body and returns the status code plus the response text,
// draining the response so keep-alive connections are reusable.
func postBody(t *testing.T, url, body string) (int, string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// swapVar sets p to v for the test's duration and returns the restore func.
func swapVar[T any](t *testing.T, p *T, v T) func() {
	t.Helper()
	old := *p
	*p = v
	return func() { *p = old }
}

// startIngest serves on an ephemeral port backed by rec and closes it at
// cleanup.
func startIngest(t *testing.T, rec core.AgentRecorder) *Server {
	t.Helper()
	return startIngestLog(t, rec, slog.New(slog.DiscardHandler))
}

// awaitEvents waits up to a second for rec to hold n events, failing if they
// never arrive. The wait rides a signal the recorder sends after each append,
// so it is neither a race against the serving goroutine nor a spin.
func awaitEvents(t *testing.T, rec *memRecorder, n int) {
	t.Helper()
	if !rec.wait(n, time.Second) {
		t.Fatalf("events = %d, want %d", rec.count(), n)
	}
}

func TestIngestAcceptsEvents(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"coder","kind":"tool","prompt_tokens":100,"output_tokens":5,"thinking_tokens":2}`+"\n"+
			`{"agent":"coder","kind":"turn","output_tokens":50}`+"\n")
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 2)
	ev0 := rec.evs[0]
	if ev0.Agent != "coder" || ev0.Kind != "tool" ||
		ev0.PromptTokens != 100 || ev0.OutputTokens != 5 || ev0.ThinkingTokens != 2 {
		t.Errorf("event 0 = %+v, want coder/tool 100/5/2", ev0)
	}
	ev1 := rec.evs[1]
	if ev1.Agent != "coder" || ev1.Kind != "turn" || ev1.OutputTokens != 50 ||
		ev1.PromptTokens != 0 || ev1.ThinkingTokens != 0 {
		t.Errorf("event 1 = %+v, want coder/turn 0/50/0", ev1)
	}
	if !ev1.At.After(time.Time{}) {
		t.Error("server must stamp missing timestamps")
	}
}

// An id is a caller-chosen key for retries: it must survive ingest as sent
// (after sanitization) so the collector can ignore a replay of the same event.
func TestIngestForwardsId(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"id":"turn-1","agent":"coder","output_tokens":50}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].ID != "turn-1" {
		t.Errorf("id = %q, want turn-1", rec.evs[0].ID)
	}
}

// onceRecorder matches the collector's id window: a non-empty id already
// seen is ignored. Used to prove ingest's derived ids make a retried POST
// a no-op the way a body id already does.
type onceRecorder struct{ evs []core.AgentEvent }

func (m *onceRecorder) RecordAgent(ev core.AgentEvent) bool {
	if hasAgentID(m.evs, ev.ID) {
		return false
	}
	m.evs = append(m.evs, ev)
	return true
}

// count reports how many events this recorder kept. Every test using it waits
// on the POST response before reading, so no lock is needed here.
func (m *onceRecorder) count() int { return len(m.evs) }

func postWithHeader(t *testing.T, url, body, header, value string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if header != "" {
		req.Header.Set(header, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// A retried POST (lost 202) with no per-event id still collapses when the
// sender supplies Idempotency-Key: ingest fills the id the collector ignores.
func TestIngestIdempotencyKeyFillsMissingID(t *testing.T) {
	rec := &onceRecorder{}
	s := startIngest(t, rec)
	url := "http://" + s.Addr() + "/v1/events"
	body := `{"agent":"coder","output_tokens":50}` + "\n" +
		`{"agent":"coder","output_tokens":10}`

	if code := postWithHeader(t, url, body, "Idempotency-Key", "harness-batch-7"); code != http.StatusAccepted {
		t.Fatalf("first status = %d", code)
	}
	if code := postWithHeader(t, url, body, "Idempotency-Key", "harness-batch-7"); code != http.StatusAccepted {
		t.Fatalf("retry status = %d", code)
	}
	if rec.count() != 2 {
		t.Fatalf("events = %d, want 2 (one per line, retry ignored)", rec.count())
	}
	// The derived id is the hashed key plus the line number, so the two
	// lines of one POST share a prefix and that prefix is the key's hash.
	first, second := rec.evs[0].ID, rec.evs[1].ID
	if !strings.HasSuffix(first, ":1") || !strings.HasSuffix(second, ":2") {
		t.Fatalf("ids = %q, %q, want the :1 and :2 line suffixes", first, second)
	}
	pre1 := strings.TrimSuffix(first, ":1")
	pre2 := strings.TrimSuffix(second, ":2")
	if len(pre1) != 16 || strings.Trim(pre1, "0123456789abcdef") != "" {
		t.Fatalf("derived prefix = %q, want 16 hex characters", pre1)
	}
	if pre1 != pre2 {
		t.Errorf("two lines of one POST got different prefixes: %q and %q", pre1, pre2)
	}
	if want := derivedKeyPrefix("harness-batch-7"); pre1 != want {
		t.Errorf("derived prefix = %q, want %q, the hash of the key sent", pre1, want)
	}
	if rec.evs[0].OutputTokens != 50 || rec.evs[1].OutputTokens != 10 {
		t.Errorf("tokens = %+v %+v", rec.evs[0], rec.evs[1])
	}

	// A different key is a different POST.
	if code := postWithHeader(t, url, body, "Idempotency-Key", "harness-batch-8"); code != http.StatusAccepted {
		t.Fatalf("other key status = %d", code)
	}
	if rec.count() != 4 {
		t.Fatalf("events after a new key = %d, want 4", rec.count())
	}
}

// Body id is the event's own identity; the POST-level key must not replace it.
func TestIngestBodyIDWinsOverIdempotencyKey(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	code := postWithHeader(t, "http://"+s.Addr()+"/v1/events",
		`{"id":"turn-9","agent":"coder","output_tokens":1}`,
		"Idempotency-Key", "post-1")
	if code != http.StatusAccepted {
		t.Fatalf("status = %d", code)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].ID != "turn-9" {
		t.Errorf("id = %q, want turn-9", rec.evs[0].ID)
	}
}

// A server-minted X-Request-Id is per attempt, and a reused correlation id
// would collapse distinct turns: neither becomes the event id. An id-less
// line with no Idempotency-Key is keyed from its own content instead, which
// only a byte-for-byte resend of the same send can collide with.
func TestIngestDoesNotMintEventIDFromRequestID(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	if code := post(t, "http://"+s.Addr()+"/v1/events", `{"agent":"x","output_tokens":1}`); code != http.StatusAccepted {
		t.Fatalf("status = %d", code)
	}
	awaitEvents(t, rec, 1)
	if !strings.HasPrefix(rec.evs[0].ID, "auto:") {
		t.Fatalf("event id %q is not the content-derived key", rec.evs[0].ID)
	}

	code := postWithHeader(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"x","output_tokens":2}`, "X-Request-Id", "always-the-same")
	if code != http.StatusAccepted {
		t.Fatalf("status = %d", code)
	}
	awaitEvents(t, rec, 2)
	if rec.evs[1].ID == rec.evs[0].ID || rec.evs[1].ID == "always-the-same" {
		t.Fatalf("distinct sends share an id, or the request id became it: %q vs %q", rec.evs[0].ID, rec.evs[1].ID)
	}
}

func TestIngestDistinctIdempotencyKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys [2]string
	}{
		{"suffix space", [2]string{strings.Repeat("k", 126) + "a", strings.Repeat("k", 126) + "b"}},
		{"at cap", [2]string{strings.Repeat("k", 127) + "a", strings.Repeat("k", 127) + "b"}},
		{"whitespace", [2]string{"batch  one", "batch one"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &onceRecorder{}
			s := &Server{rec: rec}
			for attempt := range 2 {
				for _, key := range tc.keys {
					req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{"agent":"coder","output_tokens":50}`))
					req.Header.Set("Idempotency-Key", key)
					w := httptest.NewRecorder()
					s.handlePost(w, req)
					if w.Code != http.StatusAccepted {
						t.Fatalf("attempt %d status = %d", attempt, w.Code)
					}
				}
				if rec.count() != 2 {
					t.Fatalf("attempt %d events = %d, want 2", attempt, rec.count())
				}
			}
		})
	}
}

// An Idempotency-Key longer than the id cap is refused before the body is
// decoded, with the field and the cap in the 400 a sender can act on, the
// same answer an over-long id field gets. The body mints nothing, so the
// same events under a conforming key are accepted after.
func TestIngestOverLongIdempotencyKeyRefused(t *testing.T) {
	rec := &onceRecorder{}
	s := &Server{rec: rec}
	over := strings.Repeat("k", core.AgentIDMax+1)
	req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{"agent":"coder","output_tokens":50}`))
	req.Header.Set("Idempotency-Key", over)
	w := httptest.NewRecorder()
	s.handlePost(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("over-long key status = %d, want 400", w.Code)
	}
	want := fmt.Sprintf("bad idempotency-key: must be at most %d characters\n", core.AgentIDMax)
	if got := w.Body.String(); got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	if rec.count() != 0 {
		t.Fatalf("refused key recorded %d events, want 0", rec.count())
	}
	at := strings.Repeat("k", core.AgentIDMax)
	req = httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{"agent":"coder","output_tokens":50}`))
	req.Header.Set("Idempotency-Key", at)
	w = httptest.NewRecorder()
	s.handlePost(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("at-cap key status = %d, want 202", w.Code)
	}
}

// A whitespace-only Idempotency-Key reads as no key, the way an empty id
// field and a blank ts read as absent: the spec promises an empty value
// counts as no key, and hashing the spaces would give each blank spelling
// its own key, so two senders sharing a blank placeholder collided onto one
// logical key while a retry that flipped " " to "\t" counted again. With no
// key the event takes the content-derived id a keyless POST takes, and the
// audit line names no replay key. A blank past the cap is still refused:
// trimming first would let an over-long header sail through as no key.
func TestIngestBlankIdempotencyKeyReadsAsNoKey(t *testing.T) {
	for _, key := range []string{" ", "\t", "  \t "} {
		rec := &onceRecorder{}
		s := &Server{rec: rec}
		post := func() {
			t.Helper()
			req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{"agent":"coder","output_tokens":50}`))
			req.Header.Set("Idempotency-Key", key)
			w := httptest.NewRecorder()
			s.handlePost(w, req)
			if w.Code != http.StatusAccepted {
				t.Fatalf("key %q status = %d, want 202", key, w.Code)
			}
		}
		post()
		if rec.count() != 1 {
			t.Fatalf("key %q recorded %d events, want 1", key, rec.count())
		}
		if got := rec.evs[0].ID; !strings.HasPrefix(got, "auto:") {
			t.Errorf("key %q stored %q, want the content-derived id a keyless POST takes", key, got)
		}
		post()
		if rec.count() != 1 {
			t.Errorf("key %q resend recorded %d events, want 1 (collapsed)", key, rec.count())
		}
	}
	over := strings.Repeat(" ", core.AgentIDMax+1)
	rec := &onceRecorder{}
	s := &Server{rec: rec}
	req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{"agent":"coder","output_tokens":50}`))
	req.Header.Set("Idempotency-Key", over)
	w := httptest.NewRecorder()
	s.handlePost(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("over-cap blank key status = %d, want 400", w.Code)
	}
	if rec.count() != 0 {
		t.Fatalf("over-cap blank key recorded %d events, want 0", rec.count())
	}
}

func TestDerivedEventIDFitsCap(t *testing.T) {
	key := strings.Repeat("k", 200)
	id := derivedEventID(derivedKeyPrefix(key), 1)
	if n := uniseg.GraphemeClusterCount(id); n > 128 {
		t.Fatalf("id = %d characters, cap 128", n)
	}
	if !strings.HasSuffix(id, ":1") {
		t.Fatalf("id %q lost its sequence suffix", id)
	}
	if derivedEventID("", 1) != "" || derivedEventID(derivedKeyPrefix("k"), 0) != "" {
		t.Fatal("empty key or non-positive seq must not mint an id")
	}
	// A flag is two runes, one character, and the sender's key is hashed
	// before it reaches the id, so the property that has to hold is that
	// nothing of the key leaks into it: the id is the hex digest and the
	// sequence, whatever runes the caller's key was written with.
	flags := strings.Repeat("\U0001F1E9\U0001F1EA", 80)
	id = derivedEventID(derivedKeyPrefix(flags), 1)
	// The shape is checked against literals rather than against
	// derivedKeyPrefix: comparing the minting function with the prefix helper
	// it is built from agrees on any id at all.
	if len(id) != 18 {
		t.Fatalf("flag id = %q (%d bytes), want 16 hex characters and \":1\"", id, len(id))
	}
	if digest, seq, ok := strings.Cut(id, ":"); !ok || seq != "1" ||
		digest != strings.ToLower(digest) || strings.Trim(digest, "0123456789abcdef") != "" {
		t.Fatalf("flag id = %q, want 16 lowercase hex characters then \":1\"", id)
	}
	if other := derivedEventID(derivedKeyPrefix(flags+"x"), 1); other == id {
		t.Fatalf("a different key minted the same id %q", id)
	}
	if !utf8.ValidString(id) || strings.ContainsFunc(id, func(r rune) bool { return r > 0x7f }) {
		t.Fatalf("flag id = %q, want the ASCII digest", id)
	}
}

func TestDerivedEventIDNormalizesNFC(t *testing.T) {
	nfcKey := "retry-caf\u00e9"
	nfdKey := "retry-cafe\u0301"
	if derivedEventID(derivedKeyPrefix(nfcKey), 1) != derivedEventID(derivedKeyPrefix(nfdKey), 1) {
		t.Fatalf("derivedEventID for NFC %q and NFD %q must match", nfcKey, nfdKey)
	}
}

func TestHandlePostAcceptsUTF8BOM(t *testing.T) {
	m := &memRecorder{}
	s, err := newServer("127.0.0.1:0", m, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	defer s.Close()

	bomBody := []byte("\xef\xbb\xbf{\"agent\":\"coder\",\"output_tokens\":50}\n")
	// The absolute target names the endpoint the way a real request does, so
	// the Host header is the loopback address a sender on this box would use.
	// A relative one leaves httptest's placeholder host in place, which the
	// loopback host guard refuses.
	req := httptest.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events", bytes.NewReader(bomBody))
	rr := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d (%s)", rr.Code, http.StatusAccepted, rr.Body.String())
	}
	if len(m.evs) != 1 || m.evs[0].Agent != "coder" {
		t.Fatalf("recorded events = %+v, want 1 event with agent coder", m.evs)
	}
}

// via_engine is the same attribution agentwatch stamps when an agent is
// generating through a monitored engine: without it, a harness POST would
// double-count those tokens in header and chart totals.
func TestIngestForwardsViaEngine(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"coder","output_tokens":50,"via_engine":"127.0.0.1:11434"}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].ViaEngine != "127.0.0.1:11434" {
		t.Errorf("via_engine = %q, want 127.0.0.1:11434", rec.evs[0].ViaEngine)
	}
}

// A ts that is not RFC 3339 stays a hard error so sender bugs surface
// instead of silently becoming "now".
func TestIngestRejectsGarbageTimestamp(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	code, body := postBody(t, "http://"+s.Addr()+"/v1/events", `{"agent":"x","ts":"yesterday"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("garbage ts status = %d, want 400", code)
	}
	if rec.count() != 0 {
		t.Fatal("garbage-timestamped event recorded")
	}
	if !strings.Contains(body, "ts") || strings.Contains(body, "2006-01-02") {
		t.Errorf("ts error should name the field, not the parser layout, got %q", body)
	}
}

// The leap second is a stamp RFC 3339 spells and the platform parser refuses.
// A host stepped into it (adjtimex STA_INSLEEP) reports 23:59:60, and a stream
// refused there loses every line after it, so the second is taken and lands on
// the following minute. A second past 60 is still garbage.
func TestIngestAcceptsLeapSecondTimestamp(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)
	base := "http://" + s.Addr() + "/v1/events"

	code, _ := postBody(t, base, `{"agent":"a","ts":"2016-12-31T23:59:60Z"}`)
	if code != http.StatusAccepted {
		t.Fatalf("leap-second ts status = %d, want 202", code)
	}
	if rec.count() != 1 {
		t.Fatalf("recorded %d events, want 1", rec.count())
	}
	want := time.Date(2017, time.January, 1, 0, 0, 0, 0, time.UTC)
	// The stored stamp is the arrival instant: 2017 is years outside the skew
	// bound, which is the clamp doing its job. The parse is what is under test.
	for _, v := range []string{"2016-12-31T23:59:60Z", "2016-12-31T15:59:60-08:00"} {
		got, err := parseEventTime(json.RawMessage(strconv.Quote(v)))
		if err != nil {
			t.Errorf("parseEventTime(%q) = %v", v, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("parseEventTime(%q) = %s, want %s", v, got, want)
		}
	}
	// RFC 3339 section 5.6 spells the separator and offset lowercase as well
	// ("t" and "z"); time.Parse accepts neither, so a sender formatting the
	// lowercase spelling was refused over bytes the grammar allows. The same
	// instant in either case parses to the same time, leap second included.
	for _, v := range []string{"2016-12-31t23:59:60z", "2016-12-31T23:59:60z"} {
		got, err := parseEventTime(json.RawMessage(strconv.Quote(v)))
		if err != nil {
			t.Errorf("parseEventTime(%q) = %v", v, err)
			continue
		}
		if !got.Equal(want) {
			t.Errorf("parseEventTime(%q) = %s, want %s", v, got, want)
		}
	}
	now := time.Now().UTC().Format("2006-01-02t15:04:05z")
	if code, _ := postBody(t, base, `{"agent":"a","ts":"`+now+`"}`); code != http.StatusAccepted {
		t.Errorf("lowercase t/z ts %q status = %d, want 202", now, code)
	}

	for _, bad := range []string{`"2016-12-31T23:59:61Z"`, `"2016-12-31T23:59:6Z"`, `"23:59:60"`} {
		code, body := postBody(t, base, `{"agent":"a","ts":`+bad+`}`)
		if code != http.StatusBadRequest {
			t.Errorf("ts %s: status = %d, want 400", bad, code)
		} else if !strings.Contains(body, "ts") {
			t.Errorf("ts %s: body %q does not name the field", bad, body)
		}
	}
}

// Type mistakes must name the JSON field (or the expected shape) so a harness
// can fix the payload. encoding/json's default text names the Go type.
func TestIngestJSONTypeErrorsNameTheField(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	base := "http://" + s.Addr() + "/v1/events"
	cases := []struct {
		body string
		want []string
	}{
		{`[{"agent":"a"}]`, []string{"object", "NDJSON", "array"}},
		{`null`, []string{"object", "NDJSON", "null"}},
		{`true`, []string{"object", "NDJSON"}},
		{`123`, []string{"object", "NDJSON"}},
		{`{"prompt_tokens":"100"}`, []string{"prompt_tokens", "integer"}},
		{`{"output_tokens":true}`, []string{"output_tokens", "integer"}},
		{`{"thinking_tokens":[1]}`, []string{"thinking_tokens", "integer"}},
		{`{"agent":["x"]}`, []string{"agent", "string"}},
		{`{"prompt_tokens":100.5}`, []string{"prompt_tokens", "integer"}},
		{`{"agent":"x","ts":123}`, []string{"ts"}},
	}
	for _, tc := range cases {
		code, body := postBody(t, base, tc.body)
		if code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", tc.body, code)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: body %q missing %q", tc.body, body, w)
			}
		}
		for _, leaked := range []string{"agentEventWire", "Go struct field", "Go value of type", "2006-01-02"} {
			if strings.Contains(body, leaked) {
				t.Errorf("%s: body %q leaked %q", tc.body, body, leaked)
			}
		}
	}
}

// Python json.dumps of a float emits 100.0; scientific notation is valid JSON.
// Both are whole numbers and must record as integers, not 400.
func TestIngestAcceptsWholeJSONNumberTokenCounts(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"py","prompt_tokens":100.0,"output_tokens":1e2,"thinking_tokens":3}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].PromptTokens != 100 || rec.evs[0].OutputTokens != 100 || rec.evs[0].ThinkingTokens != 3 {
		t.Errorf("tokens = %+v", rec.evs[0])
	}
}

// A whole JSON number above 2^53 is a count a float64 cannot name: its ulp is
// 2 there, so 700000000001000000 rounds to 700000000000999936. Both spellings
// below are the same integer, and the answer has to be that integer, not the
// one the float64 landed on. Found by FuzzEventFromWire.
func TestParseTokenJSONReadsBackPastFloatPrecision(t *testing.T) {
	const want = int64(700000000001000000)
	for _, spelling := range []string{
		"700000000001000000",
		"700000000001000000.0",
		"7.00000000001e17",
	} {
		t.Run(spelling, func(t *testing.T) {
			got, err := parseTokenJSON([]byte(spelling), "output_tokens")
			if err != nil {
				t.Fatalf("parseTokenJSON(%s) = %v", spelling, err)
			}
			if got != want {
				t.Fatalf("parseTokenJSON(%s) = %d, want %d", spelling, got, want)
			}
		})
	}
	// 2^53 is the first magnitude whose neighbour is not representable, so it
	// is where the read-back has to start. This one is the same integer read
	// back a decimal place above it.
	if got, err := parseTokenJSON([]byte("9007199254740993"), "output_tokens"); err != nil || got != 9007199254740993 {
		t.Fatalf("parseTokenJSON(9007199254740993) = %d, %v", got, err)
	}
	// The plain spelling above never reaches the float branch (ParseInt
	// answers first), so the read-back itself is pinned through the float
	// spellings: "9007199254740993.0" parses as a float64 to 9007199254740992,
	// and only exactWholeInt recovers the odd integer the sender wrote.
	for _, spelling := range []string{"9007199254740993.0", "9.007199254740993e15"} {
		got, err := parseTokenJSON([]byte(spelling), "output_tokens")
		if err != nil || got != 9007199254740993 {
			t.Errorf("parseTokenJSON(%s) = %d, %v; want 9007199254740993 (the float64 reading 9007199254740992 must not be stored)", spelling, got, err)
		}
	}
}

// The two refusal shapes parseTokenJSON owes a sender, pinned at the unit
// level the way the HTTP tests pin status codes: a fractional spelling the
// float64 rounded onto a whole number is "must be an integer", and a whole
// spelling past int64 (including one only the float64 range error sees) is
// "out of range" -- never the rounded count, and never a swapped message.
func TestParseTokenJSONRefusalsNameTheRightShape(t *testing.T) {
	for _, tc := range []struct{ spelling, want string }{
		// ulp is already 1 at 2^52: .5 rounds onto the even integer.
		{"4503599627370496.5", "bad json: output_tokens must be an integer"},
		{"1.5", "bad json: output_tokens must be an integer"},
		{`"100"`, "bad json: output_tokens must be an integer"},
		{"9223372036854775808.0", "bad json: output_tokens is out of range"},
		{"-9223372036854775809.0", "bad json: output_tokens is out of range"},
		{"1e400", "bad json: output_tokens is out of range"},
	} {
		if got, err := parseTokenJSON([]byte(tc.spelling), "output_tokens"); err == nil || err.Error() != tc.want {
			t.Errorf("parseTokenJSON(%s) = %d, %v; want refusal %q", tc.spelling, got, err, tc.want)
		}
	}
	// Empty and null are the documented zero, not refusals.
	for _, spelling := range []string{"", "null"} {
		if got, err := parseTokenJSON([]byte(spelling), "output_tokens"); err != nil || got != 0 {
			t.Errorf("parseTokenJSON(%q) = %d, %v; want 0, nil", spelling, got, err)
		}
	}
}

// -2^63 is the last value int64 holds, and a float64 cannot tell it from the
// integers below it: every one of them rounds onto it. Both spellings are
// inside the range and negative, so both record a clamped 0.
func TestIngestAcceptsInt64BoundaryTokenCount(t *testing.T) {
	for _, value := range []string{"-9223372036854775808", "-9223372036854775808.0"} {
		t.Run(value, func(t *testing.T) {
			rec := &memRecorder{}
			s := startIngest(t, rec)
			resp := post(t, "http://"+s.Addr()+"/v1/events",
				`{"agent":"boundary","output_tokens":`+value+`}`)
			if resp != http.StatusAccepted {
				t.Fatalf("status = %d, want %d", resp, http.StatusAccepted)
			}
			awaitEvents(t, rec, 1)
			if rec.evs[0].OutputTokens != 0 {
				t.Errorf("output_tokens = %d, want 0", rec.evs[0].OutputTokens)
			}
		})
	}
}

func TestIngestRejectsTokenCountOverflow(t *testing.T) {
	// Both sides of the int64 range. The negative values are the ones that
	// round to -2^63 as a float64 and would otherwise pass the bound the
	// float branch checks, so they answer 202 with a clamped zero.
	for _, value := range []string{
		"9223372036854775808", "9223372036854775808.0", "9.223372036854776e18",
		"-9223372036854775809", "-9223372036854775809.0", "-9.223372036854776e18",
	} {
		t.Run(value, func(t *testing.T) {
			for _, field := range []string{"prompt_tokens", "output_tokens", "thinking_tokens"} {
				t.Run(field, func(t *testing.T) {
					s := startIngest(t, &memRecorder{})
					resp := post(t, "http://"+s.Addr()+"/v1/events",
						`{"agent":"overflow","`+field+`":`+value+`}`)
					if resp != http.StatusBadRequest {
						t.Fatalf("status = %d, want %d", resp, http.StatusBadRequest)
					}
				})
			}
		})
	}
}

func TestIngestMethodNotAllowedSetsAllow(t *testing.T) {
	s := startIngest(t, &memRecorder{})

	cases := []struct {
		method, path string
		want         []string
	}{
		{http.MethodPut, "/v1/events", []string{http.MethodPost}},
		{http.MethodPost, "/healthz", []string{http.MethodGet, http.MethodHead}},
	}
	for _, tc := range cases {
		req, err := http.NewRequest(tc.method, "http://"+s.Addr()+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s %s status = %d, want 405", tc.method, tc.path, resp.StatusCode)
			continue
		}
		allow := resp.Header.Get("Allow")
		for _, m := range tc.want {
			if !strings.Contains(allow, m) {
				t.Errorf("%s %s Allow = %q, missing %s", tc.method, tc.path, allow, m)
			}
		}
		// The body carries the same information as the header: a caller
		// reading only the reason line can see what the path takes. The
		// words are spelled out here rather than formatted by the handler,
		// so a message that stops naming the path or the refused method
		// fails instead of moving with the handler.
		got := string(body)
		if !strings.Contains(got, tc.path) {
			t.Errorf("%s %s body = %q, want it to name the path", tc.method, tc.path, got)
		}
		if !strings.Contains(got, tc.method) {
			t.Errorf("%s %s body = %q, want it to name the refused method", tc.method, tc.path, got)
		}
	}
}

// The 404 and the 405 both come from the endpoint table, so what a sender is
// told the server serves cannot drift from what it serves.
func TestIngestRejectionsNameTheServedEndpoints(t *testing.T) {
	s := startIngest(t, &memRecorder{})

	resp, err := http.Get("http://" + s.Addr() + "/events")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	for _, e := range ingestEndpoints {
		if want := e.path + " (" + e.allow() + ")"; !strings.Contains(string(body), want) {
			t.Errorf("404 body %q missing %q", body, want)
		}
	}
}

// The README tells a sender that a field sent as null is the same as one left
// out, so a payload assembled from optional values can carry the key either
// way. Every field, not just the string ones: a null token count and a null id
// have to reach the same stored event an absent key does.
// An escaped spelling of a served path answers in the same envelope as the
// plain one. A request built by hand the way httptest builds it -- decoded
// path in URL.Path, escape only in RawPath -- reached the mux under the
// decoded path while the guard read the raw Path field of a URL the builder
// had filled differently, and the mux's bare "404 page not found" (no endpoint
// list, a second envelope) answered where the plain spelling answers the
// one-line reason. Over the wire the shapes line up either way; both are
// asserted here.
func TestIngestEscapedPathsAnswerInTheSameEnvelope(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/health%7a", http.StatusOK},
		{http.MethodPost, "/v1/%65vents", http.StatusAccepted},
		// "/v1%2fevents" is one segment with an escaped slash in it: the mux
		// never serves it, so both methods read the one-line 404 -- neither the
		// bare mux answer, which names no endpoint.
		{http.MethodGet, "/v1%2fevents", http.StatusNotFound},
		{http.MethodPost, "/v1%2fevents", http.StatusNotFound},
		{http.MethodGet, "/v1%252fevents", http.StatusNotFound},
	} {
		req, err := http.NewRequest(tc.method, "http://"+s.Addr()+tc.path, strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s %s status = %d, want %d (body %q)", tc.method, tc.path, resp.StatusCode, tc.want, body)
			continue
		}
		if tc.want == http.StatusNotFound {
			for _, e := range ingestEndpoints {
				if want := e.path + " (" + e.allow() + ")"; !strings.Contains(string(body), want) {
					t.Errorf("%s %s 404 body %q missing %q", tc.method, tc.path, body, want)
				}
			}
		}
	}
}

func TestIngestTreatsNullFieldsAsOmitted(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	code, body := postBody(t, "http://"+s.Addr()+"/v1/events",
		`{"id":null,"ts":null,"agent":null,"model":null,"kind":null,`+
			`"prompt_tokens":null,"output_tokens":null,"thinking_tokens":null,`+
			`"via_engine":null,"span_ms":null,"note":null}`)
	if code != http.StatusAccepted {
		t.Fatalf("all-null event rejected: %d %q", code, body)
	}
	awaitEvents(t, rec, 1)
	ev := rec.evs[0]
	if ev.Agent != "anonymous" || ev.Kind != core.AgentKindTurn {
		t.Errorf("null did not take the defaults: %+v", ev)
	}
	// A null id is an absent id, so the line takes the content-derived
	// dedup key like any other id-less line; the fields the sender left
	// null stay empty.
	if ev.Model != "" || ev.ViaEngine != "" || ev.Note != "" {
		t.Errorf("null did not leave the optional fields empty: %+v", ev)
	}
	if !strings.HasPrefix(ev.ID, "auto:") {
		t.Errorf("a null id did not take the content-derived key: %+v", ev)
	}
	if ev.PromptTokens != 0 || ev.OutputTokens != 0 || ev.ThinkingTokens != 0 || ev.Span != 0 {
		t.Errorf("null did not leave the counts at zero: %+v", ev)
	}
	if ev.At.IsZero() {
		t.Error("a null ts must still be stamped with the arrival instant")
	}
}

// The one empty value the id field adds to the null rule above: a sender that
// builds the key from an identifier it could not fill in sends "" rather than
// leaving the key out, and that has to read as the absent id it is. It is the
// field where it matters most, because an id is the dedup key: an empty one
// refused would break every such sender, and an empty one stored would fold
// every such event onto one id and drop all but the first as a duplicate.
// Read as absent, the event is keyed from the request Idempotency-Key like any
// other id-less line, which is a key the sender chose.
func TestIngestTreatsAnEmptyIDAsOmitted(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events",
		strings.NewReader(`{"id":"","agent":"coder","output_tokens":1}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Idempotency-Key", "turn-empty-id")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf(`{"id":""} rejected: %d %q`, resp.StatusCode, body)
	}
	awaitEvents(t, rec, 1)
	if got, want := rec.evs[0].ID, derivedEventID(derivedKeyPrefix("turn-empty-id"), 1); got != want {
		t.Errorf(`{"id":""} stored %q, want the derived id %q`, got, want)
	}
}

// A blank ts is the one empty value the endpoint reads as absent rather than
// as a malformed stamp: a sender that formats a timestamp it could not fill in
// gets the arrival instant instead of a 400 it cannot act on.
func TestIngestBlankTimestampTakesArrivalInstant(t *testing.T) {
	for _, ts := range []string{`""`, `"   "`, `" 2026-01-02T03:04:05Z "`} {
		t.Run(ts, func(t *testing.T) {
			rec := &memRecorder{}
			// Frozen, so the assertion is an exact instant: a window around
			// time.Now would pass a stamp that is minutes off.
			frozen := time.Unix(1_700_000_000, 0).UTC()
			s := startIngestAt(t, rec, frozen)
			code, body := postBody(t, "http://"+s.Addr()+"/v1/events", `{"ts":`+ts+`}`)
			if code != http.StatusAccepted {
				t.Fatalf("status = %d %q, want 202", code, body)
			}
			awaitEvents(t, rec, 1)
			if at := rec.evs[0].At; !at.Equal(frozen) {
				t.Errorf("ts %s stored %s, want the arrival instant %s", ts, at, frozen)
			}
		})
	}
}

// A known kind matches whatever case it is written in, and a custom one is
// folded over ASCII only. The fold leaves É alone rather than lowercasing it,
// because a full Unicode fold would also turn İ into a kind the sender never
// wrote; the README's kind row states that and this pins it.
func TestIngestFoldsKindOverASCIIOnly(t *testing.T) {
	cases := map[string]string{
		"TURN":     core.AgentKindTurn,
		"Tool":     core.AgentKindTool,
		"ERROR":    core.AgentKindError,
		"Note":     core.AgentKindNote,
		"CAFÉ":     "cafÉ",
		"İstanbul": "İstanbul",
		"":         core.AgentKindTurn,
	}
	for wire, want := range cases {
		t.Run(wire, func(t *testing.T) {
			rec := &memRecorder{}
			s := startIngest(t, rec)
			code, body := postBody(t, "http://"+s.Addr()+"/v1/events", `{"kind":"`+wire+`"}`)
			if code != http.StatusAccepted {
				t.Fatalf("status = %d %q, want 202", code, body)
			}
			awaitEvents(t, rec, 1)
			if got := rec.evs[0].Kind; got != want {
				t.Errorf("kind %q stored as %q, want %q", wire, got, want)
			}
		})
	}
}

// Every answer names a request, so a sender can quote it in a bug report and
// find the audit line. A request that sets none gets a minted one rather than
// an empty header, and two such requests do not share it.
func TestIngestMintsRequestIDWhenTheRequestSetsNone(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	base := "http://" + s.Addr() + "/healthz"
	id := func(method string) string {
		t.Helper()
		req, err := http.NewRequest(method, base, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.Header.Get("X-Request-Id")
	}
	first, second := id(http.MethodGet), id(http.MethodGet)
	if first == "" || second == "" {
		t.Fatalf("X-Request-Id not stated: %q then %q", first, second)
	}
	if first == second {
		t.Errorf("two requests share the minted id %q, so the audit lines cannot be told apart", first)
	}
	sent := "caller-" + rand.Text()
	req, err := http.NewRequest(http.MethodGet, base, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Request-Id", sent)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if got := resp.Header.Get("X-Request-Id"); got != sent {
		t.Errorf("X-Request-Id = %q, want the request's own %q", got, sent)
	}
	// An id past the cap comes back cut, not as it was sent, so the README
	// states the cap rather than claiming an unconditional echo.
	over := strings.Repeat("k", maxRequestID+36)
	req, err = http.NewRequest(http.MethodGet, base, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Request-Id", over)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if got := resp.Header.Get("X-Request-Id"); got != over[:maxRequestID] {
		t.Errorf("X-Request-Id = %q, want the first %d characters of the request's id", got, maxRequestID)
	}
}

func TestIngestDefaultsAndBadJSON(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)
	base := "http://" + s.Addr() + "/v1/events"

	resp := post(t, base, `{"prompt_tokens":1}`)
	if resp != http.StatusAccepted {
		t.Fatalf("anonymous event rejected: %d", resp)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].Agent != "anonymous" || rec.evs[0].Kind != core.AgentKindTurn || rec.evs[0].PromptTokens != 1 {
		t.Errorf("defaults not applied: %+v", rec.evs[0])
	}

	resp = post(t, base, `{not json`)
	if resp != http.StatusBadRequest {
		t.Fatalf("bad json status = %d", resp)
	}
}

// An empty body carries no event at all; the error must say so instead of
// the cryptic decode-level "bad json: EOF".
func TestIngestEmptyBodyRejected(t *testing.T) {
	s := startIngest(t, &memRecorder{})

	code, body := postBody(t, "http://"+s.Addr()+"/v1/events", "")
	if code != http.StatusBadRequest {
		t.Fatalf("empty body status = %d, want 400", code)
	}
	if !strings.Contains(body, "empty body") {
		t.Errorf("body should name the problem, got %q", body)
	}
}

// Streams record incrementally: when a later line fails, events before it
// stay recorded and the error must say how many, so senders resume instead
// of replaying the whole stream and duplicating what was kept.
func TestIngestPartialStreamReportsRecordedCount(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	code, body := postBody(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"kept"}`+"\n"+`{"agent":"dropped","ts":"yesterday"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	if !strings.Contains(body, "; 1 earlier event in this stream was recorded") {
		t.Errorf("error should state the recorded count, got %q", body)
	}
	if rec.count() != 1 || rec.evs[0].Agent != "kept" {
		t.Fatalf("events = %+v, want only the first line kept", rec.evs)
	}
}

// A syntax failure in a stream says which line failed but not where in the
// body, so a sender with a long NDJSON body cannot find the offending line.
func TestIngestSyntaxErrorNamesBodyOffset(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	code, body := postBody(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"kept"}`+"\n"+`{"agent":oops}`)
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	// The offset is into the whole body, 17 bytes of kept line plus newline.
	if !strings.Contains(body, "at body offset 27") {
		t.Errorf("error should name the body offset, got %q", body)
	}
}

// The recorded-count note rides along on every stream-level failure,
// including the size cap.
func TestIngestOversizedAfterEventsReportsRecordedCount(t *testing.T) {
	rec := &memRecorder{}
	s := &Server{rec: rec}

	body := `{"agent":"kept"}` + "\n" + `{"agent":"` + strings.Repeat("a", maxEventBody) + `"}`
	r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.handlePost(w, r)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", w.Code)
	}
	if !strings.Contains(w.Body.String(), "; 1 earlier event in this stream was recorded") {
		t.Errorf("error should state the recorded count, got %q", w.Body.String())
	}
	if rec.count() != 1 {
		t.Fatalf("events = %d, want 1", rec.count())
	}
}

// A body beyond the size cap is a volume problem, not a JSON problem: it
// must answer 413 so senders can tell "trim the payload" from "fix the
// encoding", instead of reading `bad json` on a perfectly encoded stream.
func TestIngestRejectsOversizedBody(t *testing.T) {
	rec := &memRecorder{}
	s := &Server{rec: rec}

	// The body must stay well formed up to the cap, or decoding fails with a
	// syntax error before the limit is ever reached: one event whose string
	// field runs past maxEventBody trips the size cap mid-value instead.
	body := `{"agent":"` + strings.Repeat("a", maxEventBody) + `"}`
	r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
	w := httptest.NewRecorder()
	s.handlePost(w, r)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", w.Code)
	}
	if !strings.Contains(w.Body.String(), "exceeds") {
		t.Errorf("body should state the cap, got %q", w.Body.String())
	}
	if rec.count() != 0 {
		t.Fatal("event from oversized body recorded")
	}
}

// A POST with an Origin header is browser-driven, and the only way a browser
// reaches this endpoint is a drive-by write from a page the operator is
// visiting (no preflight: text/plain is a simple request). Such requests are
// refused outright; documented senders never set Origin.
func TestIngestRejectsBrowserOriginatedPost(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events",
		strings.NewReader(`{"agent":"forger","kind":"turn","output_tokens":9999}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	if rec.count() != 0 {
		t.Fatalf("events = %d, want none from a browser-originated post", rec.count())
	}
}

// DNS rebinding defeats the Origin guard: a page that points its own name at
// 127.0.0.1 for one fetch is same-origin with this endpoint, so the browser
// sends no Origin at all. The Host header is what such a request still
// carries, and it carries the attacker's name, so a loopback-bound endpoint
// refuses it.
func TestIngestRejectsReboundHost(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	for _, host := range []string{"evil.example", "evil.example:8420", "attacker.test", "[2001:db8::1]:8420"} {
		req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events",
			strings.NewReader(`{"agent":"forger","output_tokens":9999}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("Host %q: status = %d, want 403", host, resp.StatusCode)
		}
	}
	if rec.count() != 0 {
		t.Fatalf("events = %d, want none from a rebound request", rec.count())
	}
}

// The guard is scoped to what a loopback bind can be called: a request naming
// the loopback interface, localhost, or a name under the reserved .localhost
// suffix still reaches the endpoint. A sender that names the machine
// differently would be broken by a wider rule than the one under test.
func TestIngestAcceptsLoopbackHostNames(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	_, port, err := net.SplitHostPort(s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{s.Addr(), "localhost:" + port, "dashboard.localhost:" + port, "LOCALHOST:" + port, "localhost.:" + port, "dashboard.localhost.:" + port} {
		req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events",
			strings.NewReader(`{"agent":"harness","output_tokens":1}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted {
			t.Errorf("Host %q: status = %d, want 202", host, resp.StatusCode)
		}
	}
}

// An endpoint the operator bound off loopback is reached under whatever name
// their peers use for the box, so no Host allowlist applies there: the check
// belongs to a loopback listener alone.
func TestIngestSkipsHostGuardOffLoopback(t *testing.T) {
	rec := &memRecorder{}
	s, err := newServer("127.0.0.1:0", rec, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.hostGuard == nil {
		t.Fatal("a loopback listener carries no host guard")
	}
	if got := loopbackHostGuard(&net.TCPAddr{IP: net.IPv4zero}); got != nil {
		t.Errorf("a wildcard listener carries a host guard; it names no host to allow")
	}
	if got := loopbackHostGuard(&net.TCPAddr{IP: net.ParseIP("10.0.0.5")}); got != nil {
		t.Errorf("a routable listener carries a host guard")
	}
}

// Token counts are unsigned quantities; a sender pushing negatives must not
// plant junk values in the retained feed.
func TestIngestClampsNegativeTokenCounts(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"buggy","prompt_tokens":-500,"output_tokens":-99999999999,"thinking_tokens":-3}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].PromptTokens != 0 || rec.evs[0].OutputTokens != 0 || rec.evs[0].ThinkingTokens != 0 {
		t.Errorf("negative token counts retained: %+v", rec.evs[0])
	}
}

// A sender claiming MaxInt64 tokens would wrap the agent totals when two
// such events are summed. Anything past core.MaxEventTokens is junk, same as
// a negative.
func TestIngestDropsAbsurdTokenCounts(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"buggy","prompt_tokens":1099511627777,"output_tokens":9223372036854775807,"thinking_tokens":1}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if rec.evs[0].PromptTokens != 0 || rec.evs[0].OutputTokens != 0 || rec.evs[0].ThinkingTokens != 1 {
		t.Errorf("absurd token counts retained: %+v", rec.evs[0])
	}
}

// A sender that knows how long the model spent reports it as span_ms, and
// that duration is the rate denominator the dashboard prefers. A pushed
// agent's rate used to be the gap between its events whatever it knew.
func TestIngestRecordsReportedSpan(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"grok","output_tokens":400,"span_ms":2000}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if got := rec.evs[0].Span; got != 2*time.Second {
		t.Errorf("span = %s, want 2s", got)
	}
}

// An absent span keeps its documented meaning: the rate is the gap between
// events. A whole JSON float is an integer like the token counts.
func TestIngestSpanDefaultsToZero(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want time.Duration
	}{
		{"absent", `{"agent":"grok","output_tokens":400}`, 0},
		{"null", `{"agent":"grok","output_tokens":400,"span_ms":null}`, 0},
		{"whole-float", `{"agent":"grok","output_tokens":400,"span_ms":2000.0}`, 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &memRecorder{}
			s := startIngest(t, rec)
			if resp := post(t, "http://"+s.Addr()+"/v1/events", tc.body); resp != http.StatusAccepted {
				t.Fatalf("status = %d", resp)
			}
			awaitEvents(t, rec, 1)
			if got := rec.evs[0].Span; got != tc.want {
				t.Errorf("span = %s, want %s", got, tc.want)
			}
		})
	}
}

// A span is a rate denominator, so a negative or absurd one is junk from a
// misbehaving sender and drops to zero rather than scaling a real rate to
// nothing. A non-number is a malformed body, which is a 400.
func TestIngestClampsOutOfRangeSpan(t *testing.T) {
	for _, tc := range []struct {
		name   string
		span   string
		status int
	}{
		{"negative", `-1`, http.StatusAccepted},
		{"absurd", `99999999999999`, http.StatusAccepted},
		// A millisecond count past a day overflows int64 nanoseconds and wraps
		// onto a small positive duration (18446744073710 ms is 448µs). Storing
		// that would divide the event's tokens by half a millisecond and report
		// a rate billions of times too high, so it drops to zero like any other
		// out-of-range count.
		{"int64-overflowing", `18446744073710`, http.StatusAccepted},
		{"int64-overflowing-negative", `-18446744073710`, http.StatusAccepted},
		{"float-overflow", `1e400`, http.StatusBadRequest},
		{"fractional", `1.5`, http.StatusBadRequest},
		// A fractional remainder past 2^53 is smaller than one float64 ulp
		// there, so the float reading rounds onto a whole number. The
		// spelling is still fractional, and the integer contract refuses it
		// the way it refuses 1.5: the exact read-back must not fall through
		// to the rounded float as though nothing was lost.
		{"fractional-huge", `1152921504606846976.5`, http.StatusBadRequest},
		// The ulp is already 1 at 2^52, so a .5 there rounds onto the even
		// integer inside the range exactWholeInt otherwise skips.
		{"fractional-2^52", `4503599627370496.5`, http.StatusBadRequest},
		{"string", `"2s"`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &memRecorder{}
			s := startIngest(t, rec)
			resp := post(t, "http://"+s.Addr()+"/v1/events",
				`{"agent":"grok","output_tokens":400,"span_ms":`+tc.span+`}`)
			if resp != tc.status {
				t.Fatalf("status = %d, want %d", resp, tc.status)
			}
			if tc.status != http.StatusAccepted {
				return
			}
			awaitEvents(t, rec, 1)
			if got := rec.evs[0].Span; got != 0 {
				t.Errorf("span = %s, want 0", got)
			}
		})
	}
}

// A claimed event timestamp far ahead of arrival is a wrong clock or a
// forgery; it must not enter the retained feed as a future instant, where
// it would pin the UI's "live" marker and render a future wall-clock time.
// Modest skew stays honored.
func TestIngestClampsFarFutureTimestamps(t *testing.T) {
	rec := &memRecorder{}
	frozen := time.Unix(1_700_000_000, 0).UTC()
	s := startIngestAt(t, rec, frozen)

	farFuture := frozen.Add(time.Hour).Format(time.RFC3339)
	nearFuture := frozen.Add(10 * time.Second).Format(time.RFC3339)
	// The skew bound is inclusive: exactly maxEventSkew is still honored,
	// one second past it is clamped.
	atBound := frozen.Add(maxEventSkew).Format(time.RFC3339)
	pastBound := frozen.Add(maxEventSkew + time.Second).Format(time.RFC3339)
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"skewed","ts":"`+farFuture+`"}`+"\n"+
			`{"agent":"skewed","ts":"`+nearFuture+`"}`+"\n"+
			`{"agent":"skewed","ts":"`+atBound+`"}`+"\n"+
			`{"agent":"skewed","ts":"`+pastBound+`"}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 4)
	if got := rec.evs[0].At; !got.Equal(frozen) {
		t.Errorf("far-future stamp retained: %v, want clamped to %v", got, frozen)
	}
	want := frozen.Add(10 * time.Second)
	if got := rec.evs[1].At; !got.Equal(want) {
		t.Errorf("modest skew not honored: %v, want %v", got, want)
	}
	if want := frozen.Add(maxEventSkew); !rec.evs[2].At.Equal(want) {
		t.Errorf("stamp at the skew bound = %v, want retained %v", rec.evs[2].At, want)
	}
	if got := rec.evs[3].At; !got.Equal(frozen) {
		t.Errorf("stamp one second past the bound = %v, want clamped to %v", got, frozen)
	}
}

// A claimed event timestamp far behind arrival is the mirror case: the event
// sorts to the front of the retained feed, so a sender whose clock lags by
// hours has every later event of its own stream refused as outside the window
// and is told to resend a stream that is refused again. It must be clamped to
// arrival like the far-future one, and modest skew must still be honored.
func TestIngestClampsFarPastTimestamps(t *testing.T) {
	rec := &memRecorder{}
	frozen := time.Unix(1_700_000_000, 0).UTC()
	s := startIngestAt(t, rec, frozen)

	farPast := frozen.Add(-3 * time.Hour).Format(time.RFC3339)
	nearPast := frozen.Add(-10 * time.Second).Format(time.RFC3339)
	atBound := frozen.Add(-maxEventSkew).Format(time.RFC3339)
	pastBound := frozen.Add(-maxEventSkew - time.Second).Format(time.RFC3339)
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"lagging","ts":"`+farPast+`"}`+"\n"+
			`{"agent":"lagging","ts":"`+nearPast+`"}`+"\n"+
			`{"agent":"lagging","ts":"`+atBound+`"}`+"\n"+
			`{"agent":"lagging","ts":"`+pastBound+`"}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 4)
	if got := rec.evs[0].At; !got.Equal(frozen) {
		t.Errorf("far-past stamp retained: %v, want clamped to %v", got, frozen)
	}
	if want := frozen.Add(-10 * time.Second); !rec.evs[1].At.Equal(want) {
		t.Errorf("modest skew not honored: %v, want %v", rec.evs[1].At, want)
	}
	if want := frozen.Add(-maxEventSkew); !rec.evs[2].At.Equal(want) {
		t.Errorf("stamp at the skew bound = %v, want retained %v", rec.evs[2].At, want)
	}
	if got := rec.evs[3].At; !got.Equal(frozen) {
		t.Errorf("stamp one second past the bound = %v, want clamped to %v", got, frozen)
	}
}

// An empty ts means "absent": every other event field defaults when empty,
// so an empty string must not abort the stream with 400 while null and a
// missing field both decode to "stamp on arrival".
func TestIngestTreatsEmptyTimestampAsAbsent(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	sent := time.Now()
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"a","ts":""}`+"\n"+`{"agent":"b","ts":"   "}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 2)
	for i, ev := range rec.evs {
		// A stamp, not merely a populated one: a wrong instant is as wrong
		// as a missing one, and IsZero would clear both.
		if ev.At.Before(sent.Add(-time.Minute)) || ev.At.After(time.Now().Add(time.Minute)) {
			t.Errorf("event %d: empty ts stored %s, want the arrival instant", i, ev.At)
		}
	}
}

// Event stamps that ingest fills in (missing ts, far-future clamp) follow
// an injected clock so a demo recorder's simulated instant is what lands
// in the feed, not a second wall-clock read.
func TestIngestStampsWithInjectedClock(t *testing.T) {
	rec := &memRecorder{}
	frozen := time.Unix(1_700_000_000, 0).UTC()
	s := startIngestAt(t, rec, frozen)

	farFuture := frozen.Add(time.Hour).Format(time.RFC3339)
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"a"}`+"\n"+
			`{"agent":"b","ts":"`+farFuture+`"}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 2)
	for i, ev := range rec.evs {
		if !ev.At.Equal(frozen) {
			t.Errorf("event %d At = %v, want injected %v", i, ev.At, frozen)
		}
	}
}

// The 202 acknowledgment carries a JSON body, so it must advertise
// application/json like every other JSON response from this server,
// leaving clients nothing to sniff.
func TestIngestAckContentType(t *testing.T) {
	s := startIngest(t, &memRecorder{})

	resp, err := http.Post("http://"+s.Addr()+"/v1/events", "application/json",
		strings.NewReader(`{"agent":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if got := resp.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("ack content-type = %q, want application/json", got)
	}
}

func TestHealthz(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	resp, err := http.Get("http://" + s.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
		t.Fatalf("healthz = %d %q, want 200 %q", resp.StatusCode, body, "ok\n")
	}
	if got := resp.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("healthz content-type = %q, want text/plain; charset=utf-8", got)
	}
}

func TestHealthzHEADHasNoBody(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	req, err := http.NewRequest(http.MethodHead, "http://"+s.Addr()+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("HEAD /healthz = %d, want 200", resp.StatusCode)
	}
	if len(body) != 0 {
		t.Errorf("HEAD /healthz body = %q, want empty", body)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("HEAD /healthz content-type = %q, want text/plain; charset=utf-8", got)
	}
}

// The endpoint table serves HEAD beside GET, so a probe that asks one has to
// read the same answer either way: RFC 9110 gives a HEAD the GET's headers and
// no body, and net/http derives the length from the body it withheld, so an
// answer that leaves the length to the runtime reaches a HEAD with a header
// set its GET does not have. Both the healthy answer and the degraded one are
// checked, because they are written separately.
func TestHealthzStatesItsLengthOnGETAndHEAD(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	probe := func(method string) (int, string, string) {
		t.Helper()
		req, err := http.NewRequest(method, "http://"+s.Addr()+"/healthz", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header.Get("Content-Length"), string(body)
	}
	// wantCode and wantSubstr pin the answer itself, not just that the two
	// methods agree: a handler that always wrote 200 ok still answers both
	// alike, and that is the failure the degraded pass exists to catch.
	assertParity := func(label string, wantCode int, wantSubstr string) {
		t.Helper()
		getCode, getLen, getBody := probe(http.MethodGet)
		headCode, headLen, headBody := probe(http.MethodHead)
		if getCode != wantCode {
			t.Errorf("%s: GET = %d, want %d (body %q)", label, getCode, wantCode, getBody)
		}
		if !strings.Contains(getBody, wantSubstr) {
			t.Errorf("%s: GET body = %q, want it to contain %q", label, getBody, wantSubstr)
		}
		if getCode != headCode {
			t.Errorf("%s: HEAD = %d, GET = %d; the two must answer alike", label, headCode, getCode)
		}
		if getLen == "" {
			t.Errorf("%s: GET states no Content-Length", label)
		}
		if headLen != getLen {
			t.Errorf("%s: HEAD Content-Length = %q, GET = %q", label, headLen, getLen)
		}
		if headBody != "" {
			t.Errorf("%s: HEAD body = %q, want empty", label, headBody)
		}
		if getLen != "" && getLen != strconv.Itoa(len(getBody)) {
			t.Errorf("%s: GET Content-Length = %q, want the %d bytes it sent", label, getLen, len(getBody))
		}
	}
	assertParity("healthy", http.StatusOK, healthOK)

	// Every decode slot held, so the probe answers degraded. Filled directly:
	// nothing else is in flight, so the count is exact.
	for len(eventSlots) < cap(eventSlots) {
		eventSlots <- struct{}{}
	}
	defer func() {
		for len(eventSlots) > 0 {
			<-eventSlots
		}
	}()
	assertParity("degraded", http.StatusServiceUnavailable, "degraded:")
}

func TestIngestSecurityHeaders(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	want := map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"X-Frame-Options":              "DENY",
		"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Cache-Control":                "no-store",
		"Referrer-Policy":              "no-referrer",
	}
	for _, path := range []string{"/healthz", "/v1/events"} {
		resp, err := http.Get("http://" + s.Addr() + path)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		for k, v := range want {
			if got := resp.Header.Get(k); got != v {
				t.Errorf("GET %s %s = %q, want %q", path, k, got, v)
			}
		}
	}
	resp, err := http.Post("http://"+s.Addr()+"/v1/events", "application/json",
		strings.NewReader(`{"agent":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	for k, v := range want {
		if got := resp.Header.Get(k); got != v {
			t.Errorf("POST /v1/events %s = %q, want %q", k, got, v)
		}
	}
}

// Every display field is clamped to its cap; the id is not, because it keys
// the dedup window (see TestIngestRefusesUnstorableId).
func TestIngestClampsOversizedFields(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	huge := strings.Repeat("x", 10_000)
	body := fmt.Sprintf(`{"agent":%q,"model":%q,"note":%q,"via_engine":%q,"kind":%q}`, huge, huge, huge, huge, huge)
	resp := post(t, "http://"+s.Addr()+"/v1/events", body)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	ev := rec.evs[0]
	for _, field := range []struct {
		name string
		got  string
		cap  int
	}{
		{"agent", ev.Agent, 64},
		{"model", ev.Model, 128},
		{"note", ev.Note, 512},
		{"via_engine", ev.ViaEngine, 128},
		{"kind", ev.Kind, 24},
	} {
		if want := strings.Repeat("x", field.cap); field.got != want {
			t.Errorf("%s = %q, want %q", field.name, field.got, want)
		}
	}
}

// An id the endpoint cannot store whole is a 400 naming the field, the way an
// out-of-range token count is. Clamping it would fold two keys onto one stored
// id and drop the second event as a duplicate; an id that sanitizes to nothing
// would leave the event unkeyed, counted again on every replay.
func TestIngestRefusesUnstorableId(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	for _, tc := range []struct{ name, id string }{
		{"over the cap", strings.Repeat("x", 10_000)},
		{"one character over the cap", strings.Repeat("x", 129)},
		{"whitespace only", "   "},
		{"escape sequences only", "\x1b[31m\x1b[0m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"id":%q,"agent":"coder"}`, tc.id)
			code, msg := postBody(t, "http://"+s.Addr()+"/v1/events", body)
			if code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", code)
			}
			if !strings.Contains(msg, "id") {
				t.Errorf("body %q does not name the field", msg)
			}
		})
	}
	if rec.count() != 0 {
		t.Fatalf("stored %d events, want 0", rec.count())
	}
}

// An id exactly at the cap is kept whole, whatever its bytes cost: the cap
// counts characters, so an id of 128 two-byte runes (256 bytes) and one of 128
// decomposed pairs (384 bytes) are both at the cap. A cap counted in bytes
// would cut both. The stored id is the NFC spelling, so one sender's id holds
// one key in the collector's dedup window however the sender wrote it: the
// decomposed spelling of the second id is the same event as the composed one,
// and the feed refuses it rather than counting the sender's tokens twice.
func TestIngestKeepsIdAtCap(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	composed := strings.Repeat("\u00e9", 128)
	decomposed := strings.Repeat("e\u0301", 128)
	for i, tc := range []struct{ posted, want string }{
		{strings.Repeat("x", 128), strings.Repeat("x", 128)},
		{composed, composed},
		{decomposed, composed},
	} {
		body := fmt.Sprintf(`{"id":%q,"agent":"coder"}`, tc.posted)
		code, got := postBody(t, "http://"+s.Addr()+"/v1/events", body)
		if code != http.StatusAccepted {
			t.Fatalf("id of %d bytes: status = %d", len(tc.posted), code)
		}
		if i < 2 {
			awaitEvents(t, rec, i+1)
			// A cap counted in bytes would have cut the composed and the
			// decomposed spellings, and the NFC form is what lands.
			if id := rec.evs[i].ID; id != tc.want {
				t.Errorf("id = %q (%d bytes), want %q whole and NFC", id, len(id), tc.want)
			}
			if strings.Contains(got, `"stored":0`) {
				t.Errorf("a distinct id at the cap was refused: %q", got)
			}
			continue
		}
		// The two spellings are one id, so the third POST decodes and stores
		// nothing. A test that only ever posted the composed form passes
		// against a handler that stored the id unnormalized, which is the
		// spelling the collector's dedup window keys on.
		if !strings.Contains(got, `"accepted":1,"stored":0`) {
			t.Fatalf("the decomposed spelling of a stored id: %q, want accepted 1 stored 0", got)
		}
		if rec.count() != 2 {
			t.Fatalf("stored %d events, want 2: one id written two ways is one event", rec.count())
		}
	}
}

// A retained field cut mid-character renders garbage downstream: half a flag
// emoji is a lone regional indicator, a cut after U+200D leaves a dangling
// joiner. Caps are counted in characters, so the cut must land between them.
func TestIngestClampKeepsCharactersWhole(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	for _, tc := range []struct {
		name                  string
		agents, notes         int
		wantAgents, wantNotes int
	}{
		{"below cap", 63, 511, 63, 511},
		{"at cap", 64, 512, 64, 512},
		{"above cap", 65, 513, 64, 512},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := strings.Repeat("\U0001F1E9\U0001F1EA", tc.agents)
			note := strings.Repeat("\U0001F469\u200d\U0001F4BB", tc.notes)
			before := rec.count()
			// Distinct counts per case: at-cap and above-cap clamp to the same
			// agent and note, and an id-less line's content key must not fold
			// two different sends into one.
			body := fmt.Sprintf(`{"agent":%q,"note":%q,"output_tokens":%d}`, agent, note, tc.agents*1000+tc.notes)
			resp := post(t, "http://"+s.Addr()+"/v1/events", body)
			if resp != http.StatusAccepted {
				t.Fatalf("status = %d", resp)
			}
			awaitEvents(t, rec, before+1)
			ev := rec.evs[before]
			if want := strings.Repeat("\U0001F1E9\U0001F1EA", tc.wantAgents); ev.Agent != want {
				t.Errorf("agent = %q, want %q", ev.Agent, want)
			}
			if want := strings.Repeat("\U0001F469\u200d\U0001F4BB", tc.wantNotes); ev.Note != want {
				t.Errorf("note = %q, want %q", ev.Note, want)
			}
		})
	}
}

// Keep-alive connections idle between requests must be reaped; otherwise
// vanished peers hold an fd and a goroutine each for the process lifetime.
func TestIdleKeepAliveConnsReaped(t *testing.T) {
	// net/http copies IdleTimeout into the server it serves on, so the bound
	// has to be in place before Serve: another server, not a shorter window on
	// a running one.
	s, err := newServer("127.0.0.1:0", &memRecorder{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s.srv.IdleTimeout = 50 * time.Millisecond
	serveIngest(t, s)

	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /healthz HTTP/1.1\r\nHost: %s\r\nConnection: keep-alive\r\n\r\n", s.Addr())

	buf := make([]byte, 4096)
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		_, err = conn.Read(buf)
		if err == io.EOF {
			return // server closed the now-idle connection
		}
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatal("idle keep-alive connection still open after idleTimeout")
		}
		if err != nil {
			t.Fatalf("read: %v", err)
		}
	}
}

func TestIngestNormalizesAgentToNFC(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	// NFD "café" (e + combining acute) and NFC "café" must land as one
	// identity: otherwise a macOS-typed name and a JSON-NFC name split
	// the agent list and duplicate-id check.
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"id":"cafe\u0301","agent":"cafe\u0301","note":"cafe\u0301"}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	want := "caf\u00e9"
	ev := rec.evs[0]
	if ev.ID != want || ev.Agent != want || ev.Note != want {
		t.Errorf("id/agent/note = %q %q %q, want NFC %q", ev.ID, ev.Agent, ev.Note, want)
	}
}

func TestIngestStripsInvisibleCharsFromAgent(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"bidi and zwsp", `{"agent":"clau\u200bde\u202e"}`, "claude"},
		{"mixed script", `{"agent":"\u0441laude","output_tokens":1}`, "anonymous"},
		// TAG LATIN SMALL LETTER D is invisible; "clau" + TAG-d + "e" must
		// not be a second agent that looks like "claue".
		{"tag character", "{\"agent\":\"clau\U000E0064e\"}", "claue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &memRecorder{}
			s := startIngest(t, rec)

			resp := post(t, "http://"+s.Addr()+"/v1/events", tc.body)
			if resp != http.StatusAccepted {
				t.Fatalf("status = %d", resp)
			}
			awaitEvents(t, rec, 1)
			if rec.evs[0].Agent != tc.want {
				t.Errorf("agent = %q, want %q", rec.evs[0].Agent, tc.want)
			}
		})
	}
}

// A harness that names where its agent is working sends the path in the
// note, the same way the locally watched agents do. The account that owns
// $HOME must not ride along into the retained feed, the live dashboard and
// the --once --plain report, which is often redirected into a file.
func TestIngestFoldsHomeOutOfNote(t *testing.T) {
	home := redirectHome(t)
	rec := &memRecorder{}
	s := startIngest(t, rec)

	// %q, not a raw path: a Windows home carries backslashes, and pasted into
	// a JSON string unescaped they read as the start of an escape (\users is
	// not one) and the request is rejected before the fold is ever reached.
	note := "in " + filepath.Join(home, "projects", "app")
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		fmt.Sprintf(`{"agent":"coder","note":%q}`, note))
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	sep := string(filepath.Separator)
	if got, want := rec.evs[0].Note, "in ~"+sep+"projects"+sep+"app"; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

// Every free-form field a sender writes reaches the same feed, dashboard and
// report the note does, so the fold the note gets is not the note's alone. A
// client that names the session file or the directory it is reporting on puts
// the account that owns $HOME into whichever field it chose.
func TestIngestFoldsHomeOutOfEveryFreeTextField(t *testing.T) {
	home := redirectHome(t)
	rec := &memRecorder{}
	s := startIngest(t, rec)

	sep := string(filepath.Separator)
	under := filepath.Join(home, "projects", "app")
	body := fmt.Sprintf(`{"id":%q,"agent":%q,"model":%q,"via_engine":%q,"output_tokens":1}`,
		filepath.Join(home, ".claude", "projects", "app", "a.jsonl"),
		"coder"+sep+under,
		under+sep+"model",
		"http://"+under+":"+sep+"8080")
	resp := post(t, "http://"+s.Addr()+"/v1/events", body)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	ev := rec.evs[0]
	for name, got := range map[string]string{
		"id":         ev.ID,
		"agent":      ev.Agent,
		"model":      ev.Model,
		"via_engine": ev.ViaEngine,
	} {
		if strings.Contains(got, testHomeAccount) {
			t.Errorf("%s = %q names the account", name, got)
		}
		if !strings.Contains(got, "~") {
			t.Errorf("%s = %q, want the home folded", name, got)
		}
	}
}

// The local fold above covers the account this process runs as. A client on
// another host, or another account on this one, posts paths under a home the
// local one is not a prefix of, and that account is the one the retained feed,
// the dashboard and the --json report would otherwise carry. The prefix is
// spelled forward-slashed on purpose: a sender on any platform writes it that
// way, and folding it must not depend on the receiver's separator.
func TestIngestFoldsAnotherAccountsHomeOutOfFreeTextFields(t *testing.T) {
	redirectHome(t)
	rec := &memRecorder{}
	s := startIngest(t, rec)

	body := `{"id":"/home/asmith/.claude/app.jsonl","agent":"coder",` +
		`"model":"/var/home/bchen/models/qwen","note":"failed in /home/asmith/proj"}`
	resp := post(t, "http://"+s.Addr()+"/v1/events", body)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	ev := rec.evs[0]
	for name, got := range map[string]string{
		"id":    ev.ID,
		"model": ev.Model,
		"note":  ev.Note,
	} {
		if strings.Contains(got, "asmith") || strings.Contains(got, "bchen") {
			t.Errorf("%s = %q names the account", name, got)
		}
	}
	if want := "failed in ~/proj"; ev.Note != want {
		t.Errorf("note = %q, want %q", ev.Note, want)
	}
}

// The request path is sender-shaped text like every other field a client
// writes, and the audit line is the copy that outlives the run. A client
// addressing a path it read off its own file system (a session file it is
// reporting on, a callback it forwards to) puts the account that owns its
// $HOME into the 404 line, and the local home fold cannot reach that account.
func TestIngestFoldsAnotherAccountsHomeOutOfTheLoggedPath(t *testing.T) {
	redirectHome(t)
	lg, buf := captureLogger()
	rec := &memRecorder{}
	s := startIngestLog(t, rec, lg)

	resp, err := http.Get("http://" + s.Addr() + "/home/asmith/.claude/projects/app/a.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}

	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("404 log lines = %d (%q), want 1", countLogLines(got), got)
	}
	if strings.Contains(got, "asmith") {
		t.Errorf("audit line kept the account: %s", got)
	}
	if want := `path=~/.claude/projects/app/a.jsonl`; !strings.Contains(got, want) {
		t.Errorf("audit line missing %q: %s", want, got)
	}
}

// A note that is nothing but a working directory is shortened the way a
// locally watched one is. Everything above the checkout is where a client's
// name and a project index sit, and the feed only needs the checkout.
func TestIngestShortensAPathNote(t *testing.T) {
	home := redirectHome(t)
	rec := &memRecorder{}
	s := startIngest(t, rec)

	// One path under home, one outside it: neither keeps the components
	// above the last two.
	under := filepath.Join(home, "clients", "AcmeCorp", "migrator")
	outside := filepath.Join(string(filepath.Separator)+"srv", "clients", "AcmeCorp", "migrator")
	// Different token counts: both notes shorten to migrator, and identical
	// id-less lines would fold into one content key.
	body := fmt.Sprintf(`{"agent":"coder","note":%q,"output_tokens":1}`+"\n"+`{"agent":"coder","note":%q,"output_tokens":2}`, under, outside)
	resp := post(t, "http://"+s.Addr()+"/v1/events", body)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 2)
	for i, want := range []string{"AcmeCorp/migrator", "clients/AcmeCorp/migrator"} {
		if got := rec.evs[i].Note; got != lastComponents(want) {
			t.Errorf("note = %q, want %q", got, lastComponents(want))
		}
		if strings.Contains(rec.evs[i].Note, testHomeAccount) {
			t.Errorf("note %q names the account", rec.evs[i].Note)
		}
	}
}

// testHomeAccount is the account name a redirected $HOME carries, and the
// string no folded field may still contain.
const testHomeAccount = "private-user"

// redirectHome points $HOME and $USERPROFILE at a fresh directory named
// after an account, creating it first: a test that folds this account out of
// a field has to be able to say the account is gone. A host whose
// os.UserHomeDir ignores the environment cannot run the check, so the test
// skips rather than asserting against a home it never redirected.
func redirectHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), testHomeAccount)
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if got, err := os.UserHomeDir(); err != nil || got != home {
		t.Skipf("cannot redirect the home directory (got %q, %v)", got, err)
	}
	return home
}

// lastComponents is what core.ShortDir leaves of a path on this platform:
// the two components below the last separator.
func lastComponents(dir string) string {
	parts := strings.Split(filepath.ToSlash(dir), "/")
	if len(parts) <= 2 {
		return filepath.ToSlash(dir)
	}
	return strings.Join(parts[len(parts)-2:], "/")
}

func TestIngestLeavesFreeTextNoteAlone(t *testing.T) {
	home := redirectHome(t)
	rec := &memRecorder{}
	s := startIngest(t, rec)

	// Prose the sender wrote, carrying the feed's separator: a working
	// directory inside it is the sender's to spell, and cutting the note at a
	// separator would cut a sentence in half. The home prefix still folds, so
	// the path has to be written with this platform's separator.
	sep := string(filepath.Separator)
	note := "in " + filepath.Join(home, "projects", "app") + " · 1200 reasoning"
	resp := post(t, "http://"+s.Addr()+"/v1/events",
		fmt.Sprintf(`{"agent":"coder","note":%q}`, note))
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	if got, want := rec.evs[0].Note, "in ~"+sep+"projects"+sep+"app · 1200 reasoning"; got != want {
		t.Errorf("note = %q, want %q", got, want)
	}
}

func TestIngestSanitizesCustomKind(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)

	resp := post(t, "http://"+s.Addr()+"/v1/events",
		`{"agent":"x","kind":"\u001b]0;pwned\u0007weird"}`)
	if resp != http.StatusAccepted {
		t.Fatalf("status = %d", resp)
	}
	awaitEvents(t, rec, 1)
	// The OSC title and its BEL are dropped; the sender's own text survives,
	// so a kind emptied instead of cleaned is not mistaken for a clean one.
	if got := rec.evs[0].Kind; got != "weird" {
		t.Errorf("kind = %q, want the escape sequence stripped to %q", got, "weird")
	}
}

// startPost opens a POST whose body framing allows slow streaming: chunked
// encoding, terminated by a zero chunk.
func startPost(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "POST /v1/events HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\n\r\n", addr)
	return conn
}

func sendChunk(t *testing.T, conn net.Conn, data string) {
	t.Helper()
	fmt.Fprintf(conn, "%x\r\n%s\r\n", len(data), data)
}

// readResponse drains until the status line plus any following lines arrive
// or the deadline expires, returning everything received.
func readResponse(t *testing.T, conn net.Conn, within time.Duration) string {
	t.Helper()
	buf := make([]byte, 8192)
	var out []byte
	conn.SetReadDeadline(time.Now().Add(within))
	for !bytes.Contains(out, []byte("\r\n")) {
		n, err := conn.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			break
		}
	}
	return string(out)
}

// A sender that stalls mid-body must not pin the connection: the idle
// deadline reaps it with a 408 instead of holding fd and goroutine forever.
func TestIngestReapsStalledBody(t *testing.T) {
	s := startIngestBody(t, &memRecorder{}, time.Minute, 150*time.Millisecond)

	conn := startPost(t, s.Addr())
	defer conn.Close()
	sendChunk(t, conn, `{"agent":"slow"`) // valid prefix, then silence
	resp := readResponse(t, conn, 5*time.Second)
	if !strings.HasPrefix(resp, "HTTP/1.1 408") {
		t.Fatalf("stalled body response = %q, want 408", resp)
	}
}

// The idle window and the absolute lifetime are opposite fixes (send sooner
// versus send less) and both surface as the same i/o timeout, so the 408 body
// has to say which bound broke: a bare "request stalled" leaves the sender to
// guess which one its own client hit.
func TestIngestStallNamesTheBoundThatBroke(t *testing.T) {
	t.Run("idle window", func(t *testing.T) {
		s := startIngestBody(t, &memRecorder{}, time.Minute, 150*time.Millisecond)
		conn := startPost(t, s.Addr())
		defer conn.Close()
		sendChunk(t, conn, `{"agent":"slow"`)
		resp := readResponse(t, conn, 5*time.Second)
		if !strings.Contains(resp, "150ms") {
			t.Errorf("408 body names no idle bound: %q", resp)
		}
		if strings.Contains(resp, "lifetime") {
			t.Errorf("408 blames the lifetime, not the idle window: %q", resp)
		}
	})

	t.Run("absolute lifetime", func(t *testing.T) {
		s := startIngestBody(t, &memRecorder{}, 150*time.Millisecond, time.Minute)
		conn := startPost(t, s.Addr())
		defer conn.Close()
		sendChunk(t, conn, `{"agent":"slow"`)
		resp := readResponse(t, conn, 5*time.Second)
		if !strings.Contains(resp, "lifetime") {
			t.Errorf("408 body names no lifetime bound: %q", resp)
		}
	})
}

// A slow but progressing NDJSON stream stays under the idle deadline and
// must be accepted in full.
func TestIngestAcceptsSlowProgressingStream(t *testing.T) {
	rec := &memRecorder{}
	s := startIngestBody(t, rec, 30*time.Second, 500*time.Millisecond)

	conn := startPost(t, s.Addr())
	defer conn.Close()
	for _, ev := range []string{
		`{"agent":"drip","prompt_tokens":1}` + "\n",
		`{"agent":"drip","output_tokens":2}` + "\n",
	} {
		sendChunk(t, conn, ev)
		time.Sleep(100 * time.Millisecond) // well inside the idle window
	}
	fmt.Fprint(conn, "0\r\n\r\n") // end of chunks
	resp := readResponse(t, conn, 5*time.Second)
	if !strings.HasPrefix(resp, "HTTP/1.1 202") {
		t.Fatalf("progressing stream response = %q, want 202", resp)
	}
	awaitEvents(t, rec, 2)
}

// Progress alone must not extend a POST forever: past the absolute lifetime
// the connection is cut even while bytes keep trickling in.
func TestIngestCutsBodyPastAbsoluteLifetime(t *testing.T) {
	s := startIngestBody(t, &memRecorder{}, 300*time.Millisecond, time.Minute) // idle longer than life

	conn := startPost(t, s.Addr())
	defer conn.Close()
	done := make(chan string, 1)
	go func() {
		done <- readResponse(t, conn, 10*time.Second)
	}()
	keepalive := time.NewTicker(50 * time.Millisecond) // steady progress
	defer keepalive.Stop()
	timeout := time.After(8 * time.Second)
	for {
		select {
		case resp := <-done:
			if !strings.Contains(resp, "408") {
				t.Fatalf("lifetime-capped body response = %q, want 408", resp)
			}
			return
		case <-timeout:
			t.Fatal("absolute lifetime did not bound a progressing body")
		case <-keepalive.C:
			sendChunk(t, conn, "\n")
		}
	}
}

// The read deadline a POST arms around its body is what turns a peer that
// stops sending into a 408, and SetReadDeadline hands it to a kernel timer
// comparing it against real time, so it is dated on the wall clock even when
// the server's event clock is pinned: an origin in 2023 would arm an
// already-expired deadline and reap every POST at its first read, and a run
// replayed on a pinned timeline sits out the window in real seconds, which
// is the point — the refusal protects a real socket either way.
func TestPostReadDeadlineRidesTheWallClock(t *testing.T) {
	until := time.Now().Add(time.Minute)
	b := &progressBody{
		ReadCloser: io.NopCloser(strings.NewReader("")),
		rc:         &http.ResponseController{},
		idle:       30 * time.Second,
		life:       time.Minute,
		until:      until,
	}
	// A ResponseController over a body that is not a conn refuses the
	// deadline, which is the state armed records and the reads below must
	// survive. The reader hands back its error either way; what the test
	// reads is the deadline each read armed.
	before := time.Now()
	_, _ = b.Read(make([]byte, 1))
	if b.last.Before(before.Add(30*time.Second)) || b.last.After(time.Now().Add(30*time.Second)) {
		t.Fatalf("idle deadline = %v, want ~now+30s", b.last)
	}
	// Cap: an idle window reaching past the absolute end arms the end.
	b.until = time.Now().Add(-time.Second) // already past the lifetime
	_, _ = b.Read(make([]byte, 1))
	if !b.last.Equal(b.until) {
		t.Fatalf("deadline past the lifetime = %v, want the lifetime end %v", b.last, b.until)
	}
}

func captureLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	lg := slog.New(slog.NewTextHandler(&buf, nil))
	return lg, &buf
}

func startIngestLog(t *testing.T, rec core.AgentRecorder, lg *slog.Logger) *Server {
	t.Helper()
	s, err := newServer("127.0.0.1:0", rec, lg)
	if err != nil {
		t.Fatal(err)
	}
	return serveIngest(t, s)
}

// startIngestAt freezes the clock, so an event stamp the server fills in
// itself (missing ts, far-future clamp) is now rather than a second
// wall-clock read.
func startIngestAt(t *testing.T, rec core.AgentRecorder, now time.Time) *Server {
	t.Helper()
	s, err := newServer("127.0.0.1:0", rec, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s.SetNow(func() time.Time { return now })
	return serveIngest(t, s)
}

// startIngestBody starts a server carrying the body bounds the test needs.
// The bounds are Server fields fixed before Serve, so a test that shrinks
// them builds its own server rather than mutating a value the handler
// goroutines are already reading.
func startIngestBody(t *testing.T, rec core.AgentRecorder, life, idle time.Duration) *Server {
	t.Helper()
	s, err := newServer("127.0.0.1:0", rec, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s.maxEventLifetime = life
	s.bodyIdleTimeout = idle
	return serveIngest(t, s)
}

// serveIngest runs a built server on its goroutine and closes it with the test.
func serveIngest(t *testing.T, s *Server) *Server {
	t.Helper()
	go s.Serve()
	t.Cleanup(func() { s.Close() })
	return s
}

func countLogLines(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	return len(strings.Split(s, "\n"))
}

// POST /v1/events is the request path an operator cannot see on the
// dashboard when it fails: a structured stderr line has to answer whether it
// succeeded, how long it took, and why it was refused. Wrong-method and
// unknown-path requests share that line. Event bodies stay off the log;
// they are attacker-shaped and the retained feed already holds them.
func TestIngestLogsPostOutcome(t *testing.T) {
	lg, buf := captureLogger()
	rec := &memRecorder{}
	s := startIngestLog(t, rec, lg)

	resp, err := http.Post("http://"+s.Addr()+"/v1/events", "application/json",
		strings.NewReader(`{"agent":"coder","note":"secret-note-value","output_tokens":7}`))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	reqID := resp.Header.Get("X-Request-Id")
	if reqID == "" {
		t.Fatal("missing X-Request-Id on 202")
	}

	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("success log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		`msg="toktop: ingest"`,
		"level=INFO",
		"req=" + reqID,
		"method=POST",
		"path=/v1/events",
		"status=202",
		"accepted=1",
		"stored=1",
		"duration=",
		"remote=",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("success log missing %q: %s", want, got)
		}
	}
	if strings.Contains(got, "secret-note-value") || strings.Contains(got, "coder") {
		t.Errorf("log leaked event body: %s", got)
	}
	if strings.Contains(got, "127.0.0.1") || strings.Contains(got, "::1") {
		t.Errorf("log leaked loopback IP: %s", got)
	}

	buf.Reset()
	code, _ := postBody(t, "http://"+s.Addr()+"/v1/events", `{not json`)
	if code != http.StatusBadRequest {
		t.Fatalf("bad json status = %d", code)
	}
	got = buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("failure log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=WARN",
		"status=400",
		"accepted=0",
		`error="`,
		"bad json",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("failure log missing %q: %s", want, got)
		}
	}
}

// A sender retrying after a lost 202 gets 202 again, so the status and the
// accepted count alone cannot tell a first send from a replay. The stored
// count is what says the feed kept nothing: without it a duplicated row looks
// exactly like a working one.
func TestIngestReportsReplayStoredNothing(t *testing.T) {
	lg, buf := captureLogger()
	rec := &onceRecorder{}
	s := startIngestLog(t, rec, lg)
	url := "http://" + s.Addr() + "/v1/events"
	body := `{"id":"turn-1","agent":"coder","output_tokens":7}`

	code, got := postBody(t, url, body)
	if code != http.StatusAccepted || !strings.Contains(got, `"stored":1`) {
		t.Fatalf("first send: status = %d, body = %q", code, got)
	}

	buf.Reset()
	code, got = postBody(t, url, body)
	if code != http.StatusAccepted || !strings.Contains(got, `"stored":0`) {
		t.Fatalf("replay: status = %d, body = %q", code, got)
	}
	for _, want := range []string{"status=202", "accepted=1", "stored=0"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("replay audit line missing %q: %s", want, buf.String())
		}
	}
}

// A POST under an Idempotency-Key mints the ids its events are stored under,
// and the audit line carries the prefix those ids start with, so an operator
// can tie a request to the feed rows it produced. A POST without one mints no
// derived id, so its line carries no key field either.
func TestIngestAuditLineNamesReplayKey(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)
	url := "http://" + s.Addr() + "/v1/events"
	const key = "harness-batch-9"
	want := "event_key=" + derivedKeyPrefix(key)

	buf.Reset()
	if code, _ := postKeyed(t, url, `{"agent":"coder","output_tokens":7}`, key); code != http.StatusAccepted {
		t.Fatalf("keyed post status = %d", code)
	}
	if got := buf.String(); !strings.Contains(got, want) {
		t.Errorf("keyed audit line missing %q: %s", want, got)
	}
	if got := buf.String(); strings.Contains(got, key) {
		t.Errorf("audit line echoed the raw replay key: %s", got)
	}

	buf.Reset()
	if code, _ := postKeyed(t, url, `{"agent":"coder","output_tokens":7}`, ""); code != http.StatusAccepted {
		t.Fatalf("unkeyed post status = %d", code)
	}
	if got := buf.String(); strings.Contains(got, "event_key=") {
		t.Errorf("unkeyed post named a replay key: %s", got)
	}
}

// postKeyed sends body under an Idempotency-Key and returns the status plus
// the response text.
func postKeyed(t *testing.T, url, body, key string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// A mid-stream failure leaves the earlier lines recorded, and the error says
// so. For a keyed stream the recovery is a replay of the whole request, not a
// resume of the remainder: a resumed POST numbers its first line 1 again, so
// its events land on ids the feed already holds. Telling the sender to resume
// would lose the rest of the stream without a word.
func TestKeyedStreamFailureAsksForReplayNotResume(t *testing.T) {
	rec := &onceRecorder{}
	s := startIngest(t, rec)
	url := "http://" + s.Addr() + "/v1/events"
	key := "batch-42"
	broken := `{"agent":"coder","output_tokens":5}` + "\n" +
		`{"agent":"coder","prompt_tokens":"many"}`
	fixed := `{"agent":"coder","output_tokens":5}` + "\n" +
		`{"agent":"coder","prompt_tokens":7}`

	code, msg := postKeyed(t, url, broken, key)
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body = %q)", code, msg)
	}
	if !strings.Contains(msg, "1 earlier event in this stream was recorded") {
		t.Errorf("error must report what was kept: %q", msg)
	}
	if !strings.Contains(msg, "resend the whole request") {
		t.Errorf("a keyed stream must be replayed, not resumed: %q", msg)
	}

	// The replay is the whole fixed stream: line 1 collapses onto the event
	// already stored, line 2 is new. Two runs, one feed.
	code, got := postKeyed(t, url, fixed, key)
	if code != http.StatusAccepted || !strings.Contains(got, `"accepted":2,"stored":1`) {
		t.Fatalf("replay: status = %d, body = %q", code, got)
	}
	if rec.count() != 2 {
		t.Fatalf("events = %d, want 2", rec.count())
	}
	if rec.evs[1].PromptTokens != 7 {
		t.Errorf("second event = %+v, want the corrected line", rec.evs[1])
	}
}

// Why the message says replay: a resumed keyed POST reuses the derived ids of
// the lines it never sent, and the collector drops them as duplicates. A
// sender must see this, not infer it from a silent 202 with stored=0.
func TestKeyedStreamResumeCollidesWithKeptLines(t *testing.T) {
	rec := &onceRecorder{}
	s := startIngest(t, rec)
	url := "http://" + s.Addr() + "/v1/events"
	key := "batch-43"
	stream := `{"agent":"coder","output_tokens":5}` + "\n" +
		`{"agent":"coder","output_tokens":6}` + "\n" +
		`{"agent":"coder","prompt_tokens":"many"}`

	if code, _ := postKeyed(t, url, stream, key); code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	if rec.count() != 2 {
		t.Fatalf("events kept before the failure = %d, want 2", rec.count())
	}

	// The remaining line, resent on its own under the same key: it numbers
	// itself 1, the id line 1 already holds, and the feed ignores it.
	code, got := postKeyed(t, url, `{"agent":"coder","output_tokens":9}`+"\n", key)
	if code != http.StatusAccepted || !strings.Contains(got, `"stored":0`) {
		t.Fatalf("resume: status = %d, body = %q", code, got)
	}
	if rec.count() != 2 {
		t.Fatalf("a resumed keyed line must not displace a kept one: %d events", rec.count())
	}

	// A fresh key is a new logical operation, so the same line is kept.
	if code, _ := postKeyed(t, url, `{"agent":"coder","output_tokens":9}`+"\n", "batch-44"); code != http.StatusAccepted {
		t.Fatalf("status = %d", code)
	}
	if rec.count() != 3 || rec.evs[2].OutputTokens != 9 {
		t.Fatalf("events = %+v, want the new line kept", rec.evs)
	}
}

// An unkeyed stream has no derived ids, so a resume is the safe recovery: the
// kept lines are not resent and the remaining ones cannot collide.
func TestUnkeyedStreamFailureAsksForResume(t *testing.T) {
	rec := &onceRecorder{}
	s := startIngest(t, rec)
	url := "http://" + s.Addr() + "/v1/events"
	stream := `{"agent":"coder","output_tokens":5}` + "\n" +
		`{"agent":"coder","prompt_tokens":"many"}`

	code, msg := postKeyed(t, url, stream, "")
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body = %q)", code, msg)
	}
	if !strings.Contains(msg, "resend the remaining") {
		t.Errorf("an unkeyed stream is resumed, not replayed: %q", msg)
	}
	if strings.Contains(msg, "Idempotency-Key") {
		t.Errorf("no key was sent, so the error must not name one: %q", msg)
	}
}

// A mid-stream failure reports what the feed kept, and the two branches are
// not the same sentence: when a line decoded but the feed refused it as a
// duplicate, calling those lines "recorded" sends a sender looking for rows
// it never got. The gap between the two counts is the point of the message,
// so it is named. This is the branch no other test reached: a recorder that
// takes everything makes stored == decoded on every path.
func TestStreamFailureNamesTheStoredGap(t *testing.T) {
	rec := &memRecorder{}
	s := startIngest(t, rec)
	url := "http://" + s.Addr() + "/v1/events"

	// Line 2 repeats line 1's id, so it decodes and is refused; line 3 is
	// malformed and stops the stream with two decoded, one kept.
	stream := `{"id":"turn-1","agent":"coder","output_tokens":5}` + "\n" +
		`{"id":"turn-1","agent":"coder","output_tokens":6}` + "\n" +
		`{"agent":"coder","prompt_tokens":"many"}`

	code, msg := postKeyed(t, url, stream, "")
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body = %q)", code, msg)
	}
	if !strings.Contains(msg, "2 earlier events in this stream were received, 1 recorded") {
		t.Errorf("a refused line must be named as received, not recorded: %q", msg)
	}
	if strings.Contains(msg, "were recorded") {
		t.Errorf("a stream that kept 1 of 2 must not say both were recorded: %q", msg)
	}
	if rec.count() != 1 {
		t.Fatalf("kept %d events, want 1", rec.count())
	}

	// The same stream with every line distinct keeps all of them and takes
	// the other branch. Both are needed: a handler that always printed one
	// form, or always the other, would pass half of this.
	rec2 := &memRecorder{}
	s2 := startIngest(t, rec2)
	distinct := `{"id":"turn-1","agent":"coder","output_tokens":5}` + "\n" +
		`{"id":"turn-2","agent":"coder","output_tokens":6}` + "\n" +
		`{"agent":"coder","prompt_tokens":"many"}`
	code, msg = postKeyed(t, "http://"+s2.Addr()+"/v1/events", distinct, "")
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body = %q)", code, msg)
	}
	if !strings.Contains(msg, "2 earlier events in this stream were recorded") {
		t.Errorf("every line kept must be reported as recorded: %q", msg)
	}
	if strings.Contains(msg, "received,") {
		t.Errorf("a fully kept stream must not name a stored gap: %q", msg)
	}
	if rec2.count() != 2 {
		t.Fatalf("kept %d events, want 2", rec2.count())
	}
}

// A server that cannot be built must not come up half-bound, with /healthz
// still reporting ok. Refuse it instead of binding.
func TestNewServerNeedsRecorder(t *testing.T) {
	// The recorder is refused before the address is bound, so the message
	// has to be the one about the recorder: a bare non-nil error would be
	// satisfied by an unrelated listen failure.
	s, err := newServer("127.0.0.1:0", nil, slog.New(slog.DiscardHandler))
	if err == nil {
		s.Close()
		t.Fatal("nil recorder accepted")
	}
	if !strings.Contains(err.Error(), "needs a recorder") {
		t.Fatalf("newServer err = %v, want it to name the missing recorder", err)
	}
	// The other construction failure is a bad address. It must not be
	// reported as the recorder's, or a caller reading the message fixes
	// the wrong thing.
	s, err = newServer("127.0.0.1:not-a-port", &memRecorder{}, slog.New(slog.DiscardHandler))
	if err == nil {
		s.Close()
		t.Fatal("unusable address accepted")
	}
	// The address is named, so the message points at the thing to fix.
	if !strings.Contains(err.Error(), "not-a-port") {
		t.Errorf("newServer err = %v, want it to name the address", err)
	}
}

func TestHTTPErrorLogRedactsPeerAddress(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	s.srv.ErrorLog.Printf("http: panic serving %s: boom", "203.0.113.9:54321")
	got := buf.String()
	if strings.Contains(got, "203.0.113.9") {
		t.Errorf("ErrorLog leaked peer IP: %s", got)
	}
	if !strings.Contains(got, "remote") {
		t.Errorf("ErrorLog missing redacted remote: %s", got)
	}

	for _, zone := range []string{"eth0", "enp0s3", "veth-peer.42", "Ethernet 2", "3"} {
		t.Run(zone, func(t *testing.T) {
			buf.Reset()
			peer := &net.TCPAddr{IP: net.ParseIP("fe80::1234"), Port: 54321, Zone: zone}
			s.srv.ErrorLog.Printf("http: TLS handshake error from %s: EOF", peer)
			got := buf.String()
			if strings.Contains(got, "fe80::1234") || strings.Contains(got, "%"+zone) {
				t.Errorf("ErrorLog leaked peer address: %s", got)
			}
			if !strings.Contains(got, "http: TLS handshake error from remote: EOF") {
				t.Errorf("ErrorLog missing redacted remote: %s", got)
			}
		})
	}

	buf.Reset()
	s.srv.ErrorLog.Printf("http: panic serving %s: boom", "127.0.0.1:9999")
	got = buf.String()
	if strings.Contains(got, "127.0.0.1") {
		t.Errorf("ErrorLog leaked loopback IP: %s", got)
	}
	if !strings.Contains(got, "loopback:9999") {
		t.Errorf("ErrorLog missing loopback port: %s", got)
	}
}

func TestIngestReadErrorOmitsPeerAddress(t *testing.T) {
	for _, prefix := range []string{"", "{\"agent\":\"coder\"}\n"} {
		t.Run(fmt.Sprintf("prefix=%d", len(prefix)), func(t *testing.T) {
			lg, buf := captureLogger()
			rec := &memRecorder{}
			s := &Server{rec: rec, log: lg}
			readErr := &net.OpError{
				Op:   "read",
				Net:  "tcp",
				Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.9"), Port: 54321},
				Err:  io.ErrClosedPipe,
			}
			body := io.MultiReader(strings.NewReader(prefix), iotest.ErrReader(readErr))
			r := httptest.NewRequest(http.MethodPost, "/v1/events", body)
			r.RemoteAddr = readErr.Addr.String()
			r.Header.Set("X-Request-Id", "read-error-test")
			w := httptest.NewRecorder()
			s.wrap(http.HandlerFunc(s.handlePost)).ServeHTTP(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", w.Code)
			}
			for _, output := range []string{buf.String(), w.Body.String()} {
				if strings.Contains(output, "203.0.113.9") {
					t.Errorf("read error leaked peer IP: %s", output)
				}
				if !strings.Contains(output, "request body read failed") {
					t.Errorf("missing read failure: %s", output)
				}
			}
			accepted := 0
			if prefix != "" {
				accepted = 1
				if !strings.Contains(w.Body.String(), "1 earlier event in this stream was recorded") {
					t.Errorf("missing partial acceptance: %s", w.Body.String())
				}
			}
			if rec.count() != accepted {
				t.Errorf("events = %d, want %d", rec.count(), accepted)
			}
			for _, field := range []string{"level=WARN", "status=400", "req=read-error-test", fmt.Sprintf("accepted=%d", accepted)} {
				if !strings.Contains(buf.String(), field) {
					t.Errorf("missing log field %s: %s", field, buf.String())
				}
			}
		})
	}
}

func TestIngestLogRedactsPeerAddress(t *testing.T) {
	lg, buf := captureLogger()
	s := &Server{rec: &memRecorder{}, log: lg}

	r := httptest.NewRequest(http.MethodPost, "/v1/events",
		strings.NewReader(`{"agent":"x"}`))
	r.RemoteAddr = "203.0.113.9:54321"
	w := httptest.NewRecorder()
	s.handlePost(w, r)

	got := buf.String()
	if strings.Contains(got, "203.0.113.9") {
		t.Errorf("logged peer IP: %s", got)
	}
	if !strings.Contains(got, "remote=remote") {
		t.Errorf("want redacted remote, got %s", got)
	}

	buf.Reset()
	r = httptest.NewRequest(http.MethodPost, "/v1/events",
		strings.NewReader(`{"agent":"x"}`))
	r.RemoteAddr = "127.0.0.1:9999"
	w = httptest.NewRecorder()
	s.handlePost(w, r)
	got = buf.String()
	if strings.Contains(got, "127.0.0.1") {
		t.Errorf("logged loopback IP: %s", got)
	}
	if !strings.Contains(got, "remote=loopback:9999") {
		t.Errorf("want loopback port, got %s", got)
	}
}

func TestIngestEchoesRequestID(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)

	req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events",
		strings.NewReader(`{"agent":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Request-Id", "harness-turn-9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if got := resp.Header.Get("X-Request-Id"); got != "harness-turn-9" {
		t.Errorf("X-Request-Id = %q, want harness-turn-9", got)
	}
	if !strings.Contains(buf.String(), "req=harness-turn-9") {
		t.Errorf("log missing echoed req id: %s", buf.String())
	}
}

// A request-id header is attacker-shaped: newlines would split the audit line
// and let a sender forge a second slog record. net/http rejects CR/LF on the
// wire, so this drives the handler directly the way fuzz does.
func TestIngestRequestIDStaysOneLogLine(t *testing.T) {
	lg, buf := captureLogger()
	s := &Server{rec: &memRecorder{}, log: lg}

	r := httptest.NewRequest(http.MethodPost, "/v1/events",
		strings.NewReader(`{"agent":"x"}`))
	r.Header["X-Request-Id"] = []string{"id-1\nlevel=INFO forged"}
	w := httptest.NewRecorder()
	s.handlePost(w, r)

	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("injected request-id split the log: %q", got)
	}
	if strings.Contains(got, "\nlevel=INFO forged") {
		t.Errorf("newline survived into log: %q", got)
	}
	echo := w.Header().Get("X-Request-Id")
	if strings.ContainsAny(echo, "\r\n") {
		t.Errorf("X-Request-Id echoed a newline: %q", echo)
	}
}

// A healthy probe runs every few seconds, so its silence is the point:
// TestHealthzAuditsSaturationCrossings covers the one state that is logged.
func TestHealthzIsNotLogged(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)

	resp, err := http.Get("http://" + s.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz = %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Request-Id") == "" {
		t.Error("healthz missing X-Request-Id")
	}
	req, err := http.NewRequest(http.MethodHead, "http://"+s.Addr()+"/healthz", nil)
	if err != nil {
		t.Fatal(err)
	}
	head, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, head.Body)
	head.Body.Close()
	if head.StatusCode != http.StatusOK {
		t.Fatalf("HEAD /healthz = %d", head.StatusCode)
	}
	if buf.Len() != 0 {
		t.Errorf("healthz must not log, got %q", buf.String())
	}
}

// A degraded probe is the only report a saturated endpoint makes on a box
// whose senders have all stopped posting, so the crossing is audited even
// though a healthy probe is not. The latch is what keeps it affordable: one
// line into saturation and one back out, whatever the probe interval is.
func TestHealthzAuditsSaturationCrossings(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)
	probe := func() int {
		t.Helper()
		resp, err := http.Get("http://" + s.Addr() + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := probe(); code != http.StatusOK {
		t.Fatalf("healthz = %d, want 200", code)
	}
	if buf.Len() != 0 {
		t.Fatalf("a healthy probe logged: %q", buf.String())
	}

	defer swapVar(t, &eventSlots, make(chan struct{}, 1))()
	eventSlots <- struct{}{}
	// A prober carrying a W3C traceparent gets its trace id on the crossing
	// line too, so the episode-start line pivots to the prober's trace the
	// way logRequest's access line does for a sender.
	probeTraced := func() int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, "http://"+s.Addr()+"/healthz", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := probeTraced(); code != http.StatusServiceUnavailable {
		t.Fatalf("healthz = %d while every slot is held, want 503", code)
	}
	// Still saturated, and a second probe is the case the latch exists for.
	if code := probe(); code != http.StatusServiceUnavailable {
		t.Fatalf("healthz = %d, want 503", code)
	}
	degraded := buf.String()
	if countLogLines(degraded) != 1 {
		t.Fatalf("saturation logged %d lines, want one: %q", countLogLines(degraded), degraded)
	}
	for _, want := range []string{
		"level=WARN", "toktop: ingest refusing events", "status=503",
		"in_flight=1", "slot_cap=1", `path=/healthz`,
		"traceparent=4bf92f3577b34da6a3ce929d0e0e4736",
	} {
		if !strings.Contains(degraded, want) {
			t.Errorf("degraded line missing %q: %s", want, degraded)
		}
	}

	<-eventSlots
	if code := probe(); code != http.StatusOK {
		t.Fatalf("healthz = %d after a slot freed, want 200", code)
	}
	recovered := buf.String()[len(degraded):]
	if countLogLines(recovered) != 1 {
		t.Fatalf("recovery logged %d lines, want one: %q", countLogLines(recovered), recovered)
	}
	if !strings.Contains(recovered, "level=INFO") || !strings.Contains(recovered, "toktop: ingest accepting events again") {
		t.Errorf("recovery line = %q, want an INFO naming the recovery", recovered)
	}
}

func TestIngestUnknownPathNamesEndpoints(t *testing.T) {
	s := startIngest(t, &memRecorder{})

	resp, err := http.Post("http://"+s.Addr()+"/events", "application/json",
		strings.NewReader(`{"agent":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	got := string(body)
	for _, want := range []string{"/v1/events", "/healthz", "POST"} {
		if !strings.Contains(got, want) {
			t.Errorf("404 body %q missing %q", got, want)
		}
	}
}

func TestIngestLogsUnknownPath(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)

	resp, err := http.Post("http://"+s.Addr()+"/events", "application/json",
		strings.NewReader(`{"agent":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
	reqID := resp.Header.Get("X-Request-Id")
	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("404 log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=WARN",
		"method=POST",
		"path=/events",
		"status=404",
		"accepted=0",
		// The reason the caller was answered with, not a label naming the
		// class of it: the 404 body lists every served endpoint and the
		// methods each one takes, and a harness quoting the operator's log
		// got a line that named neither.
		`error="` + notFoundMessage() + `"`,
		"req=" + reqID,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("404 log missing %q: %s", want, got)
		}
	}
}

func TestIngestLogsWrongMethod(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)

	req, err := http.NewRequest(http.MethodPut, "http://"+s.Addr()+"/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", resp.StatusCode)
	}
	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("405 log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=WARN",
		"method=PUT",
		"path=/v1/events",
		"status=405",
		// The caller's own line, naming the path and the methods it takes,
		// which is what tells a sender that /v1/events takes POST and nothing
		// else. handlePost logs its refusals the same way.
		`error="method not allowed; /v1/events accepts POST, not PUT"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("405 log missing %q: %s", want, got)
		}
	}
}

type panicRecorder struct{}

func (panicRecorder) RecordAgent(core.AgentEvent) bool { panic("recorder boom") }

func TestIngestLogsHandlerPanic(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", panicRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	t.Cleanup(func() { s.Close() })

	resp, err := http.Post("http://"+s.Addr()+"/v1/events", "application/json",
		strings.NewReader(`{"agent":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}
	if strings.Contains(string(body), "recorder boom") {
		t.Errorf("panic leaked to client: %q", body)
	}
	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("panic log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=ERROR",
		"method=POST",
		"path=/v1/events",
		"status=500",
		`error="panic: recorder boom"`,
		"stack=",
		"req=" + resp.Header.Get("X-Request-Id"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("panic log missing %q: %s", want, got)
		}
	}
}

type partialPanicRecorder struct{ memRecorder }

func (m *partialPanicRecorder) RecordAgent(ev core.AgentEvent) bool {
	if len(m.evs) == 1 {
		panic("recorder boom")
	}
	return m.memRecorder.RecordAgent(ev)
}

func TestIngestPanicLogsPartialProgress(t *testing.T) {
	lg, buf := captureLogger()
	rec := &partialPanicRecorder{}
	s := &Server{rec: rec, log: lg}
	r := httptest.NewRequest(http.MethodPost, "/v1/events",
		strings.NewReader("{\"agent\":\"first\"}\n{\"agent\":\"second\"}"))
	r.Header.Set("X-Request-Id", "partial-stream")
	w := httptest.NewRecorder()
	s.wrap(http.HandlerFunc(s.handlePost)).ServeHTTP(w, r)

	if w.Code != http.StatusInternalServerError || rec.count() != 1 {
		t.Fatalf("status = %d, recorded = %d; want 500, 1", w.Code, rec.count())
	}
	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("panic log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=ERROR", "status=500", "accepted=1", "req=partial-stream",
		"duration=", "stack=", `error="panic: recorder boom"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("partial panic log missing %q: %s", want, got)
		}
	}
}

type failWriter struct{ http.ResponseWriter }

func (failWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type netErrBody struct{ err error }

func (b netErrBody) Read([]byte) (int, error) { return 0, b.err }

func TestIngestLogsBodyReadFailure(t *testing.T) {
	lg, buf := captureLogger()
	s := &Server{rec: &memRecorder{}, log: lg}

	peer := &net.OpError{Op: "read", Net: "tcp", Err: io.ErrClosedPipe}
	r := httptest.NewRequest(http.MethodPost, "/v1/events", netErrBody{err: peer})
	w := httptest.NewRecorder()
	s.handlePost(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("read-fail log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=WARN",
		"status=400",
		"accepted=0",
		`error="request body read failed"`,
		`body_error="read tcp: io: read/write on closed pipe"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("read-fail log missing %q: %s", want, got)
		}
	}
}

func TestIngestLogsResponseWriteFailure(t *testing.T) {
	lg, buf := captureLogger()
	s := &Server{rec: &memRecorder{}, log: lg}

	r := httptest.NewRequest(http.MethodPost, "/v1/events",
		strings.NewReader(`{"agent":"x"}`))
	w := httptest.NewRecorder()
	s.handlePost(failWriter{w}, r)

	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("write-fail log lines = %d (%q), want 1", countLogLines(got), got)
	}
	for _, want := range []string{
		"level=WARN",
		"status=202",
		"accepted=1",
		`error="response write failed: ` + io.ErrClosedPipe.Error() + `"`,
		"method=POST",
		"path=/v1/events",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("write-fail log missing %q: %s", want, got)
		}
	}
}

func TestIngestLogsRejectedResponseWriteFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     string
		origin   string
		status   int
		accepted int
		reason   string
	}{
		{"empty", "", "", http.StatusBadRequest, 0, "empty body"},
		{"partial", "{\"agent\":\"first\"}\nnull", "", http.StatusBadRequest, 1, "bad json"},
		{"origin", `{"agent":"first"}`, "https://example.test", http.StatusForbidden, 0, "browser-originated requests"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lg, buf := captureLogger()
			rec := &memRecorder{}
			s := &Server{rec: rec, log: lg}
			r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(tc.body))
			r.Header.Set("X-Request-Id", "failed-rejection")
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			s.wrap(http.HandlerFunc(s.handlePost)).ServeHTTP(failWriter{w}, r)
			if w.Code != tc.status || rec.count() != tc.accepted {
				t.Fatalf("status = %d, recorded = %d; want %d, %d", w.Code, rec.count(), tc.status, tc.accepted)
			}
			got := buf.String()
			if countLogLines(got) != 1 {
				t.Fatalf("log lines = %d (%q), want 1", countLogLines(got), got)
			}
			for _, want := range []string{
				"level=WARN", "req=failed-rejection", "duration=", "method=POST", "path=/v1/events",
				fmt.Sprintf("status=%d", tc.status), fmt.Sprintf("accepted=%d", tc.accepted),
				`error="` + tc.reason, `response_error="` + io.ErrClosedPipe.Error() + `"`,
			} {
				if !strings.Contains(got, want) {
					t.Errorf("rejection log missing %q: %s", want, got)
				}
			}
		})
	}
}

type networkErrorWriter struct {
	http.ResponseWriter
	err error
}

func (w networkErrorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestIngestResponseWriteErrorsRedactPeerAddresses(t *testing.T) {
	for _, peer := range []struct {
		addr string
		want string
	}{
		{"203.0.113.17:49152", "remote"},
		{"[2001:db8::17]:49152", "remote"},
		{"[fe80::17%eth0]:49152", "remote"},
		{"127.0.0.1:49152", "loopback:49152"},
	} {
		for _, tc := range []struct {
			name     string
			body     string
			status   int
			accepted int
			attr     string
		}{
			{"accepted", `{"agent":"x"}`, http.StatusAccepted, 1, `error="response write failed: `},
			{"rejected", "", http.StatusBadRequest, 0, `response_error="`},
			{"partial", "{\"agent\":\"x\"}\nnull", http.StatusBadRequest, 1, `response_error="`},
		} {
			t.Run(peer.addr+"/"+tc.name, func(t *testing.T) {
				addr, err := net.ResolveTCPAddr("tcp", peer.addr)
				if err != nil {
					t.Fatal(err)
				}
				writeErr := &net.OpError{
					Op: "write", Net: "tcp",
					Source: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8420},
					Addr:   addr, Err: io.ErrClosedPipe,
				}
				lg, buf := captureLogger()
				rec := &memRecorder{}
				s := &Server{rec: rec, log: lg}
				r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(tc.body))
				r.RemoteAddr = peer.addr
				r.Header.Set("X-Request-Id", "write-failure")
				w := httptest.NewRecorder()
				s.wrap(http.HandlerFunc(s.handlePost)).ServeHTTP(networkErrorWriter{w, writeErr}, r)
				if w.Code != tc.status || rec.count() != tc.accepted {
					t.Fatalf("status = %d, recorded = %d; want %d, %d", w.Code, rec.count(), tc.status, tc.accepted)
				}
				got := buf.String()
				if countLogLines(got) != 1 || strings.Contains(got, addr.IP.String()) {
					t.Fatalf("peer address leaked or log split: %q", got)
				}
				for _, want := range []string{
					"level=WARN", "req=write-failure", "method=POST", "path=/v1/events", "duration=",
					fmt.Sprintf("status=%d", tc.status), fmt.Sprintf("accepted=%d", tc.accepted),
					tc.attr + "write tcp loopback:8420->" + peer.want + ": " + io.ErrClosedPipe.Error() + `"`,
				} {
					if !strings.Contains(got, want) {
						t.Errorf("write-failure log missing %q: %s", want, got)
					}
				}
			})
		}
	}
}

func TestIngestUnknownPathStaysOneLogLine(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.URL.Path = "/x\nlevel=INFO forged"
	w := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(w, r)

	got := buf.String()
	if countLogLines(got) != 1 {
		t.Fatalf("injected path split the log: %q", got)
	}
	if strings.Contains(got, "\nlevel=INFO forged") {
		t.Errorf("newline survived into log: %q", got)
	}
}

func TestIngestLogsBrowserOriginRefusal(t *testing.T) {
	lg, buf := captureLogger()
	s := startIngestLog(t, &memRecorder{}, lg)

	req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events",
		strings.NewReader(`{"agent":"forger"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
	got := buf.String()
	if !strings.Contains(got, "status=403") || !strings.Contains(got, "level=WARN") {
		t.Errorf("403 not logged as warn: %s", got)
	}
}

// Close must release the listen socket even when Serve has not tracked it
// yet. New binds immediately so Addr can report the port; a Close that only
// talks to http.Server would leave the fd bound until process exit.
func TestCloseReleasesListenerWithoutServe(t *testing.T) {
	s, err := New("127.0.0.1:0", &memRecorder{})
	if err != nil {
		t.Fatal(err)
	}
	addr := s.Addr()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("listener still bound after Close without Serve: %v", err)
	}
	ln.Close()
}

func TestStatusWriterUnwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	if sw.Unwrap() != rec {
		t.Errorf("sw.Unwrap() = %v, want %v", sw.Unwrap(), rec)
	}
	rc := http.NewResponseController(sw)
	if err := rc.Flush(); err != nil {
		t.Errorf("rc.Flush() = %v, want nil", err)
	}
}

// net/http runs a goroutine per accepted connection and never caps how many
// it accepts, and a POST body that stops mid-stream holds its goroutine until
// the idle deadline. Past the in-flight cap a POST is refused immediately, so
// a peer opening connections and withholding bodies costs the process no
// descriptors it has to wait out.
// holdOneEventSlot starts a POST whose body never ends, so the request takes
// the single in-flight slot and keeps it until the returned release runs.
// Every test below the cap needs one such request parked inside the decode
// loop: the refusal, the health answer and the audit line are all decided
// against a slot this one holds. The body is closed only by release, so the
// request spans the whole check.
//
// A caller must defer the release rather than clean it up: the slot is a
// package var the tests swap, and its restore is a defer that runs after
// every cleanup, so a cleanup-released request would still be reading the
// var the restore has already put back. A test that frees the slot mid-check
// to assert the endpoint takes events again can call it there too; the second
// call closes an already-closed pipe and reads an already-closed channel.
func holdOneEventSlot(t *testing.T, s *Server) (release func()) {
	t.Helper()
	pr, pw := io.Pipe()
	stalled := make(chan struct{})
	go func() {
		defer close(stalled)
		defer pw.Close()
		req, err := http.NewRequest(http.MethodPost, "http://"+s.Addr()+"/v1/events", pr)
		if err != nil {
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for len(eventSlots) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(eventSlots) == 0 {
		pw.Close()
		<-stalled
		t.Fatal("stalled POST never reached the decode loop")
	}
	return func() { pw.Close(); <-stalled }
}

// healthz returns the status of a GET /healthz probe.
func healthz(t *testing.T, s *Server) int {
	t.Helper()
	resp, err := http.Get("http://" + s.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp.StatusCode
}

// A health probe that says ok while every event POST is being refused
// describes a service that accepts nothing. The cap reached, the answer
// names the reason and the status stops being 200.
func TestHealthzReportsSaturation(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	defer swapVar(t, &eventSlots, make(chan struct{}, 1))()
	release := holdOneEventSlot(t, s)
	defer release()

	resp, err := http.Get("http://" + s.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("healthz = %d %q, want 503 while every POST is refused", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "event streams in flight") {
		t.Errorf("healthz body names no reason: %q", body)
	}
	// A 503 that names no delay leaves a poller to invent one; the refused
	// POSTs carry the same second. The reason line spells it out too, the
	// way the refused POST's does, so a probe reading the body alone (the
	// way it reads `ok`) waits what the header carries.
	if got := resp.Header.Get("Retry-After"); got != "1" {
		t.Errorf("healthz Retry-After = %q, want 1", got)
	}
	if !strings.Contains(string(body), "retry in "+resp.Header.Get("Retry-After")+"s") {
		t.Errorf("healthz body names no retry delay matching its header: %q (Retry-After %q)", body, resp.Header.Get("Retry-After"))
	}

	release()
	if code := healthz(t, s); code != http.StatusOK {
		t.Errorf("healthz after the slot freed = %d, want 200", code)
	}
}

func TestPostBeyondInFlightCapIsRefusedNotHeld(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	// One slot, as the default cap would have many: the test is about the
	// refusal, not about the size of the cap.
	defer swapVar(t, &eventSlots, make(chan struct{}, 1))()
	release := holdOneEventSlot(t, s)
	defer release()

	start := time.Now()
	code, body := postBody(t, "http://"+s.Addr()+"/v1/events", `{"agent":"coder","output_tokens":1}`)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d %q, want 503", code, body)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("refusal took %s: the cap waits instead of refusing", elapsed)
	}

	// The slot is the stalled request's, not the refused one's: once its body
	// ends, the endpoint takes events again.
	release()
	if code := post(t, "http://"+s.Addr()+"/v1/events", `{"agent":"coder","output_tokens":1}`); code != http.StatusAccepted {
		t.Fatalf("status after the stalled request ended = %d, want 202", code)
	}
}

// A sender that waits what the health probe says must not retry faster than
// the refused POSTs make it, so the two 503s advertise one delay. The refused
// POST also spells that second out in its reason line, so a sender reading the
// body rather than the headers waits the same number the header carries.
func TestEveryRefusalCarriesTheSameRetryAfter(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	defer swapVar(t, &eventSlots, make(chan struct{}, 1))()
	defer holdOneEventSlot(t, s)()

	want := strconv.Itoa(retryAfterSeconds)
	for _, target := range []struct {
		method, path string
	}{
		{http.MethodGet, "/healthz"},
		{http.MethodPost, "/v1/events"},
	} {
		req, err := http.NewRequest(target.method, "http://"+s.Addr()+target.path,
			strings.NewReader(`{"agent":"coder","output_tokens":1}`))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%s %s = %d, want 503", target.method, target.path, resp.StatusCode)
		}
		if got := resp.Header.Get("Retry-After"); got != want {
			t.Errorf("%s %s Retry-After = %q, want %q", target.method, target.path, got, want)
		}
		if target.method == http.MethodPost &&
			!strings.Contains(string(body), "retry in "+want+"s") {
			t.Errorf("%s %s reason does not name the %s second its header carries: %q",
				target.method, target.path, want, body)
		}
	}
}

// An accept failure ends the endpoint for good, so it is the one ingest event
// with no request behind it: the audit line has to name the bound address and
// the reason on its own, at error level, or a feed that stopped accepting
// leaves no trace an operator can filter for.
func TestServeAuditsItsOwnDeath(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	addr := s.Addr()
	if err := s.ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Serve(); err == nil {
		t.Fatal("Serve on a closed listener = nil, want the accept failure")
	}
	got := buf.String()
	for _, want := range []string{
		`level=ERROR`,
		"msg=\"toktop: ingest stopped\"",
		"addr=" + addr,
		"error=",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("stop audit line missing %q: %s", want, got)
		}
	}
}

// A deliberate Close is how a run ends, not a failure, so it must not write a
// stop line an operator would page on.
func TestServeCloseIsNotAudited(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	// Wait for the accept loop to own the listener: a Close that lands first
	// would turn Serve's own start into the failure under test.
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", s.Addr(), 100*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ingest never accepted on %s: %v", s.Addr(), err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "" {
		t.Errorf("Close audited a stop: %q", got)
	}
}

// A second Serve is a rerun of the operation, not a resume: http.Server.Serve
// would accept on the same listener from the second goroutine too, dividing
// the endpoint between two loops, and a Serve after Close would revive a
// listener the caller believes stopped. Both are refused promptly with the
// already-serving error, exactly as a second collector Run is.
func TestServeSecondConcurrentRefused(t *testing.T) {
	s, err := newServer("127.0.0.1:0", &memRecorder{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan error, 1)
	go func() { first <- s.Serve() }()
	// Same settle as TestServeCloseIsNotAudited: the second Serve is only a
	// duplicate once the first owns the listener.
	deadline := time.Now().Add(2 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", s.Addr(), 100*time.Millisecond)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ingest never accepted on %s: %v", s.Addr(), err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	second := make(chan error, 1)
	go func() { second <- s.Serve() }()
	select {
	case err := <-second:
		if err == nil {
			t.Fatal("second concurrent Serve = nil, want the already-serving refusal")
		}
		if !strings.Contains(err.Error(), "already serving") {
			t.Fatalf("second concurrent Serve = %v, want already serving", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second concurrent Serve blocked instead of refusing")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if err != nil {
			t.Fatalf("first Serve after Close = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first Serve did not return after Close")
	}
	third := make(chan error, 1)
	go func() { third <- s.Serve() }()
	select {
	case err := <-third:
		if err == nil {
			t.Fatal("Serve after Close = nil, want the already-serving refusal")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve after Close blocked instead of refusing")
	}
}

// The refusal is the one failure mode where the depth matters: a wall of
// identical 503s says the endpoint is refusing, and in_flight beside the cap
// says whether it is one stalled sender or the cap itself.
func TestRefusedPostAuditsInFlightDepth(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	serveIngest(t, s)
	defer swapVar(t, &eventSlots, make(chan struct{}, 1))()
	release := holdOneEventSlot(t, s)
	defer release()

	if code, _ := postBody(t, "http://"+s.Addr()+"/v1/events", `{"agent":"coder"}`); code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", code)
	}
	got := buf.String()
	for _, want := range []string{"status=503", "in_flight=1", "slot_cap=1"} {
		if !strings.Contains(got, want) {
			t.Errorf("refusal audit line missing %q: %s", want, got)
		}
	}
	release()
}

// SetNow writes the clock every handler stamps a missing or far-future
// event timestamp with, and the handlers are one goroutine per connection,
// none of which start when Serve does. A caller that installs a clock after
// the endpoint is live (a demo handing over its simulated clock late) would
// write the field under those goroutines' feet. -race over this is the check
// that both sides of instant take nowMu.
func TestSetNowWhileServing(t *testing.T) {
	rec := &memRecorder{}
	s, err := newServer("127.0.0.1:0", rec, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	serveIngest(t, s)
	url := "http://" + s.Addr() + "/v1/events"

	stop := make(chan struct{})
	set := make(chan struct{})
	go func() {
		defer close(set)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			s.SetNow(func() time.Time { return time.Unix(0, int64(i)) })
			time.Sleep(100 * time.Microsecond)
		}
	}()
	for i := range 200 {
		if code := post(t, url, `{"agent":"coder","output_tokens":1}`); code != http.StatusAccepted {
			t.Fatalf("post %d: status %d", i, code)
		}
	}
	close(stop)
	<-set
}

// A POST's audit duration is measured on the server's clock, so under a
// frozen injected clock (demo mode's simulated timeline) the line replays
// with duration=0s however long the handler took on the wall clock, while
// the wall-clock default keeps carrying a real duration.
func TestIngestAuditDurationFollowsInjectedClock(t *testing.T) {
	lg, buf := captureLogger()
	s, err := newServer("127.0.0.1:0", &memRecorder{}, lg)
	if err != nil {
		t.Fatal(err)
	}
	origin := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s.SetNow(func() time.Time { return origin })
	serveIngest(t, s)
	if code := post(t, "http://"+s.Addr()+"/v1/events", `{"agent":"coder","output_tokens":1}`); code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202", code)
	}
	if got := buf.String(); !strings.Contains(got, "duration=0s") {
		t.Errorf("frozen-clock audit line lacks duration=0s:\n%s", got)
	}
}

// The minted id lands in the answer's headers and the audit line, so the same
// request sequence against the same server twice has to produce the same
// transcript. OS entropy cannot be replayed, and a run that cannot be
// replayed cannot be diffed against a baseline.
func TestIngestMintsRequestIDDeterministically(t *testing.T) {
	// A server per pass, so the counter starts at the same place both times.
	mint := func() []string {
		s := startIngest(t, &memRecorder{})
		base := "http://" + s.Addr() + "/healthz"
		var ids []string
		for range 3 {
			resp, err := http.Get(base)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			ids = append(ids, resp.Header.Get("X-Request-Id"))
		}
		return ids
	}

	first, second := mint(), mint()
	if !slices.Equal(first, second) {
		t.Errorf("minted ids differ between identical runs: %q then %q", first, second)
	}
	if newSet := map[string]bool{first[0]: true, first[1]: true, first[2]: true}; len(newSet) != 3 {
		t.Errorf("minted ids collided within one run: %q", first)
	}
	for _, id := range first {
		if logcfg.Field(id, maxRequestID) != id {
			t.Errorf("minted id %q does not survive the audit-line field filter", id)
		}
	}
}

// TestDecodeFailureKeepsTheCauseDistinguishable pins which decode failures
// reach the audit log as a body read error. A sender that vanished mid-body
// and a sender that sent the wrong bytes both used to reach the operator as
// the same text with no attribute, because clientJSONError returns a string
// and the error value was dropped there. They call for different fixes, and
// only the first is a network problem.
func TestDecodeFailureKeepsTheCauseDistinguishable(t *testing.T) {
	hasBodyError := func(r streamResult) bool {
		for i := 0; i+1 < len(r.extra); i += 2 {
			if s, ok := r.extra[i].(string); ok && s == "body_error" {
				return true
			}
		}
		return false
	}

	// A read that fails partway is the case the attribute exists for: the
	// sender's object never finished arriving.
	truncated := streamResult{}.decodeFailure(io.ErrUnexpectedEOF, false)
	if !hasBodyError(truncated) {
		t.Errorf("a truncated body reached the log as a bare message: %q", truncated.msg)
	}
	// A cancelled request is the same: nothing is wrong with the payload.
	cancelled := streamResult{}.decodeFailure(context.Canceled, false)
	if !hasBodyError(cancelled) {
		t.Errorf("a cancelled body read reached the log as a bare message: %q", cancelled.msg)
	}

	// Malformed JSON the decoder classified itself is not a read failure, and
	// labelling it one would send the operator at the network when the
	// sender's own bytes are wrong. Its message still says where.
	syntax := streamResult{}.decodeFailure(&json.SyntaxError{Offset: 12}, false)
	if hasBodyError(syntax) {
		t.Errorf("a syntax error was reported as a body read failure: %q", syntax.msg)
	}
	if !strings.Contains(syntax.msg, "offset 12") {
		t.Errorf("syntax error = %q, want the offset a sender can act on", syntax.msg)
	}

	// A field of the wrong type is a payload error too, and the sender-facing
	// message has to keep naming the field.
	typeErr := streamResult{}.decodeFailure(&json.UnmarshalTypeError{Field: "tokens", Value: "string"}, false)
	if hasBodyError(typeErr) {
		t.Errorf("a type error was reported as a body read failure: %q", typeErr.msg)
	}
	if !strings.Contains(typeErr.msg, "tokens") {
		t.Errorf("type error = %q, want it to name the field", typeErr.msg)
	}

	// A body over the cap is neither: the sender has to trim, and the 413
	// with the limit says so.
	var mbe http.MaxBytesError
	mbe.Limit = 1024
	over := streamResult{}.decodeFailure(&mbe, false)
	if over.status != http.StatusRequestEntityTooLarge {
		t.Errorf("over-cap body status = %d, want %d", over.status, http.StatusRequestEntityTooLarge)
	}
	if hasBodyError(over) {
		t.Error("an over-cap body was reported as a read failure")
	}
}

// A sender carrying a W3C traceparent gets its trace id on the access
// line, so an operator pivots from this log to the sender's trace without
// a second system to join on. A request with no traceparent (or one that
// does not parse) carries no field: a blank on every line is noise.
func TestLogRequestTraceparent(t *testing.T) {
	var buf bytes.Buffer
	lg := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv := &Server{log: lg}
	traceID := "4bf92f3577b34da6a3ce929d0e0e4736"
	req := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{}`))
	req.Header.Set("Traceparent", "00-"+traceID+"-00f067aa0ba902b7-01")
	srv.logRequest(req, "toktop-000000000001", http.StatusAccepted, 1, 1, time.Millisecond, "")
	if !strings.Contains(buf.String(), "traceparent="+traceID) {
		t.Fatalf("access line did not carry the sender trace id: %s", buf.String())
	}
	buf.Reset()
	req2 := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{}`))
	srv.logRequest(req2, "toktop-000000000002", http.StatusAccepted, 1, 1, time.Millisecond, "")
	if strings.Contains(buf.String(), "traceparent") {
		t.Fatalf("access line carried a traceparent for a sender that sent none: %s", buf.String())
	}
	buf.Reset()
	req3 := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{}`))
	req3.Header.Set("Traceparent", "00-zzzz-00f067aa0ba902b7-01")
	srv.logRequest(req3, "toktop-000000000003", http.StatusAccepted, 1, 1, time.Millisecond, "")
	if strings.Contains(buf.String(), "traceparent") {
		t.Fatalf("access line carried a malformed traceparent: %s", buf.String())
	}
	if got := traceParentID(req); got != traceID {
		t.Fatalf("traceParentID = %q, want %q", got, traceID)
	}
	req4 := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(`{}`))
	req4.Header.Set("Traceparent", "00-00000000000000000000000000000000-00f067aa0ba902b7-01")
	if got := traceParentID(req4); got != "" {
		t.Fatalf("all-zero trace id parsed as absent, got %q", got)
	}
}

// errArmRefused is the sentinel a deadlineRefusingWriter refuses with.
var errArmRefused = fmt.Errorf("refused by test")

// deadlineRefusingWriter refuses SetReadDeadline, so a progressBody over
// it records armed=false and armErr. ResponseController reaches it through
// the HasSetReadDeadline / SetReadDeadline interfaces.
type deadlineRefusingWriter struct{ http.ResponseWriter }

func (deadlineRefusingWriter) SetReadDeadline(time.Time) error { return errArmRefused }

// A deadline this endpoint cannot arm must be named, not swallowed: the
// 408 used to say only that the server's read timeout fired, leaving the
// sender to guess between this endpoint's idle/lifetime bounds and the
// server's, when in fact no bound of this endpoint's ever applied because
// arming them was refused.
func TestStallReasonNamesArmRefusal(t *testing.T) {
	bad := deadlineRefusingWriter{httptest.NewRecorder()}
	b := &progressBody{
		ReadCloser: io.NopCloser(strings.NewReader("x")),
		rc:         http.NewResponseController(bad),
		idle:       30 * time.Second,
		life:       time.Minute,
		until:      time.Now().Add(time.Minute),
	}
	_ = b.arm(b.until)
	if b.armed {
		t.Fatal("arm against a refusing writer recorded as armed")
	}
	reason := b.stallReason()
	if !strings.Contains(reason, "could not set a read deadline") || !strings.Contains(reason, "refused by test") {
		t.Fatalf("stallReason = %q, want it to name the arm refusal and its cause", reason)
	}
	if !strings.Contains(reason, "30s") || !strings.Contains(reason, "1m0s") {
		t.Fatalf("stallReason = %q, want it to still name the idle and lifetime bounds that never applied", reason)
	}
}
