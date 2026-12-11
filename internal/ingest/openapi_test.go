package ingest

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// docs/openapi.yaml is the machine-readable form of the agent feed contract
// the README states in prose. A generator pointed at it builds a client from
// what the handlers do, so a path, a method or an answer the handlers can
// give and the file does not name is a client that cannot handle the server
// in front of it. These tests drive the real server and hold the file to that.

// openapiPathRE lists the path headings the spec declares, which sit at two
// spaces of indent under `paths:`.
var openapiPathRE = regexp.MustCompile(`(?m)^  (/[^:]*):$`)

// openapiSource reads docs/openapi.yaml.
func openapiSource(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// openapiSection is one path's block of docs/openapi.yaml, from its own
// heading to the next path or to the components section.
func openapiSection(t *testing.T, path string) string {
	t.Helper()
	lines := strings.Split(openapiSource(t), "\n")
	heading := "  " + path + ":"
	start := -1
	for i, l := range lines {
		if l == heading {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("docs/openapi.yaml documents no path %s", path)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "  /") || lines[i] == "components:" {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

// openapiCodes lists the response status codes one path's block declares, the
// way they are written there: a quoted three-digit key indented under an
// operation's responses.
var openapiCodeRE = regexp.MustCompile(`(?m)^ +"([0-9]{3})":`)

// openapiMethodRE lists the operations one path's block declares, which sit at
// the same indent under the path heading and nowhere else in it.
var openapiMethodRE = regexp.MustCompile(`(?m)^    ([a-z]+):$`)

func openapiCodes(section string) []string {
	matches := openapiCodeRE.FindAllStringSubmatch(section, -1)
	codes := make([]string, 0, len(matches))
	for _, m := range matches {
		codes = append(codes, m[1])
	}
	return codes
}

// The route table is the single source for what is served, so every entry in
// it has to be an operation the spec names, and no path may appear in the
// spec that the table does not serve.
func TestOpenAPIDocumentsEveryServedEndpoint(t *testing.T) {
	for _, e := range ingestEndpoints {
		section := openapiSection(t, e.path)
		methods := openapiMethodRE.FindAllStringSubmatch(section, -1)
		if len(methods) == 0 {
			t.Errorf("%s: docs/openapi.yaml declares no operation", e.path)
			continue
		}
		for _, m := range methods {
			if !e.serves(strings.ToUpper(m[1])) {
				t.Errorf("%s: docs/openapi.yaml documents %s, which the endpoint does not serve (it serves %s)",
					e.path, strings.ToUpper(m[1]), e.allow())
			}
		}
		for _, method := range e.methods {
			if !strings.Contains(section, "\n    "+strings.ToLower(method)+":") {
				t.Errorf("%s %s: docs/openapi.yaml documents no such operation", e.path, method)
			}
		}
	}
	served := make(map[string]bool, len(ingestEndpoints))
	for _, e := range ingestEndpoints {
		served[e.path] = true
	}
	for _, m := range openapiPathRE.FindAllStringSubmatch(openapiSource(t), -1) {
		if !served[m[1]] {
			t.Errorf("docs/openapi.yaml documents path %s, which no endpoint serves", m[1])
		}
	}
}

// The 404 is answered for a path no operation names, so driving a declared
// operation never produces it: the drives below cannot see it missing.
// Every operation has to declare it, with the same headers the chain sets,
// or a generated client meets a status its types do not know.
func TestOpenAPIDeclaresNotFoundOnEveryOperation(t *testing.T) {
	for _, e := range ingestEndpoints {
		section := openapiSection(t, e.path)
		for _, method := range e.methods {
			op := splitOperation(t, section, method)
			if !containsCode(openapiCodes(op), http.StatusNotFound) {
				t.Errorf("%s %s: docs/openapi.yaml does not declare the 404 the router answers for an unknown path",
					strings.ToUpper(method), e.path)
			}
		}
	}
}

// Every answer the handlers actually give has to be declared, per operation.
// The statuses are collected by driving the server, not read off the handler,
// so an answer nobody can produce and an answer the spec omits both fail.
//
// Every handler-written failure also states its Content-Length (net/http
// computes what http.Error writes, HEAD included), and the probe's 200/503
// state it by hand. The spec declared it on those two and on nothing else, so
// a generated client reading headers saw a failure's length as undeclared
// where the server always sends it; declaring it on every failure is the
// sibling pattern the probe already set. The runtime refusals (431 and the
// runtime's bare 400) carry none of these headers, so they are excluded.
func TestOpenAPIDeclaresContentLengthOnEveryFailure(t *testing.T) {
	src := openapiSource(t)
	if !strings.Contains(src, "#/components/headers/ContentLength") {
		t.Fatal("docs/openapi.yaml declares no ContentLength header component")
	}
	for _, e := range ingestEndpoints {
		for _, op := range splitAllOperations(t, openapiSection(t, e.path)) {
			lines := strings.Split(op, "\n")
			var code string
			var block []string
			flush := func() {
				if code == "" || code == "200" || code == "202" || code == "431" {
					return
				}
				text := strings.Join(block, "\n")
				if strings.Contains(text, "RuntimeRefusal") || strings.Contains(text, "RuntimeBadRequest") {
					return
				}
				if !strings.Contains(text, "Content-Length:") {
					t.Errorf("%s %s: docs/openapi.yaml does not declare the Content-Length the server sends",
						opName(e.path, op), code)
				}
			}
			for _, l := range lines {
				if m := openapiCodeRE.FindStringSubmatch(l); m != nil {
					flush()
					code, block = m[1], nil
				}
				block = append(block, l)
			}
			flush()
		}
	}
}

func TestOpenAPIDocumentsEveryAnswerTheServerGives(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	events := "http://" + s.Addr() + eventsPath
	health := "http://" + s.Addr() + healthPath

	postAnswers, healthAnswers := map[int]bool{}, map[int]bool{}
	note := func(answers map[int]bool, code int) { answers[code] = true }

	note(postAnswers, post(t, events, `{"agent":"coder","output_tokens":1}`))
	note(postAnswers, post(t, events, `{"agent":"coder","ts":"not-a-stamp"}`))
	note(postAnswers, post(t, events, `{"note":"`+strings.Repeat("x", maxEventBody)+`"}`))

	req, err := http.NewRequest(http.MethodPost, events, strings.NewReader(`{"agent":"coder"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "http://example.invalid")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	note(postAnswers, resp.StatusCode)

	put, err := http.NewRequest(http.MethodPut, events, nil)
	if err != nil {
		t.Fatal(err)
	}
	putResp, err := http.DefaultClient.Do(put)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	note(postAnswers, putResp.StatusCode)

	// The Host guard runs before routing, so a rebound request is refused the
	// same way on a path that is not the event one. A client generated from
	// the spec asks /healthz too, so both operations have to name the answer.
	note(postAnswers, rebound(t, http.MethodPost, events))
	note(healthAnswers, rebound(t, http.MethodGet, health))
	note(healthAnswers, rebound(t, http.MethodHead, health))

	// A body that stops mid-stream: the idle bound reaps it with a 408. The
	// bound is a field of the server that reaps it, so this needs its own
	// server rather than a shorter window on the one the rest of this test
	// drives.
	stall := startIngestBody(t, &memRecorder{}, time.Minute, 150*time.Millisecond)
	conn := startPost(t, stall.Addr())
	sendChunk(t, conn, `{"agent":"slow"`)
	stalled := readResponse(t, conn, 5*time.Second)
	conn.Close()
	if !strings.HasPrefix(stalled, "HTTP/1.1 408") {
		t.Fatalf("stalled body answer = %q, want 408", stalled)
	}
	note(postAnswers, http.StatusRequestTimeout)

	// A full eventSlots channel refuses the POST and the probe alike, which is
	// the one 503 both paths give.
	defer swapVar(t, &eventSlots, make(chan struct{}, 1))()
	eventSlots <- struct{}{}
	note(postAnswers, post(t, events, `{"agent":"coder"}`))
	note(healthAnswers, post(t, health, ""))
	<-eventSlots

	note(healthAnswers, http.StatusOK)
	note(healthAnswers, post(t, health, ""))

	// The two answers net/http gives before a handler runs, reached over a raw
	// connection because a client library cannot send a request this server
	// rejects on the wire. Both close the connection, so neither is a status
	// any operation above could collect.
	note(postAnswers, rawStatus(t, s, "POST "+eventsPath+" HTTP/1.1\r\nHost: localhost\r\nX-Request-Id: "+
		strings.Repeat("x", maxHeaderBytes*2)+"\r\nContent-Length: 0\r\n\r\n"))
	note(postAnswers, rawStatus(t, s, "NOT-A-REQUEST-LINE\r\n\r\n"))
	note(healthAnswers, rawStatus(t, s, "GET "+healthPath+" HTTP/1.1\r\nHost: localhost\r\nX-Request-Id: "+
		strings.Repeat("x", maxHeaderBytes*2)+"\r\nContent-Length: 0\r\n\r\n"))

	postCodes := openapiCodes(openapiSection(t, eventsPath))
	for code := range postAnswers {
		if !containsCode(postCodes, code) {
			t.Errorf("POST %s can answer %d, which docs/openapi.yaml does not declare (it declares %s)",
				eventsPath, code, strings.Join(postCodes, " "))
		}
	}
	healthSection := openapiSection(t, healthPath)
	getSection, headSection := splitOperations(t, healthSection)
	for code := range healthAnswers {
		if !containsCode(openapiCodes(getSection), code) {
			t.Errorf("GET %s can answer %d, which docs/openapi.yaml does not declare (it declares %s)",
				healthPath, code, strings.Join(openapiCodes(getSection), " "))
		}
		// A HEAD carries the GET's answer and no body, so it can only give the
		// statuses the GET gives.
		if !containsCode(openapiCodes(headSection), code) {
			t.Errorf("HEAD %s can answer %d, which docs/openapi.yaml does not declare (it declares %s)",
				healthPath, code, strings.Join(openapiCodes(headSection), " "))
		}
	}
}

// The 431 and the bare 400 belong to the runtime, not to a handler, so nothing
// above could have found them and the spec could be stripped of both without a
// failure. They are real answers a client meets, so they are pinned here: the
// header budget on the listener is what produces the 431, and an id that
// overruns the budget is one way to reach it. Nothing in this package may
// start writing these answers itself, which is what would make the spec's
// statement that they carry no X-Request-Id wrong.
func TestRuntimeRefusalsAreTheRuntimes(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	if got := rawStatus(t, s, "POST /v1/events HTTP/1.1\r\nHost: localhost\r\nX-Request-Id: "+
		strings.Repeat("x", maxHeaderBytes*2)+"\r\nContent-Length: 0\r\n\r\n"); got != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("a header block past the %d byte budget answered %d, want 431", maxHeaderBytes, got)
	}
	if got := rawStatus(t, s, "NOT-A-REQUEST-LINE\r\n\r\n"); got != http.StatusBadRequest {
		t.Errorf("an unparseable request line answered %d, want 400", got)
	}
}

// Every maxLength the Event schema declares is the constant the handler bounds
// that field with, and one of them (id) is refused where the rest are clamped.
// A cap that drifts in either file is a client generated against a bound the
// server does not hold, so both halves are pinned here: the number, and which
// side of it the server refuses on.
func TestOpenAPIEventCapsMatchTheBounds(t *testing.T) {
	declared := declaredCaps(t, "Event")
	want := map[string]int{
		"id":         core.AgentIDMax,
		"agent":      core.AgentNameMax,
		"model":      core.AgentModelMax,
		"kind":       core.AgentKindMax,
		"via_engine": core.AgentViaMax,
		"note":       core.AgentNoteMax,
	}
	for field, limit := range want {
		got, ok := declared[field]
		if !ok {
			t.Errorf("the Event schema declares no maxLength for %q, which the handler caps at %d", field, limit)
			continue
		}
		if got != limit {
			t.Errorf("the Event schema caps %q at %d, which the handler bounds at %d", field, got, limit)
		}
	}
	for field := range declared {
		if _, ok := want[field]; !ok {
			t.Errorf("the Event schema caps %q, which the handler does not bound", field)
		}
	}

	// The two rules the caps sit on either side of. wireEventID refuses a
	// past-the-cap id and ClampField drops the rest, so a sender that reads
	// the schema alone has to be told which field is which: a generated
	// client that treats every maxLength as a rejection loses events the
	// server accepts.
	clamped := []string{"agent", "model", "kind", "via_engine", "note"}
	for _, field := range clamped {
		if !strings.Contains(propertySection(t, "Event", field), "clamped, not refused") {
			t.Errorf("the Event schema does not say %q clamps past its cap rather than refusing it", field)
		}
	}
	// The numeric fields clamp out-of-range counts to zero the same way, and
	// the spec's prose carries the ceiling the handler clamps with. The token
	// ceiling is written as a power of two in both the schema and the README;
	// the constant beside it is what makes that spelling checkable.
	props := propertySection(t, "Event", "prompt_tokens")
	if core.MaxEventTokens != 1<<40 || !strings.Contains(props, "2^40") {
		t.Errorf("the Event schema does not name the token ceiling core.MaxEventTokens (%d) spells as 2^40", int64(core.MaxEventTokens))
	}
	if !strings.Contains(propertySection(t, "Event", "span_ms"), strconv.FormatInt(maxSpanMs, 10)) {
		t.Errorf("the Event schema does not name the span bound (%d ms) the handler clamps with", maxSpanMs)
	}
	// The two bounds a sender sizes its request against, quoted as literals
	// in the examples list rather than in a property: a generated client reads
	// that list to decide what it may send, so a constant drifting under it
	// turns the answer a sender gets into one nothing told it about. Every
	// other test here drives the server against the constants themselves, so
	// a change to the constant alone would pass the whole file.
	bodyCap := strconv.Itoa(maxEventBody)
	if !strings.Contains(openapiSource(t), "exceeds "+bodyCap+" byte cap") {
		t.Errorf("the 413 example does not name the %s-byte body cap maxEventBody enforces", bodyCap)
	}
	streamCap := strconv.Itoa(maxInFlightEvents)
	if !strings.Contains(openapiSource(t), "at most "+streamCap+" event streams") {
		t.Errorf("the 503 example does not name the %s-stream cap maxInFlightEvents enforces", streamCap)
	}
	// The id cap is quoted as a literal twice over: in the 400 the server
	// sends and in the examples list, both as 128. The table above only ever
	// compares the schema against the constant, so a change to the constant
	// moves both sides together and every test in this file still passes; the
	// number a sender reads off the 400 is the one that has to stay put.
	if idCap := strconv.Itoa(core.AgentIDMax); idCap != "128" ||
		!strings.Contains(openapiSource(t), "bad id: must be at most "+idCap+" characters") {
		t.Errorf("the 400 example does not name the %d-character id cap the handler refuses at, spelled 128 in the spec and the README", core.AgentIDMax)
	}
	// The ledger's two bounds, spelled the same way in the schema's prose and
	// in the README row: a sender that backs off for less than the horizon
	// gets its replay deduplicated, and one that holds more than the ledger's
	// count does not. Both are why a retry is safe, and both move with their
	// constants unless one of them is pinned against the published spelling.
	horizon := int(core.AgentIDHorizon / time.Minute)
	if horizon != 15 || !strings.Contains(openapiSource(t), "last "+strconv.Itoa(horizon)+" minutes is ignored") {
		t.Errorf("the schema does not name the %d-minute dedup horizon core.AgentIDHorizon enforces, spelled 15 in the spec and the README", horizon)
	}
	if ledgerMax := strconv.Itoa(core.AgentIDLedgerMax); ledgerMax != "7200" ||
		!strings.Contains(openapiSource(t), "fewer than "+ledgerMax+" ids") {
		t.Errorf("the schema does not name the %d-id ledger bound core.AgentIDLedgerMax enforces, spelled 7200 in the spec and the README", core.AgentIDLedgerMax)
	}
	// The same ceilings as machine-readable bounds. The prose above is what a
	// reader gets, but a client generator reads the schema and nothing else,
	// and `minimum: 0` with no `maximum` reads as "any count up to int64":
	// the generated sender writes values the server silently clamps, and the
	// totals it expected never arrive. Each maximum is the constant the
	// handler clamps with, so a bound that drifts in either file fails here
	// rather than in a sender's token count.
	numericCaps := map[string]int64{
		"prompt_tokens":   core.MaxEventTokens,
		"output_tokens":   core.MaxEventTokens,
		"thinking_tokens": core.MaxEventTokens,
		"span_ms":         maxSpanMs,
	}
	for field, want := range numericCaps {
		section := propertySection(t, "Event", field)
		if !strings.Contains(section, "maximum: "+strconv.FormatInt(want, 10)) {
			t.Errorf("the Event schema declares no maximum: %d for %q, which the handler clamps at", want, field)
		}
	}
}

// declaredCaps maps each property of one schema to the maxLength it declares.
func declaredCaps(t *testing.T, name string) map[string]int {
	t.Helper()
	caps := map[string]int{}
	for _, prop := range declaredProps(t, name) {
		for _, line := range strings.Split(propertySection(t, name, prop), "\n") {
			v, ok := strings.CutPrefix(strings.TrimSpace(line), "maxLength: ")
			if !ok {
				continue
			}
			n, err := strconv.Atoi(v)
			if err != nil {
				t.Fatalf("schema %s property %s declares maxLength %q, which is not a number", name, prop, v)
			}
			caps[prop] = n
		}
	}
	return caps
}

// propertySection is one property's block of a schema, from its own key at
// eight spaces to the next key at the same indent.
func propertySection(t *testing.T, schema, prop string) string {
	t.Helper()
	lines := strings.Split(schemaSection(t, schema), "\n")
	heading := "        " + prop + ":"
	start := -1
	for i, l := range lines {
		if l == heading {
			start = i
			continue
		}
		if start >= 0 && strings.HasPrefix(l, "        ") && !strings.HasPrefix(l, "         ") {
			return strings.Join(lines[start:i], "\n")
		}
	}
	if start < 0 {
		t.Fatalf("schema %s declares no property %q", schema, prop)
	}
	return strings.Join(lines[start:], "\n")
}

// schemaSection is one named block of docs/openapi.yaml's components section,
// from its own heading to the next schema at the same indent.
func schemaSection(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	heading := "    " + name + ":"
	start := -1
	for i, l := range lines {
		if l == heading {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("docs/openapi.yaml declares no schema %s", name)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "    ") && !strings.HasPrefix(lines[i], "     ") {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

// openapiProps lists the property names one schema block declares, the way
// they are written there: a bare key at eight spaces, under properties.
var openapiProps = regexp.MustCompile(`(?m)^ {8}([a-z_]+):$`)

// declaredProps returns the properties one schema names, in the order the file
// lists them.
func declaredProps(t *testing.T, name string) []string {
	t.Helper()
	section := schemaSection(t, name)
	_, body, ok := strings.Cut(section, "\n      properties:\n")
	if !ok {
		t.Fatalf("docs/openapi.yaml schema %s declares no properties block", name)
	}
	props := make([]string, 0, 8)
	for _, m := range openapiProps.FindAllStringSubmatch(body, -1) {
		props = append(props, m[1])
	}
	if len(props) == 0 {
		t.Fatalf("docs/openapi.yaml schema %s declares no properties", name)
	}
	return props
}

// The Event schema is what a client generator builds its sender from, and the
// decoder is what actually reads the body. Nothing tied the two together: a
// field added to the struct or dropped from it reached senders as an accepted
// input no document describes, or as a documented one that silently vanishes.
func TestOpenAPIEventSchemaMatchesTheDecoder(t *testing.T) {
	declared := declaredProps(t, "Event")
	for _, name := range wireFields(t) {
		if !slices.Contains(declared, name) {
			t.Errorf("POST /v1/events decodes %q, which the Event schema does not declare; a generated sender cannot send it", name)
		}
	}
	wire := wireFields(t)
	for _, name := range declared {
		if !slices.Contains(wire, name) {
			t.Errorf("the Event schema declares %q, which POST /v1/events does not decode; a generated sender's value is dropped", name)
		}
	}
}

// Every Event field sent as null reads as one left out: the schema prose
// says so for the whole object, the README field rows say so field by
// field, and the decoder does it by leaving the zero value in place. The
// machine-readable types disagreed: a plain string/integer type with no
// null in the type array is, in OpenAPI 3.1, a schema that rejects null,
// so a generated sender built from the spec could not send the
// null-valued payload a hand-written sender sends every day. The types
// now name null on every property, and this drives the server with a
// null in every field at once so the two halves cannot drift apart
// again: a property dropping its null fails the read, and a decoder
// that started refusing null fails the send.
func TestOpenAPIEventFieldsAcceptNullAsWritten(t *testing.T) {
	for _, name := range declaredProps(t, "Event") {
		section := propertySection(t, "Event", name)
		if !strings.Contains(section, `"null"`) {
			t.Errorf("the Event schema types %q without null, which the handler reads as an absent field; a generated sender cannot send it", name)
		}
	}
	s := startIngest(t, &memRecorder{})
	body := `{"id":null,"ts":null,"agent":null,"model":null,"kind":null,` +
		`"prompt_tokens":null,"output_tokens":null,"thinking_tokens":null,` +
		`"via_engine":null,"span_ms":null,"note":null}`
	code, resp := postBody(t, "http://"+s.Addr()+eventsPath, body)
	if code != http.StatusAccepted {
		t.Errorf("an all-null event answered %d (%q), want 202: null reads as absent on every field", code, resp)
	}
}

// The same pairing on the other side of the request: the ack the handler writes
// and the Ack schema the file declares. An answer carrying a field the schema
// omits breaks a typed client, and one missing a field it declares leaves a
// client reading a zero it cannot tell from a real count.
func TestOpenAPIAckSchemaMatchesTheAnswer(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	code, body := postBody(t, "http://"+s.Addr()+eventsPath, `{"agent":"coder","output_tokens":7}`)
	if code != http.StatusAccepted {
		t.Fatalf("POST %s answered %d, want 202", eventsPath, code)
	}
	var ack map[string]any
	if err := json.Unmarshal([]byte(body), &ack); err != nil {
		t.Fatalf("ack is not JSON: %v", err)
	}
	declared := declaredProps(t, "Ack")
	for name := range ack {
		if !slices.Contains(declared, name) {
			t.Errorf("the 202 ack carries %q, which the Ack schema does not declare", name)
		}
	}
	for _, name := range declared {
		if _, ok := ack[name]; !ok {
			t.Errorf("the Ack schema declares %q, which the 202 ack does not carry", name)
		}
	}
}

// Every answer is correlated, so a sender can tie one to its audit line, and
// the spec declares X-Request-Id on every status it lists. The header is set
// ahead of routing, so the answers a client handles least, the wrong-method
// and the refused-host ones, are the ones a client would otherwise find
// without it.
func TestEveryAnswerCarriesTheRequestId(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	base := "http://" + s.Addr()
	cases := []struct {
		method, path, host string
	}{
		{http.MethodGet, healthPath, ""},
		{http.MethodGet, eventsPath, ""},
		{http.MethodGet, "/v1/nothing", ""},
		{http.MethodGet, healthPath, "toktop.example.invalid"},
	}
	for _, c := range cases {
		req, err := http.NewRequest(c.method, base+c.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.host != "" {
			req.Host = c.host
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("X-Request-Id"); got == "" {
			t.Errorf("%s %s answered %d with no X-Request-Id, which docs/openapi.yaml declares on it",
				c.method, c.path, resp.StatusCode)
		}
	}
}

// An operation that declares the X-Request-Id answer header has to accept the
// header as a request parameter too, or a client generated from the spec is
// told its id comes back and given no way to send one. The wrap chain reads
// the header ahead of routing, so the probe and its rejections take one on
// every path; the POST declared it and the probe did not.
func TestRequestIDIsAcceptedWhereItIsEchoed(t *testing.T) {
	for _, e := range ingestEndpoints {
		section := openapiSection(t, e.path)
		for _, op := range splitAllOperations(t, section) {
			if !strings.Contains(op, `X-Request-Id:`) {
				continue
			}
			if !strings.Contains(op, `#/components/parameters/RequestId`) {
				t.Errorf("%s declares the X-Request-Id answer but not the request parameter", opName(e.path, op))
			}
		}
	}
}

// The other half of the same pair, driven rather than read: a sender's own id
// comes back on the probe the way it already comes back on the POST. A probe
// that dropped it would break correlation for the one request a client makes
// continuously, and the spec above promises the echo on both.
func TestProbeEchoesTheRequestID(t *testing.T) {
	s := startIngest(t, &memRecorder{})
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		req, err := http.NewRequest(method, "http://"+s.Addr()+healthPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Request-Id", "probe-7")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("X-Request-Id"); got != "probe-7" {
			t.Errorf("%s /healthz answered X-Request-Id %q, want the request's own", method, got)
		}
	}
}

func containsCode(codes []string, code int) bool {
	for _, c := range codes {
		if c == strconv.Itoa(code) {
			return true
		}
	}
	return false
}

// rawStatus writes a request verbatim over its own connection and returns the
// status the server answers, for the refusals net/http makes before a handler
// runs: a header block past maxHeaderBytes and an unparseable request line. A
// client library cannot send either and read the answer, so the only way to
// hold the spec to them is to speak the wire here.
func rawStatus(t *testing.T, s *Server, request string) int {
	t.Helper()
	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte(request)); err != nil {
		t.Fatal(err)
	}
	answer := readResponse(t, conn, 5*time.Second)
	m := regexp.MustCompile(`^HTTP/1\.[01] (\d{3}) `).FindStringSubmatch(answer)
	if m == nil {
		t.Fatalf("no status line in the answer to a raw request: %q", answer)
	}
	code, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// rebound sends a request addressed to a name that is not this machine, the
// way a page that resolved its own name to 127.0.0.1 does, and returns the
// status the endpoint answers. The listener is loopback-bound, so the Host
// guard is the one that refuses it.
func rebound(t *testing.T, method, url string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(`{"agent":"coder"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "toktop.example.invalid"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("%s %s with a foreign Host answered %d, want 403", method, url, resp.StatusCode)
	}
	return resp.StatusCode
}

// splitAllOperations cuts a path block into one string per operation, by the
// method keys the block declares, so a check can run over every operation
// rather than the GET/HEAD pair one path happens to serve.
func splitAllOperations(t *testing.T, section string) []string {
	t.Helper()
	lines := strings.Split(section, "\n")
	start := map[string]int{}
	for i, l := range lines {
		if m := openapiMethodRE.FindStringSubmatch(l); m != nil {
			start[m[1]] = i
		}
	}
	if len(start) == 0 {
		t.Fatalf("no operation found in the section")
	}
	keys := make([]string, 0, len(start))
	for k := range start {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ops := make([]string, 0, len(keys))
	for n, key := range keys {
		end := len(lines)
		if n+1 < len(keys) {
			end = start[keys[n+1]]
		}
		ops = append(ops, strings.Join(lines[start[key]:end], "\n"))
	}
	return ops
}

// opName names one operation for a failure message, by the path it was cut
// from and the method heading it starts with.
func opName(path, op string) string {
	if m := openapiMethodRE.FindStringSubmatch(op); m != nil {
		return path + " " + strings.ToUpper(m[1])
	}
	return path
}

// splitOperation cuts one operation out of a path block, by the method key
// the block declares for it.
func splitOperation(t *testing.T, section, method string) string {
	t.Helper()
	lower := strings.ToLower(method)
	lines := strings.Split(section, "\n")
	start := -1
	for i, l := range lines {
		if m := openapiMethodRE.FindStringSubmatch(l); m != nil && m[1] == lower {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("%s: docs/openapi.yaml declares no %s operation", section, lower)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if openapiMethodRE.MatchString(lines[i]) {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

// splitOperations cuts a path block into its GET and HEAD operations, by the
// method keys the same block declares.
func splitOperations(t *testing.T, section string) (get, head string) {
	t.Helper()
	lines := strings.Split(section, "\n")
	start := map[string]int{}
	for i, l := range lines {
		if m := openapiMethodRE.FindStringSubmatch(l); m != nil {
			start[m[1]] = i
		}
	}
	gi, hi := start["get"], start["head"]
	if gi < 0 || hi < 0 {
		t.Fatalf("%s: docs/openapi.yaml declares no get/head pair", healthPath)
	}
	if gi > hi {
		gi, hi = hi, gi
	}
	return strings.Join(lines[gi:hi], "\n"), strings.Join(lines[hi:], "\n")
}

// The examples a client generator copies out of the spec. Nothing tied them to
// the handlers: an example whose field is one the decoder drops, or whose
// value the endpoint answers 400 to, teaches a sender the wrong request, and
// an ack example whose counts no request could produce teaches it to read a
// pair that never arrives. Each is run through the code that reads the wire.

// The Event example is a body the endpoint accepts, spelled in the fields the
// Event schema declares and in nothing else: a generator copies the example
// verbatim, so a field here that the schema omits is a field whose value
// vanishes on the way in.
func TestOpenAPIEventExampleIsAcceptedAsWritten(t *testing.T) {
	example := exampleObject(t, `#/components/schemas/Event"`)
	var wire map[string]json.RawMessage
	if err := json.Unmarshal([]byte(example), &wire); err != nil {
		t.Fatalf("the application/json request example is not a JSON object: %v\n%s", err, example)
	}
	for name := range wire {
		if !slices.Contains(declaredProps(t, "Event"), name) {
			t.Errorf("the request example sends %q, which the Event schema does not declare; a sender copying it loses the field", name)
		}
	}
	if _, ok := wire["id"]; !ok && !exampleKeysRequest(t) {
		t.Errorf("the request example carries no id and the operation it documents names no Idempotency-Key, " +
			"so a sender copying the body alone double-counts every replay")
	}
	accepted := acceptsExampleBody(t, example)
	if !accepted {
		t.Errorf("the request example is refused by eventFromWire:\n%s", example)
	}
}

// The NDJSON example line by line, since a stream is decoded one object at a
// time and a bad line in the middle keeps only what came before it.
func TestOpenAPINDJSONExampleIsAcceptedLineByLine(t *testing.T) {
	lines := exampleBlock(t, "One Event object per line.")
	if len(lines) == 0 {
		t.Fatal("the application/x-ndjson example is empty")
	}
	for _, line := range lines {
		if kind := jsonRootKind([]byte(line)); kind != "object" {
			t.Errorf("an NDJSON example line is a %s, not an object: %s", kind, line)
			continue
		}
		if !acceptsExampleBody(t, line) {
			t.Errorf("an NDJSON example line is refused by eventFromWire: %s", line)
		}
	}
}

// The ack example is a pair the handler can write: both counts the Ack schema
// declares, both whole, and stored never above accepted, which is the one
// ordering the feed holds to (it decodes every line and can only keep a
// subset).
func TestOpenAPIAckExampleIsAPairTheHandlerCanWrite(t *testing.T) {
	example := exampleObject(t, `#/components/schemas/Ack"`)
	var ack map[string]int
	if err := json.Unmarshal([]byte(example), &ack); err != nil {
		t.Fatalf("the 202 example is not a JSON object of whole numbers: %v\n%s", err, example)
	}
	for _, name := range declaredProps(t, "Ack") {
		if _, ok := ack[name]; !ok {
			t.Errorf("the 202 example carries no %q, which the Ack schema declares", name)
		}
	}
	for name := range ack {
		if !slices.Contains(declaredProps(t, "Ack"), name) {
			t.Errorf("the 202 example carries %q, which the Ack schema does not declare", name)
		}
	}
	if ack["stored"] > ack["accepted"] {
		t.Errorf("the 202 example reads accepted %d, stored %d; the feed can only keep a subset of what the wire carried",
			ack["accepted"], ack["stored"])
	}
}

// The operation's prose spells out what a replay reads on its answer, since
// the Ack schema cannot: the pair is two integers whose relation depends on
// what the request carried. Both claims are read off the spec and checked
// against a second send, so a prose example that stopped describing the
// handler fails here rather than reaching a sender as a promise about its own
// counts.
// The Reason schema's examples are the one-line answers a sender reads instead
// of a status line, so they are the strings a client parses. Nothing held them
// to the server: the file carries them by hand next to code that builds each
// one, and a bound that moved under a fixed spelling leaves a generated client
// matching on a line the server no longer writes. Each example that names a
// constant is therefore pinned against that constant, and the two that come
// from the route table are pinned against what the router writes.
func TestReasonExamplesAreAnswersTheServerWrites(t *testing.T) {
	want := []string{
		notFoundMessage(),
		"method not allowed; /v1/events accepts POST, not PUT",
		"event stream exceeds " + strconv.Itoa(maxEventBody) + " byte cap",
		fmt.Sprintf("at most %d event streams are decoded at once; retry in %ds",
			maxInFlightEvents, retryAfterSeconds),
		fmt.Sprintf("degraded: %d/%d event streams in flight; events are being refused; retry in %ds",
			maxInFlightEvents, maxInFlightEvents, retryAfterSeconds),
	}
	listed := make([]string, 0, 8)
	for _, line := range exampleList(t, "Reason", "examples:") {
		reason, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
		if !ok {
			t.Errorf("the Reason examples list holds a line that is not an example: %s", line)
			continue
		}
		listed = append(listed, strings.Trim(strings.TrimSpace(reason), `"`))
	}
	for _, w := range want {
		if !slices.Contains(listed, w) {
			t.Errorf("the Reason schema does not list %q, which the handlers write", w)
		}
	}
}

// The operation's prose spells out what a replay reads on its answer, since
// the Ack schema cannot: the pair is two integers whose relation depends on
// what the request carried. Both claims are read off the spec and checked
// against a second send, so a prose example that stopped describing the
// handler fails here rather than reaching a sender as a promise about its own
// counts.
func TestOpenAPIReplayProseNamesTheAckAReplayReads(t *testing.T) {
	desc := openapiOperationDescription(t, eventsPath, "recordEvents")
	body := ndjsonEvent("a") + "\n" + ndjsonEvent("b")

	// One server per key, so the first send is what the second replays.
	read := func(key string) string {
		t.Helper()
		s := startIngest(t, &onceRecorder{})
		url := "http://" + s.Addr() + eventsPath
		send := func() string {
			t.Helper()
			req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			if key != "" {
				req.Header.Set("Idempotency-Key", key)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusAccepted {
				t.Fatalf("POST %s answered %d, want 202", eventsPath, resp.StatusCode)
			}
			return strings.TrimSpace(string(raw))
		}
		if first := send(); first != `{"accepted":2,"stored":2}` {
			t.Fatalf("the first send answered %s, want both lines stored", first)
		}
		return send()
	}

	// The key mints ids, so the replay lands on keys the feed already holds
	// and keeps nothing. Without one each line derives its key from its
	// own content, which a byte-for-byte resend collides with the same way.
	keyed, unkeyed := read("replay-prose"), read("")
	if keyed != `{"accepted":2,"stored":0}` {
		t.Errorf("a keyed replay answered %s, which the operation's prose would then misreport", keyed)
	}
	if unkeyed != `{"accepted":2,"stored":0}` {
		t.Errorf("an unkeyed replay answered %s; the content-derived keys suppress it, so nothing is stored again", unkeyed)
	}
	for _, ack := range []string{keyed, unkeyed} {
		if !strings.Contains(desc, "`"+ack+"`") {
			t.Errorf("the operation's prose does not name the ack a replay reads, %s:\n%s", ack, desc)
		}
	}
}

// openapiOperationDescription is one operation's description block, folded the
// way a reader sees it: the file wraps it across lines at the column width.
func openapiOperationDescription(t *testing.T, path, operation string) string {
	t.Helper()
	lines := strings.Split(openapiSection(t, path), "\n")
	start := -1
	for i, l := range lines {
		if l == "      operationId: "+operation {
			// The description is the block scalar above the operationId.
			for j := i - 1; j >= 0; j-- {
				if strings.HasPrefix(lines[j], "      description: |") {
					start = j + 1
					break
				}
				if strings.HasPrefix(lines[j], "      ") && !strings.HasPrefix(lines[j], "        ") {
					break
				}
			}
			break
		}
	}
	if start < 0 {
		t.Fatalf("docs/openapi.yaml operation %s declares no description", operation)
	}
	// The block scalar continues while the lines are indented past the key and
	// carries at least one blank line between paragraphs; a blank line here is
	// a paragraph break, not the end of the block.
	var out []string
	for _, l := range lines[start:] {
		if strings.TrimSpace(l) == "" {
			out = append(out, "")
			continue
		}
		if !strings.HasPrefix(l, "        ") {
			break
		}
		out = append(out, l)
	}
	if len(out) == 0 {
		t.Fatalf("docs/openapi.yaml operation %s has an empty description", operation)
	}
	return strings.Join(strings.Fields(strings.Join(out, " ")), " ")
}

// ndjsonEvent is one NDJSON line naming agent, with a token count so the
// two lines of a body are distinguishable in the feed.
func ndjsonEvent(agent string) string {
	return fmt.Sprintf(`{"agent":%q,"output_tokens":1}`, agent)
}

// acceptsExampleBody reports whether one example object decodes and passes the
// field checks a real POST runs, the same path a request takes.
func acceptsExampleBody(t *testing.T, body string) bool {
	t.Helper()
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return false
	}
	var wire agentEventWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Errorf("the example is not an Event the wire struct decodes: %v\n%s", err, body)
		return false
	}
	_, err := eventFromWire(wire)
	return err == nil
}

// exampleKeysRequest reports whether the operation carrying the Event example
// names an Idempotency-Key, the request-level key that covers an id-less body.
func exampleKeysRequest(t *testing.T) bool {
	t.Helper()
	return strings.Contains(openapiSection(t, eventsPath), "#/components/parameters/IdempotencyKey")
}

// exampleObject returns the example block following anchor as one JSON object.
// The block mappings the spec writes for these two are flat, so the pairs are
// spelled back as JSON: an integer value stays a number and anything else is
// the string the plain scalar already is.
func exampleObject(t *testing.T, anchor string) string {
	t.Helper()
	block := exampleBlock(t, anchor)
	if len(block) == 0 {
		t.Fatalf("docs/openapi.yaml declares no example after %q", anchor)
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, line := range block {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			t.Fatalf("example line %q is not a flat key/value pair; this reader handles one level only:\n%s", line, strings.Join(block, "\n"))
		}
		if i > 0 {
			b.WriteByte(',')
		}
		name, err := json.Marshal(strings.TrimSpace(key))
		if err != nil {
			t.Fatal(err)
		}
		b.Write(name)
		b.WriteByte(':')
		value = strings.TrimSpace(value)
		if _, err := strconv.Atoi(value); err == nil {
			b.WriteString(value)
			continue
		}
		quoted, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(quoted)
	}
	b.WriteByte('}')
	return b.String()
}

// exampleBlock returns the lines belonging to the first `example:` key after
// the line containing anchor, at any depth: the body of a block mapping or of
// a block scalar, verbatim, up to the first line back at or left of the key's
// indent.
func exampleBlock(t *testing.T, anchor string) []string {
	t.Helper()
	lines := strings.Split(openapiSource(t), "\n")
	start := -1
	for i, l := range lines {
		if strings.Contains(l, anchor) {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("docs/openapi.yaml names no %q to anchor an example on", anchor)
	}
	key := -1
	for i := start + 1; i < len(lines); i++ {
		// A block scalar carries its indicator on the key's own line
		// (`example: |`), so the tail after the colon is either empty or that
		// indicator, and nothing else may sit there.
		rest, ok := strings.CutPrefix(strings.TrimSpace(lines[i]), "example:")
		rest = strings.TrimSpace(rest)
		if ok && (rest == "" || rest == "|" || rest == ">" || rest == "|-" || rest == ">-") {
			key = i
			break
		}
	}
	if key < 0 {
		t.Fatalf("docs/openapi.yaml declares no example after %q", anchor)
	}
	indent := len(lines[key]) - len(strings.TrimLeft(lines[key], " "))
	var out []string
	for _, l := range lines[key+1:] {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(l)-len(strings.TrimLeft(l, " ")) <= indent {
			break
		}
		out = append(out, l)
	}
	return out
}

// exampleList returns the entries of one named list key inside one schema's
// block, verbatim: the Reason schema's reasons are the lines a client reads off
// a failure, so each is held against the handler that writes it.
func exampleList(t *testing.T, schema, key string) []string {
	t.Helper()
	lines := strings.Split(schemaSection(t, schema), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != key {
			continue
		}
		indent := len(l) - len(strings.TrimLeft(l, " "))
		var out []string
		for _, entry := range lines[i+1:] {
			if strings.TrimSpace(entry) == "" {
				continue
			}
			if len(entry)-len(strings.TrimLeft(entry, " ")) <= indent {
				break
			}
			out = append(out, entry)
		}
		return out
	}
	t.Fatalf("docs/openapi.yaml schema %s declares no %s list", schema, key)
	return nil
}
