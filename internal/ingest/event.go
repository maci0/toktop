package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/rivo/uniseg"

	"github.com/maci0/toktop/internal/core"
)

// overClusterCap reports whether s holds more than cap grapheme clusters,
// stopping the walk as soon as the cap is exceeded. A sender-shaped id or
// key can be as long as the request body allows; counting every cluster
// of a megabyte line to learn it is over a 128 cap is the whole field's
// passes before the rejection the count was for.
func overClusterCap(s string, cap int) bool {
	state := -1
	for range cap + 1 {
		if s == "" {
			return false
		}
		_, s, _, state = uniseg.FirstGraphemeClusterInString(s, state)
	}
	// cap+1 clusters consumed without running dry: over the cap.
	return true
}

// eventFromWire sanitizes one decoded event. Timestamp clamping against
// arrival time stays in decodeStream: that bound is a property of the request,
// not of the wire object.
func eventFromWire(wire agentEventWire) (core.AgentEvent, error) {
	at, err := parseEventTime(wire.At)
	if err != nil {
		return core.AgentEvent{}, err
	}
	id, err := wireEventID(wire.ID)
	if err != nil {
		return core.AgentEvent{}, err
	}
	prompt, output, thinking, err := parseTokenFields(wire)
	if err != nil {
		return core.AgentEvent{}, err
	}
	span, err := parseSpanFields(wire)
	if err != nil {
		return core.AgentEvent{}, err
	}
	ev := core.AgentEvent{
		At:             at,
		ID:             id,
		Agent:          wire.Agent,
		Model:          wire.Model,
		Kind:           wire.Kind,
		PromptTokens:   prompt,
		OutputTokens:   output,
		ThinkingTokens: thinking,
		ViaEngine:      wire.ViaEngine,
		Note:           wire.Note,
		Span:           span,
	}
	// Event fields are attacker-shaped text (any local process or peer
	// able to reach this endpoint): strip terminal escape sequences and
	// control characters, and fold to one line, before the values are
	// stored and later rendered into a cell of a row.
	// Defaults come after sanitization: a value the sanitizer empties
	// (pure escape sequences) must not slip past the fallback.
	//
	// The home fold comes first on all three, the same one the note gets
	// below: every one of these is sender-shaped text from a process that
	// reaches this endpoint, and a client that names the directory or the
	// session file it is reporting on writes the account that owns $HOME into
	// whichever field it chose. They reach the feed, the live dashboard and
	// the --once --plain report exactly as the note does.
	ev.Agent = core.AgentNameField(foldSenderHome(ev.Agent))
	ev.Model = core.ClampField(core.SingleLine(foldSenderHome(ev.Model)), core.AgentModelMax)
	ev.ViaEngine = core.ClampField(core.SingleLine(foldSenderHome(ev.ViaEngine)), core.AgentViaMax)
	// Free-form fields are capped so one giant event cannot dominate the
	// retained feed, and the note gets the same treatment a locally watched
	// working directory gets (core.ShortDir): a note naming a working
	// directory is the one event field that routinely carries a path, and a
	// path under $HOME names the account. It reaches the feed, the live
	// dashboard and the --once --plain report, which is often redirected
	// into a file or a journal.
	//
	// The cap comes before shortNote, not after: shortNote hands a bare path
	// to core.ShortDir, whose resolvePath walks up to maxPathWalk ancestors
	// with an EvalSymlinks at each level, and a note can be as long as the
	// 1 MiB body allows. Clamping last capped the stored value and left the
	// walk to run over the sender's full string, so one event cost hundreds of
	// passes over a megabyte and the endpoint is unauthenticated. The retained
	// value is the same either way: a path is shortened to two components,
	// well under AgentNoteMax.
	ev.Note = shortNote(core.ClampField(foldSenderHome(core.SingleLine(ev.Note)), core.AgentNoteMax))
	// Token counts are unsigned quantities; negative or absurd values
	// are junk from a misbehaving sender and must not enter the
	// retained feed (summing MaxInt64 across events wraps the totals).
	ev.PromptTokens = core.ClampEventTokens(ev.PromptTokens)
	ev.OutputTokens = core.ClampEventTokens(ev.OutputTokens)
	ev.ThinkingTokens = core.ClampEventTokens(ev.ThinkingTokens)
	switch ev.Kind {
	case core.AgentKindTurn, core.AgentKindTool, core.AgentKindError, core.AgentKindNote:
	default:
		// core.FoldASCII, not strings.ToLower: the four kinds are ASCII
		// literals, and a sender is free to spell one with U+0130 or U+212A.
		// ToLower would fold those into the ASCII letter and store the event
		// under a kind the sender never wrote, so the feed's kind column
		// (core.AgentKindError drives a red row) reads as something the
		// wire did not say.
		// The home fold rides along here for the same reason it rides on the
		// three fields above: an unrecognized kind is sender-shaped text, and
		// a sender that spells one with a path would otherwise store the
		// account that owns $HOME in the column the feed renders it in.
		ev.Kind = core.ClampField(core.SingleLine(core.FoldASCII(foldSenderHome(ev.Kind))), core.AgentKindMax)
	}
	if ev.Kind == "" {
		ev.Kind = core.AgentKindTurn
	}
	return ev, nil
}

// foldSenderHome folds every home directory a sender-shaped string can carry:
// the one this process runs under, and the one the sender that wrote it runs
// under. core.RedactHome alone reaches only the first, and the second is the
// one that names a person whenever the client posting an event is another
// host or another account, which is the normal case for the peers this
// endpoint exists to aggregate. The local fold runs first because it is exact
// and cheap; the account read off the path is what is left over after it.
//
// Every free-form field that reaches the feed, the dashboard or a report goes
// through here, and so does the request id echoed in an answer header and the
// panic payload logged on the way out: all of them carry sender text, and all
// of them outlive the request.
func foldSenderHome(s string) string {
	return core.RedactAnyUserHome(core.RedactHome(s))
}

// shortNote reduces a note that is nothing but a working directory to the
// last two components, the way a locally watched agent's directory is. A
// pushed path reaches the feed whole otherwise, and everything above the
// checkout is where a client's name and a project index sit: names of
// people and organizations the operator never meant to publish into a
// dashboard they redirect into a file.
//
// A note carrying anything else is free text and is left as the sender wrote
// it, past the home fold the caller applies. A path with a space in it is
// free text as much as a path, and the two spellings cannot be told apart
// here; that one keeps the home fold alone.
func shortNote(note string) string {
	if !pathNote(note) {
		return note
	}
	return core.ShortDir(note)
}

// pathNote reports whether a note is a bare path: one token, carrying a
// separator or spelled from home, and free of the "·" the feed separates its
// own parts with. Prose has spaces in it; a path that has a space in it is
// indistinguishable from prose, and shortening that would cut a sentence in
// half.
func pathNote(note string) bool {
	if note == "" || strings.ContainsAny(note, " \t·") {
		return false
	}
	return strings.ContainsAny(note, `/\`) || strings.HasPrefix(note, "~")
}

// wireEventID is the stored form of a caller-supplied event id. An absent id
// is not an error: the endpoint derives one from the POST's Idempotency-Key,
// and the handler only reaches here for an id the sender did write.
//
// The home fold is the note's, and for the same reason: an id a client
// derived from its session file names the account that owns $HOME, and the
// stored id rides the feed and the --json report beside the note. It is
// deterministic, so a retry of the same POST folds to the same stored id and
// is still recognized as a duplicate.
//
// A supplied id that cannot be stored whole is refused rather than clamped.
// The id is the dedup key, so clamping one past the cap folds every key with
// that prefix onto a single stored id, and the second event is dropped as a
// duplicate of the first: the sender loses a turn and the answer's
// accepted/stored pair reads as a replay. The same is true of an id that
// sanitizes to nothing, which leaves the event with no key at all and is
// counted again on every replay. Both are answered the way an out-of-range
// token count is: a 400 naming the field.
func wireEventID(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	line := foldSenderHome(core.SingleLine(raw))
	// Clusters, not bytes or runes: the cap is a display cap the feed applies
	// in clusters, so an id of 129 flags is over it and an id of 129 bytes of
	// a two-byte rune is not.
	if overClusterCap(line, core.AgentIDMax) {
		return "", fmt.Errorf("bad id: must be at most %d characters", core.AgentIDMax)
	}
	id := core.ClampField(line, core.AgentIDMax)
	if id == "" {
		return "", errors.New("bad id: must be at least one printable character")
	}
	return id, nil
}

// agentEventWire mirrors core.AgentEvent for decoding, with ts and token
// counts carried raw: encoding/json's time parser demands an explicit offset,
// and int64 rejects whole JSON numbers such as 100.0, so a well-formed but
// offset-less stamp or a Python-dumped float would abort the whole stream
// with 400 before parseEventTime / parseTokenJSON could apply the documented
// forms.
type agentEventWire struct {
	At             json.RawMessage `json:"ts"`
	ID             string          `json:"id"`
	Agent          string          `json:"agent"`
	Model          string          `json:"model"`
	Kind           string          `json:"kind"`
	PromptTokens   json.RawMessage `json:"prompt_tokens"`
	OutputTokens   json.RawMessage `json:"output_tokens"`
	ThinkingTokens json.RawMessage `json:"thinking_tokens"`
	ViaEngine      string          `json:"via_engine"`
	Note           string          `json:"note"`
	// SpanMs is how long the model spent on this event's tokens, in
	// milliseconds, carried raw for the same reason as the token counts: a
	// sender that dumps a float should not abort the stream. It is what lets
	// a pushed agent report a model-side duration like a locally watched
	// one, instead of having its rate derived from the gap between events.
	// Zero, or absent, keeps the documented meaning: the gap between events.
	SpanMs json.RawMessage `json:"span_ms"`
}

// parseEventTime decodes an event's ts field as RFC 3339 (offset required).
// Absent, null, or whitespace-only yields the zero Time; the caller stamps
// arrival. Surrounding whitespace is trimmed before the parse, so a stamp a
// sender padded is the instant it names rather than a 400 over bytes no RFC
// 3339 reader counts. A leap second is the one stamp the parse grammar spells
// and the parser refuses; parseLeapSecond takes it. Anything else is errBadTS.
func parseEventTime(raw json.RawMessage) (time.Time, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return time.Time{}, nil
	}
	v, err := strconv.Unquote(s)
	if err != nil {
		return time.Time{}, errBadTS
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, nil
	}
	// RFC 3339 section 5.6 permits a lowercase 't' separator and 'z' offset,
	// and a sender formatting one (a Go time.Format("2006-01-02t15:04:05z")
	// layout, say) is naming an instant the spec spells. time.Parse accepts
	// neither, so uppercase the two letters in place: the date, digits and
	// offset sign are untouched either way.
	v = upperStampSeparators(v)
	t, err := time.Parse(time.RFC3339, v)
	if err == nil {
		return t, nil
	}
	if lt, ok := parseLeapSecond(v); ok {
		return lt, nil
	}
	return time.Time{}, errBadTS
}

// parseLeapSecond reads the one RFC 3339 stamp time.Parse refuses: the leap
// second 23:59:60, which the grammar allows (RFC 3339 section 5.7) and which
// the platform clock reports on a host stepped into it (adjtimex STA_INSLEEP,
// a sender formatting what clock_gettime handed it).
//
// A refused second is a hard error on a stream, not on one line: decodeStream
// stops at the first bad event, so every line after the leap second in that POST
// body is lost with it, twice a year, on whichever sender is disciplined
// enough to be sitting in the leap second at all.
//
// The stamp lands on the following second, the same minute the leap second
// occupies, since a time.Time cannot hold :60. The date is not checked against
// a leap-second table: the table is data that goes stale the moment a new one is
// scheduled, and the cost of accepting :60 on a date that has none is a stamp
// one second late on an event that is about to be clamped to arrival anyway.
func parseLeapSecond(v string) (time.Time, bool) {
	i := strings.IndexByte(v, 'T')
	if i < 0 || len(v) < i+9 || v[i+7:i+9] != "60" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, v[:i+7]+"59"+v[i+9:])
	if err != nil {
		return time.Time{}, false
	}
	return t.Add(time.Second), true
}

// upperStampSeparators uppercases the RFC 3339 separator and offset letters
// at their fixed positions: the 't' at the date/time boundary (byte 10 of a
// YYYY-MM-DD stamp) and a trailing 'z'. Positions are constrained by the
// parse that follows -- a 't' anywhere else is not a separator and a stamp
// with one there is still refused -- so this widens acceptance by exactly the
// two spellings the grammar allows and nothing else.
func upperStampSeparators(v string) string {
	b := []byte(v)
	if len(b) > 10 && b[10] == 't' {
		b[10] = 'T'
	}
	if n := len(b); n > 0 && b[n-1] == 'z' {
		b[n-1] = 'Z'
	}
	return string(b)
}

var errBadTS = errors.New("must be an RFC 3339 string")

// parseTokenFields reads the three token counts. Whole JSON numbers (100.0,
// 1e2) count as integers; a fractional remainder or a non-number is 400.
func parseTokenFields(w agentEventWire) (prompt, output, thinking int64, err error) {
	if prompt, err = parseTokenJSON(w.PromptTokens, "prompt_tokens"); err != nil {
		return
	}
	if output, err = parseTokenJSON(w.OutputTokens, "output_tokens"); err != nil {
		return
	}
	thinking, err = parseTokenJSON(w.ThinkingTokens, "thinking_tokens")
	return
}

// parseSpanFields reads the model-reported duration in milliseconds and
// returns it clamped to core.MaxEventSpan. Absent, null or whitespace-only is
// zero, which keeps the documented meaning: the rate is the gap between
// events. A non-number is the same 400 the token counts use, but a number
// outside the bound is dropped to zero rather than refused, because a span
// only ever scales a rate down and the three token fields set the precedent
// of clamping rather than rejecting.
//
// The bound is applied to the millisecond count, before the conversion, not to
// the converted duration: a count past a day times out of int64 nanoseconds
// and wraps (18446744073710 ms lands on 448µs), and a wrapped value small
// enough to pass ClampEventSpan is stored as a real span. The event's tokens
// would then be divided by a duration of half a millisecond, so the rate reads
// billions of times too high instead of falling back to the gap between
// events.
func parseSpanFields(w agentEventWire) (time.Duration, error) {
	ms, err := parseTokenJSON(w.SpanMs, "span_ms")
	if err != nil {
		return 0, err
	}
	if ms < 0 || ms > maxSpanMs {
		return 0, nil
	}
	return time.Duration(ms) * time.Millisecond, nil
}

// maxSpanMs is core.MaxEventSpan in the unit the wire carries, so the bound is
// one definition read two ways.
const maxSpanMs = int64(core.MaxEventSpan / time.Millisecond)

// wireFieldNames is every field name agentEventWire binds, in its documented
// spelling. It is the set duplicateWireField folds incoming keys against, so
// a field added to the struct without a name here is unguarded rather than
// silently folded: duplicate_field_test.go pins the two sides against each other.
var wireFieldNames = map[string]bool{
	"ts": true, "id": true, "agent": true, "model": true, "kind": true,
	"prompt_tokens": true, "output_tokens": true, "thinking_tokens": true,
	"via_engine": true, "note": true, "span_ms": true,
}

// foldedWireField names the documented field key folds to under the match
// encoding/json's struct decoder uses: core.FoldCase, the simple-fold orbit
// representative strings.EqualFold compares by, which is what that decoder
// falls back to when no key matches exactly. It returns "" for a key that
// binds no field: an unknown field the schema says is ignored.
func foldedWireField(key string) string {
	folded := core.FoldCase(key)
	if wireFieldNames[folded] {
		return folded
	}
	return ""
}

// duplicateWireField reports the first documented field an event object
// carries more than once, under any spelling that binds it. encoding/json
// matches struct fields case-insensitively when no exact key matches, so
// {"AGENT":"x","agent":"z"} binds both to agent and the later value wins
// silently, and a repeated exact key does the same. A sender cannot tell
// from the 202 which value was kept, and a retry that reorders the pair
// stores a different event under the same id: the dedup key survives while
// its payload changes. The refusal names the field in its documented
// spelling, the way a bad ts or a bad token count names its field, and it
// names no value: the object already reached the server, and the answer
// owes the sender the field it doubled, not its contents echoed back.
//
// Unknown fields are not counted: the schema documents them as ignored, so
// {"extra":1,"extra":2} is the tolerated shape a forward-compatible sender
// writes, and only a spelling that reaches a documented field can change
// what is stored. Counting folded spellings, not only exact repeats, is
// what keeps the check on the values the decoder actually keeps: the
// Kelvin-sign spelling of kind binds kind in the decoder, so it counts
// beside kind itself.
func duplicateWireField(raw []byte) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return ""
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return ""
	}
	seen := map[string]bool{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return ""
		}
		key, _ := keyTok.(string)
		if field := foldedWireField(key); field != "" {
			if seen[field] {
				return field
			}
			seen[field] = true
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return ""
		}
	}
	return ""
}

// parseTokenJSON reads one whole JSON number as an int64. A whole float
// (100.0, 1e2) counts; a fractional remainder or a non-number is a 400. A
// number too large for a float64 to hold is the same out-of-range answer a
// value past MaxInt64 gets, not a claim that it is not an integer: it is one,
// and the two limits are the same field being too big. A value outside the
// int64 range is that answer on either side of zero, whatever spelling wrote
// it, and the exactWholeInt branch below is what keeps the two agreeing.
func parseTokenJSON(raw json.RawMessage, field string) (int64, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, nil
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i, nil
	} else if isNumRangeError(err) {
		// An integer too large for int64 is out of range whichever side of
		// zero it is on, and the answer is the 400 the positive side already
		// gets below. It cannot be left to the float branch: every such value
		// rounds to the nearest float64, and a count just under -2^63 rounds
		// to -2^63 exactly, which then passes the MinInt64 bound and is
		// stored as an in-range number. The documented promise is a 400 for
		// anything outside the range.
		return 0, outOfRange(field)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f {
		if n, ok, fractional := exactWholeInt(s, f); fractional {
			// The exact reading is not a whole number, but the float
			// reading is: at this magnitude a fractional remainder is
			// smaller than one ulp and rounded away. The spelling is
			// fractional, so it is the fractional refusal, not the
			// rounded count the sender never wrote.
			return 0, fmt.Errorf("bad json: %s must be an integer", field)
		} else if ok {
			if n.Cmp(minInt64Big) < 0 || n.Cmp(maxInt64Big) > 0 {
				return 0, outOfRange(field)
			}
			return n.Int64(), nil
		}
		// No exact reading, so the rounded one answers. The bounds are closed
		// at both ends: -2^63 is what a float64 shows for every count within
		// half an ulp of it, and the integer form of such a count is out of
		// range, so the two spellings have to agree.
		if f >= math.MaxInt64 || f <= math.MinInt64 {
			return 0, outOfRange(field)
		}
		return int64(f), nil
	}
	if isNumRangeError(err) {
		return 0, outOfRange(field)
	}
	return 0, fmt.Errorf("bad json: %s must be an integer", field)
}

var (
	minInt64Big = big.NewInt(math.MinInt64)
	maxInt64Big = big.NewInt(math.MaxInt64)
)

// exactWholeInt reads back the integer a whole JSON number spells, for the
// magnitudes where a float64 stops naming every integer it holds: a count
// above 2^53 is rounded to a float64 that is a different number, and one
// within half an ulp of 2^63 or of -2^63 parses as the extreme itself, so the
// rounded value cannot tell -2^63 (inside the range) from the integers below
// it (outside). Below exactFloatRange a float64 holds every integer of that
// magnitude exactly, so there is nothing to read back and the caller keeps its
// value -- but a fractional remainder there is still lost once the ulp
// reaches 1 (2^52), where a ".5" rounds onto the even integer and the float
// reading alone would call the spelling whole. That case is reported
// fractional rather than read back as a count: below 2^52 the float reading
// preserves the fraction, so the caller never reaches here fractional. A
// spelling big.Rat reads as something other than a whole JSON number
// is refused here rather than loosened into a count.
func exactWholeInt(s string, f float64) (*big.Int, bool, bool) {
	// Below 2^52 the float reading preserves both the integer and any
	// fraction exactly, so there is nothing to read back. From 2^52 a
	// fraction may already have rounded away; from 2^53 the integer
	// itself may have.
	if math.Abs(f) < fractionalFloatRange {
		return nil, false, false
	}
	if !isJSONNumber(s) {
		return nil, false, false
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false, false
	}
	if !r.IsInt() {
		return nil, false, true
	}
	if math.Abs(f) < exactFloatRange {
		// Whole and already exact in the float; the caller keeps its value.
		return nil, false, false
	}
	return r.Num(), true, false
}

// exactFloatRange is 2^53, the magnitude past which a float64's ulp is 2 and
// so it can no longer name every integer it holds. The read-back covers every
// integer count, not only the ones near an int64 extreme: 700000000001000000
// written by a sender is a real count, and a float64 rounds it to
// 700000000000999936, a number the sender never wrote.
const exactFloatRange = 9.007199254740992e+15

// fractionalFloatRange is 2^52, the magnitude where a float64's ulp first
// reaches 1 and a ".5" remainder rounds away onto the integer beside it.
const fractionalFloatRange = 4.503599627370496e+15

// isJSONNumber reports whether s is a JSON number, the one spelling
// big.Rat.SetString would otherwise also read: it also takes a rational like
// "1/2" and a hexadecimal float, neither of which the wire can carry, and a
// count is not a field a second number syntax widens.
func isJSONNumber(s string) bool {
	i := 0
	if strings.HasPrefix(s, "-") {
		i++
	}
	digits := func() bool {
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i > start
	}
	if !digits() {
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		if !digits() {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if !digits() {
			return false
		}
	}
	return i == len(s)
}

// outOfRange is the one answer for a number that does not fit int64, whichever
// spelling of it the sender used.
func outOfRange(field string) error {
	return fmt.Errorf("bad json: %s is out of range", field)
}

// isNumRangeError reports whether a strconv parse failed because the value
// does not fit the target type, rather than because it is not a number at all.
func isNumRangeError(err error) bool {
	var numErr *strconv.NumError
	return errors.As(err, &numErr) && errors.Is(numErr.Err, strconv.ErrRange)
}

// jsonRootKind names the JSON value kind of a decoded raw message so a
// non-object root (null, array, string, number) can be refused with the
// same "expected a JSON object" wording Decode-into-struct already used
// for arrays. encoding/json treats null as a zero struct, which is why
// this check sits in front of Unmarshal.
//
// The leading byte answers it, so the raw slice is scanned in place: a
// stream of thousands of events would otherwise copy and trim every line a
// second time before the parse that actually reads it.
func jsonRootKind(raw []byte) string {
	i := 0
	for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\n' || raw[i] == '\r') {
		i++
	}
	if i == len(raw) {
		return "empty"
	}
	switch raw[i] {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "bool"
	case 'n':
		return "null"
	default:
		return "number"
	}
}
