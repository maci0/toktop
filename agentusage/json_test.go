// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// The envelopes below follow the dialects the supported agents emit:
// Anthropic-shaped (claude, cursor-agent), Gemini-shaped (gemini, qwen),
// OpenAI-shaped, and Kimi Code CLI's own canonical usage fields. The parser is
// deliberately envelope-agnostic, so these double as a statement of what it
// must survive.

func TestAnthropicShapedLine(t *testing.T) {
	line := `{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"text","text":"Fixed the leak in pool.go"}],
		"usage":{"input_tokens":900,"output_tokens":120,
		"output_tokens_details":{"thinking_tokens":40}}}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 120 || ev.Usage.Thinking != 40 || ev.Usage.Input != 900 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

func TestGeminiShapedLine(t *testing.T) {
	line := `{"type":"assistant","content":{"parts":[{"text":"done"}]},
		"usageMetadata":{"promptTokenCount":50,"candidatesTokenCount":17,
		"thoughtsTokenCount":9,"totalTokenCount":76}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 17 || ev.Usage.Thinking != 9 || ev.Usage.Total != 76 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

func TestOpenAIShapedLine(t *testing.T) {
	line := `{"choices":[{"delta":{"content":"partial output"}}],
		"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 5 || ev.Usage.Total != 15 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

// Kimi Code CLI records usage in its own canonical form: the uncached prompt
// under inputOther, the cached shares beside it, and everything generated under
// output. The generic walker reads it by key like any other envelope.
func TestKimiShapedLine(t *testing.T) {
	line := `{"type":"usage.record","agentId":"main","model":"kimi/k2",
		"usage":{"inputOther":900,"output":120,"inputCacheRead":300,"inputCacheCreation":40},
		"usageScope":"turn"}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 120 || ev.Usage.Input != 900 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

func TestPlainTextIsNotJSON(t *testing.T) {
	for _, line := range []string{
		"Reading src/main.go",
		"",
		"[1, 2, 3]",   // an array is not an event envelope
		`{"broken": `, // truncated
		"⏺ Bash(go test ./...)",
	} {
		if _, ok := parseJSON([]byte(line)); ok {
			t.Errorf("%q should not parse as an event", line)
		}
	}
}

func TestUnknownEnvelopeInventsNoNumbers(t *testing.T) {
	// A shape nobody anticipated must not invent numbers.
	line := `{"kind":"progress","phase":"indexing","files":420}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Has() {
		t.Fatalf("invented usage: %+v", ev.Usage)
	}
}

func TestAbsurdCounterIsAbsent(t *testing.T) {
	line := `{"output_tokens":1099511627777}` // maxSaneTokens + 1
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Has() {
		t.Fatalf("invented usage from an absurd counter: %+v", ev.Usage)
	}
}

func TestWalkDoesNotInspectPayloads(t *testing.T) {
	// Counters planted inside content/parts/delta are prompt or tool text,
	// not usage. The outer usage object is what counts.
	line := `{"content":{"usage":{"output_tokens":99999},"parts":[{"usage":{"output_tokens":888}}]},` +
		`"delta":{"usage":{"output_tokens":777}},"usage":{"output_tokens":7}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 7 {
		t.Fatalf("payload usage leaked or outer usage lost: %+v", ev.Usage)
	}
}

func TestWalkDoesNotInspectPromptTrees(t *testing.T) {
	// prompt/messages/choices/system/text are user or model text. A cwd or
	// counter planted there is not the session's. Top-level cwd and usage
	// still count; a session header that names cwd under payload still does.
	line := `{"prompt":{"cwd":"/home/alice/secret","usage":{"output_tokens":99999}},` +
		`"messages":[{"cwd":"/Users/alice/mail","usage":{"output_tokens":888}}],` +
		`"choices":[{"usage":{"output_tokens":777}}],` +
		`"system":{"cwd":"/tmp/x","usage":{"output_tokens":666}},` +
		`"text":{"cwd":"/etc","usage":{"output_tokens":555}},` +
		`"cwd":"/tmp/proj","usage":{"output_tokens":7}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 7 {
		t.Fatalf("prompt-tree usage leaked or outer usage lost: %+v", ev.Usage)
	}
	if ev.Cwd != "/tmp/proj" {
		t.Fatalf("cwd = %q, want /tmp/proj (prompt-tree cwd must not win)", ev.Cwd)
	}

	header := `{"type":"session_meta","payload":{"id":"x","cwd":"/home/dev/project"}}`
	ev, ok = parseJSON([]byte(header))
	if !ok {
		t.Fatal("session header was rejected")
	}
	if ev.Cwd != "/home/dev/project" {
		t.Fatalf("payload cwd = %q, want /home/dev/project", ev.Cwd)
	}
}

func TestSatAddSaturates(t *testing.T) {
	if got := satAdd(3, 4); got != 7 {
		t.Fatalf("satAdd(3, 4) = %d", got)
	}
	// The ceiling is the same one counter enforces on a single record, so a
	// running total never reports a magnitude this package would reject.
	ceil := maxSaneTokensInt()
	if got := satAdd(ceil, 4); got != ceil {
		t.Fatalf("satAdd past maxSaneTokens = %d, want %d", got, ceil)
	}
	if got := satAdd(math.MaxInt-1, 2); got != ceil {
		t.Fatalf("satAdd overflow = %d, want %d", got, ceil)
	}
}

// The transcript ceiling and the event boundary's are one bound, read two
// ways. A counter this package reads is carried into a core.AgentEvent, so a
// ceiling raised on either side alone would let a transcript line report a
// count the boundary refuses to carry: the value is read off the file, counted
// in the totals and then dropped on the way into the feed.
func TestTokenCeilingIsTheEventBoundaryCeiling(t *testing.T) {
	if maxSaneTokens != core.MaxEventTokens {
		t.Fatalf("transcript ceiling = %d, event boundary ceiling = %d", maxSaneTokens, int64(core.MaxEventTokens))
	}
	if got := core.ClampEventTokens(maxSaneTokens); got != maxSaneTokens {
		t.Fatalf("ClampEventTokens at the ceiling = %d, want %d", got, maxSaneTokens)
	}
	if got := core.ClampEventTokens(maxSaneTokens + 1); got != 0 {
		t.Fatalf("ClampEventTokens past the ceiling = %d, want 0", got)
	}
	if got := counter(maxSaneTokens + 1); got != 0 {
		t.Fatalf("counter past the ceiling = %d, want 0", got)
	}
	if got := counter(maxSaneTokens); got != maxSaneTokens {
		t.Fatalf("counter at the ceiling = %d, want %d", got, maxSaneTokens)
	}
}

func TestSatAdd64Saturates(t *testing.T) {
	if got := satAdd64(3, 4); got != 7 {
		t.Fatalf("satAdd64(3, 4) = %d", got)
	}
	if got := satAdd64(maxSaneTokens, 4); got != int64(maxSaneTokens) {
		t.Fatalf("satAdd64 past maxSaneTokens = %d, want %d", got, maxSaneTokens)
	}
	if got := satAdd64(math.MaxInt64, 4); got != int64(maxSaneTokens) {
		t.Fatalf("satAdd64 overflow = %d, want %d", got, maxSaneTokens)
	}
}

func TestSatAddSpanSaturates(t *testing.T) {
	if got := satAddSpan(3*time.Second, 4*time.Second); got != 7*time.Second {
		t.Fatalf("satAddSpan(3s, 4s) = %v", got)
	}
	// A single grok record may carry close to the whole int64 nanosecond
	// range, so the pair summed with a plain + wrapped negative and the
	// sample reported a negative span for work it had counted.
	if got := satAddSpan(math.MaxInt64, 4*time.Second); got != maxSaneSpan {
		t.Fatalf("satAddSpan past maxSaneSpan = %v, want %v", got, maxSaneSpan)
	}
	if got := satAddSpan(maxSaneSpan-1, 10*time.Second); got != maxSaneSpan {
		t.Fatalf("satAddSpan crossing the ceiling = %v, want %v", got, maxSaneSpan)
	}
	// A negative or zero operand is dropped, not summed into the result, so a
	// corrupt span cannot subtract model time that was already accumulated.
	if got := satAddSpan(5*time.Second, -time.Hour); got != 5*time.Second {
		t.Fatalf("satAddSpan with a negative operand = %v, want 5s", got)
	}
	if got := satAddSpan(0, 0); got != 0 {
		t.Fatalf("satAddSpan(0, 0) = %v, want 0", got)
	}
}

// A per-message read that folds several records into one must grow the span
// with the tokens. Folding two 4-token, 10s turns into a single record while
// keeping the first record's span divides 8 tokens by 10s instead of 20s.
func TestPerMessageFoldAccumulatesSpan(t *testing.T) {
	w := &Watcher{}
	w.ad = adapter{kind: perMessage}
	recs := w.collectValue(nil, values{output: 4, span: 10 * time.Second}, "")
	recs = w.collectValue(recs, values{output: 4, span: 10 * time.Second}, "")
	if got := recs[0].output; got != 8 {
		t.Fatalf("folded output = %d, want 8", got)
	}
	if got := recs[0].span; got != 20*time.Second {
		t.Fatalf("folded span = %v, want 20s: the tokens of both records are measured over both spans", got)
	}
}

func TestCounter64RejectsOverflow(t *testing.T) {
	if got := counter64(math.MaxInt64); got != 0 {
		t.Fatalf("counter64(MaxInt64) = %d, want 0", got)
	}
	if got := counter64(-1); got != 0 {
		t.Fatalf("counter64(-1) = %d, want 0", got)
	}
	// 3e9 overflows a 32-bit int, so the large-magnitude checks go through
	// the int64 instantiation counter also serves (database columns);
	// counter64 above already pins the same rejections at int width.
	if got := counter(int64(3_000_000_000)); got != 3_000_000_000 {
		t.Fatalf("counter(3e9) = %d, want 3e9", got)
	}
	if got := counter(int64(math.MaxInt64)); got != 0 {
		t.Fatalf("counter(MaxInt64) = %d, want 0", got)
	}
}

// A tool result can nest arbitrarily; the walk must stop and stay quiet. The
// nesting sits under a non-payload key on purpose: walk skips payload-keyed
// subtrees without descending, so nesting under "content" would never reach
// the depth guard and the cap would go untested.
func TestDeeplyNestedRecordDoesNotRunAway(t *testing.T) {
	line := `{"type":"tool_result","node":` + strings.Repeat(`{"a":`, 40) + `"deep"` + strings.Repeat(`}`, 40) + `}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Has() || ev.Cwd != "" {
		t.Fatal("walked past the depth limit")
	}
}

// The guard bounds the descent; it does not blind the walk to everything below
// it. Both sides of the boundary are pinned: the deepest wrapper still read
// contributes its counters, and the next one down contributes nothing.
func TestNestingBoundaryAtMaxDepth(t *testing.T) {
	nested := func(deep int) string {
		return `{"type":"tool_result","node":` + strings.Repeat(`{"a":`, deep) +
			`{"usage":{"input_tokens":11,"output_tokens":22}` + strings.Repeat(`}`, deep+1) + `}`
	}
	for _, tc := range []struct {
		name string
		deep int
		want bool
	}{
		{"deepest level still read", maxDepth - 2, true},
		{"one level past the cap", maxDepth - 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev, ok := parseJSON([]byte(nested(tc.deep)))
			if !ok {
				t.Fatal("valid JSON was rejected")
			}
			if ev.Usage.Has() != tc.want {
				t.Fatalf("%d wrappers: usage collected = %v, want %v", tc.deep, ev.Usage.Has(), tc.want)
			}
		})
	}
}

func TestResultLineCarriesFinalUsage(t *testing.T) {
	line := `{"type":"result","subtype":"success","total_cost_usd":0.03,
		"usage":{"input_tokens":1000,"output_tokens":250,"total_tokens":1250}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 250 || ev.Usage.Total != 1250 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

// The two shapes below were read out of the shipped binaries themselves
// (`strings` on grok and cursor-agent), so they record what those agents
// actually emit rather than what their docs claim.

func TestGrokStreamEventShape(t *testing.T) {
	line := `{"type":"stream_event","event":{"type":"text_delta","text":"patching pool.go"},
		"usage":{"input_tokens":4096,"output_tokens":88,"reasoning_tokens":31,"cached_tokens":2048}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 88 || ev.Usage.Thinking != 31 || ev.Usage.Input != 4096 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

func TestCursorAgentResultShape(t *testing.T) {
	line := `{"type":"result","subtype":"success","is_error":false,
		"usage":{"input_tokens":9000,"output_tokens":410}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 410 || ev.Usage.Input != 9000 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

func TestDshSessionRecordsCarryUsageAndCwd(t *testing.T) {
	// dsh writes a session header naming the directory. Completed
	// assistant/message records carry the provider's usage; the generic
	// walker still sees those keys (the adapter uses parseDsh).
	header := `{"type":"session","version":1,"id":"abc","cwd":"/home/dev/project","createdAt":1}`
	ev, ok := parseJSON([]byte(header))
	if !ok || ev.Cwd != "/home/dev/project" {
		t.Fatalf("header cwd not found: %+v", ev)
	}
	event := `{"type":"assistant-message","usage":{"prompt_tokens":1200,"completion_tokens":260,` +
		`"reasoning_tokens":90,"cached_tokens":800}}`
	ev, ok = parseJSON([]byte(event))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 260 || ev.Usage.Thinking != 90 || ev.Usage.Input != 1200 {
		t.Fatalf("usage: %+v", ev.Usage)
	}
}

func TestAbsurdCountersReportNothing(t *testing.T) {
	// A float outside the range of int is not a measurement, and what a
	// conversion does with one differs by platform. It must read as absent.
	for _, line := range []string{
		`{"usage":{"output_tokens":1e30}}`,
		`{"usage":{"input_tokens":-5}}`,
		`{"usage":{"total_tokens":9223372036854775807}}`,
		`{"usage":{"output_tokens":1e15}}`,
	} {
		ev, ok := parseJSON([]byte(line))
		if !ok {
			t.Fatalf("%s should parse as JSON", line)
		}
		if ev.Usage.Has() {
			t.Fatalf("%s invented usage %+v", line, ev.Usage)
		}
	}
	// Sane large counters still count.
	ev, ok := parseJSON([]byte(`{"usage":{"output_tokens":1e6}}`))
	if !ok || ev.Usage.Output != 1000000 {
		t.Fatalf("large counter lost: ok=%v usage=%+v", ok, ev.Usage)
	}
}

func TestFractionalCounterIsAbsent(t *testing.T) {
	// JSON numbers are float64. 1.5 would become 1 through a truncating
	// conversion, under-counting the line. Whole values still count.
	for _, line := range []string{
		`{"usage":{"output_tokens":1.5}}`,
		`{"usage":{"output_tokens":99.9}}`,
		`{"usage":{"input_tokens":2.1}}`,
	} {
		ev, ok := parseJSON([]byte(line))
		if !ok {
			t.Fatalf("%s should parse as JSON", line)
		}
		if ev.Usage.Has() {
			t.Fatalf("%s truncated a fractional counter to %+v", line, ev.Usage)
		}
	}
	ev, ok := parseJSON([]byte(`{"usage":{"output_tokens":120.0}}`))
	if !ok || ev.Usage.Output != 120 {
		t.Fatalf("whole float lost: ok=%v usage=%+v", ok, ev.Usage)
	}
}

func TestParseGenericFoldsTheCachedPromptShares(t *testing.T) {
	// The three Anthropic shares are one billable prompt, so the generic
	// walker adds them. Reading them as three competing values reported the
	// largest alone, and a line carrying only the cache shares reported no
	// prompt at all, where the bespoke claude parser read the whole bill.
	v, _, ok := parseGeneric([]byte(`{"usage":{"input_tokens":900,"cache_read_input_tokens":50000,` +
		`"cache_creation_input_tokens":2000,"output_tokens":120}}`))
	if !ok {
		t.Fatal("a line carrying the three prompt shares was read as no usage")
	}
	if want := 52900; v.input != want {
		t.Fatalf("input %d, want %d (900 + 50000 + 2000)", v.input, want)
	}
	if v.total != 53020 {
		t.Fatalf("total %d, want 53020", v.total)
	}
	if _, _, ok := parseGeneric([]byte(`{"usage":{"cache_creation_input_tokens":7}}`)); !ok {
		t.Fatal("a prompt carried entirely by the cache-write share read as no usage")
	}
	kv, _, kok := parseKimi([]byte(`{"type":"usage.record","usage":{"inputOther":100,"inputCacheRead":5000,"inputCacheCreation":200,"output":300}}`))
	gv, _, gok := parseGeneric([]byte(`{"type":"usage.record","usage":{"inputOther":100,"inputCacheRead":5000,"inputCacheCreation":200,"output":300}}`))
	if !kok || !gok || kv.input != gv.input || kv.total != gv.total {
		t.Fatalf("generic %+v (ok=%v) differs from the kimi adapter %+v (ok=%v)", gv, gok, kv, kok)
	}
}

func TestParseGenericKeepsInputWhenTotalIsAbsent(t *testing.T) {
	v, _, ok := parseGeneric([]byte(`{"usage":{"input_tokens":900,"output_tokens":120}}`))
	if !ok || v.output != 120 || v.input != 900 {
		t.Fatalf("got ok=%v %+v, want input 900 output 120", ok, v)
	}
	if v.total != 1020 {
		t.Fatalf("total %d, want 1020 (input+output when total_tokens is absent)", v.total)
	}
}

func TestParseGenericDropsAbsurdCounters(t *testing.T) {
	if _, _, ok := parseGeneric([]byte(`{"usage":{"output_tokens":1e15}}`)); ok {
		t.Fatal("1e15 tokens must not count")
	}
	v, _, ok := parseGeneric([]byte(`{"cwd":"/tmp/x","usage":{"output_tokens":42}}`))
	if !ok || v.output != 42 {
		t.Fatalf("sane generic usage lost: ok=%v %+v", ok, v)
	}
	// A record that reports no total bills what it read and wrote, whether or
	// not it reported a prompt count. An output-only record stored with a
	// total of zero reads as a turn that cost nothing.
	if v.total != 42 {
		t.Fatalf("total %d, want 42 (output when input and total are absent)", v.total)
	}
}

// BenchmarkParse measures the per-line cost every transcript record pays.
func BenchmarkParseJSON(b *testing.B) {
	line := []byte(`{"type":"assistant","message":{"role":"assistant","content":[
		{"type":"text","text":"Fixed the leak in pool.go by bounding the ring buffer."}],
		"usage":{"input_tokens":900,"output_tokens":120,
		"output_tokens_details":{"thinking_tokens":40}}}}`)
	b.SetBytes(int64(len(line)))
	b.ReportAllocs()
	var sink int
	for b.Loop() {
		ev, ok := parseJSON(line)
		if !ok || ev.Usage.Output != 120 || ev.Usage.Input != 900 {
			b.Fatalf("parseJSON did no work: ok=%v usage=%+v", ok, ev.Usage)
		}
		sink += ev.Usage.Output + ev.Usage.Thinking
	}
	_ = sink
}

// FuzzParse feeds the parser arbitrary agent output and pins the invariants
// every caller relies on: a rejected line contributes nothing, no counter is
// ever negative or platform-dependent, parsing is deterministic, and anything
// encoding/json accepts as an object is accepted as an event.
func FuzzParseJSON(f *testing.F) {
	seeds := []string{
		`{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":10,"output_tokens":2}}}`,
		`{"choices":[{"delta":{"content":"partial"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`,
		`{"content":{"parts":[{"text":"done"}]},"usageMetadata":{"candidatesTokenCount":3}}`,
		`{"type":"tool_result","content":` + strings.Repeat(`{"a":`, 40) + `"deep"` + strings.Repeat(`}`, 40) + `}`,
		`{"usage":{"output_tokens":1e30,"reasoning_tokens":0.5}}`,
		`{"text":"\u0000\u001b[32m","cwd":"/tmp/x","type":"t"}`,
		"{\"broken\": ", ``, `[1,2,3]`, `{"a":`, "null", "42",
		`{"type":"x","message":{"message":{"message":{"text":"nested"}}}}`,
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		ev, ok := parseJSON(line)
		if !ok && ev != (jsonEvent{}) {
			t.Fatalf("rejected line contributed content: %q -> %+v", line, ev)
		}
		if ev.Usage.Output < 0 || ev.Usage.Thinking < 0 || ev.Usage.Total < 0 || ev.Usage.Input < 0 {
			t.Fatalf("negative counter: %q -> %+v", line, ev.Usage)
		}
		if ev2, ok2 := parseJSON(line); ok2 != ok || ev2 != ev {
			t.Fatalf("Parse is not deterministic for %q", line)
		}
		if ok {
			return
		}
		trimmed := strings.TrimSpace(string(line))
		if strings.HasPrefix(trimmed, "{") {
			var doc any
			if json.Unmarshal([]byte(trimmed), &doc) == nil {
				t.Fatalf("rejected a JSON object encoding/json accepts: %q", trimmed)
			}
		}
	})
}

// Two working-directory keys on one line must not pick a winner at random.
// Map ranges are randomized, so without a sorted walk the same unchanged
// record could be attributed to a different directory on each poll, and
// ownership is judged per record.
func TestParseCwdWithTwoKeysIsDeterministic(t *testing.T) {
	line := []byte(`{"cwd":"/home/one","working_directory":"/home/two",` +
		`"usage":{"output_tokens":5}}`)
	first := ""
	for i := 0; i < 50; i++ {
		ev, ok := parseJSON(line)
		if !ok {
			t.Fatal("line stopped parsing")
		}
		if first == "" {
			first = ev.Cwd
			continue
		}
		if ev.Cwd != first {
			t.Fatalf("cwd flipped between polls: %q then %q", first, ev.Cwd)
		}
	}
	if first == "" {
		t.Fatal("no cwd taken from a line carrying two")
	}
}

func TestKeyFoldIsASCIIOnly(t *testing.T) {
	// Runes whose Unicode lowercase form is ASCII must not satisfy an ASCII
	// key: U+0130 folds to "i" and U+212A to "k" under strings.ToLower, so
	// a key spelled in either would forge a counter the agent never wrote.
	line := `{"usage":{"İnput_tokens":1000,"Kelvin_output_tokens":2000,"input_tokens":3}}`
	ev, ok := parseJSON([]byte(line))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Input != 3 || ev.Usage.Output != 0 {
		t.Fatalf("lookalike key was read as a counter: %+v", ev.Usage)
	}
}

// A record naming two directories resolves to the same one every poll, and to
// the one the sorted walk reaches first. Go map order is randomized per
// range, so an unsorted walk made ownership a coin flip that transcript.go
// then cached for the session.
func TestCwdChoiceIsDeterministic(t *testing.T) {
	for _, tc := range []struct {
		name, line, want string
	}{
		{"top level outranks a subtree", `{"context":{"cwd":"/home/u/other"},"cwd":"/home/u/proj"}`, "/home/u/proj"},
		{"smallest key name at one level", `{"workdir":"/home/u/second","cwd":"/home/u/first"}`, "/home/u/first"},
		{"an empty value names no directory", `{"cwd":"","project_dir":"/home/u/proj"}`, "/home/u/proj"},
		{"smallest subtree key name", `{"metadata":{"cwd":"/home/u/second"},"message":{"project_dir":"/home/u/first"}}`, "/home/u/first"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, ok := parseJSON([]byte(tc.line))
			if !ok {
				t.Fatal("valid JSON was rejected")
			}
			for i := range 50 {
				ev, ok := parseJSON([]byte(tc.line))
				if !ok || ev != first {
					t.Fatalf("run %d disagreed: %q vs %q", i, ev.Cwd, first.Cwd)
				}
			}
			if first.Cwd != tc.want {
				t.Fatalf("cwd = %q, want %s", first.Cwd, tc.want)
			}
		})
	}
}

func TestSplitASCIISpaceKeepsUnicodeSpaces(t *testing.T) {
	// A path argument may hold U+3000 or U+00A0. strings.Fields splits there
	// and hands agentName a fragment it cannot match.
	got := splitASCIISpace("  /opt/My\u00a0Agents/claude-code   /bin/sh ")
	want := []string{"/opt/My\u00a0Agents/claude-code", "/bin/sh"}
	if len(got) != len(want) {
		t.Fatalf("splitASCIISpace = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitASCIISpace[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if got := splitASCIISpace("   "); len(got) != 0 {
		t.Fatalf("blank input produced %q", got)
	}
}

func TestWalkCoversEverySubtreePastTheInlineScratch(t *testing.T) {
	// walk holds the children it still has to descend into in an array that
	// fits most envelopes without allocating. A record with more non-scalar
	// members than that array holds must still be walked whole, and the
	// working directory must still resolve the way a sorted visit would:
	// the smallest key name at the shallowest level wins.
	var b strings.Builder
	b.WriteString(`{"cwd":"/home/u/proj","zz":{"total_tokens":1}`)
	for i := range 12 {
		fmt.Fprintf(&b, `,"k%02d":{"usage":{"output_tokens":%d}}`, i, i+1)
	}
	b.WriteString(`,"aa":{"cwd":"/home/u/other","output_tokens":7}}`)
	ev, ok := parseJSON([]byte(b.String()))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 12 { // k11, the largest of the sibling subtrees
		t.Fatalf("output = %d, want 12 (a member past the inline scratch was skipped)", ev.Usage.Output)
	}
	if ev.Usage.Total != 1 {
		t.Fatalf("total = %d, want 1 (nested under the last key in map order)", ev.Usage.Total)
	}
	if ev.Cwd != "/home/u/proj" {
		t.Fatalf("cwd = %q, want /home/u/proj (this level outranks any subtree)", ev.Cwd)
	}
}

func TestMixedCaseKeysReachTheCounters(t *testing.T) {
	// The tables hold lowercase ASCII names, so a key spelled in any other
	// case still has to reach them, and a rune whose lowercase form is ASCII
	// must not: "K" (U+212A KELVIN SIGN) is not a producer's spelling of "k".
	ev, ok := parseJSON([]byte(`{"usage":{"Output_Tokens":7,"Kelvin_output_tokens":999}}`))
	if !ok {
		t.Fatal("valid JSON was rejected")
	}
	if ev.Usage.Output != 7 {
		t.Fatalf("Output_Tokens read as %d, want 7", ev.Usage.Output)
	}
}

func TestUsageMarkersCoverEveryKey(t *testing.T) {
	// mayCarryUsage rules a record out before it is decoded, so a key missing
	// from the marker list is a record whose counters are never read again. The
	// tables are the whole list of keys walk can use; each has to hold at least
	// one marker, spelled the way the scan sees it, which is case-insensitive
	// because core.FoldASCII only lowers A-Z.
	for name, keys := range map[string]map[string]bool{
		"output": outputKeys, "thinking": thinkingKeys, "total": totalKeys,
		"input": inputKeys, "cache": cacheKeys, "cwd": cwdKeys,
	} {
		for k := range keys {
			lower := []byte(core.FoldASCII(k))
			if !mayCarryUsage(lower) {
				t.Errorf("%s key %q holds no usage marker", name, k)
			}
		}
	}
}

// TestKeyKindsCoverEveryTableSpelling pins the consolidated index to the
// per-category tables it is built from: walk consults only keyKinds, so a
// spelling dropped from the index (or filed under the wrong counter) reads
// as another field or as nothing, and no other test names the index.
func TestKeyKindsCoverEveryTableSpelling(t *testing.T) {
	for name, tc := range map[string]struct {
		keys map[string]bool
		kind keyKind
	}{
		"output": {outputKeys, keyOutput}, "thinking": {thinkingKeys, keyThinking},
		"total": {totalKeys, keyTotal}, "input": {inputKeys, keyInput},
		"cache": {cacheKeys, keyCache}, "cwd": {cwdKeys, keyCwd},
		"payload": {payloadKeys, keyPayload},
	} {
		for k := range tc.keys {
			if got := keyKinds[k]; got != tc.kind {
				t.Errorf("%s key %q classified as %d, want %d", name, k, got, tc.kind)
			}
		}
	}
	if got := keyKinds["not_a_known_key"]; got != keyOther {
		t.Errorf("unknown key classified as %d, want keyOther", got)
	}
}

func TestMayCarryUsageFoldsCase(t *testing.T) {
	// The scan has to see a key spelled in any case, since FoldASCII matches
	// one, and must not fire on a record that carries nothing it recognizes.
	if !mayCarryUsage([]byte(`{"USAGE":{"OUTPUT_TOKENS":7}}`)) {
		t.Error("an upper-case usage key was ruled out")
	}
	if mayCarryUsage([]byte(`{"type":"user","content":"read the file"}`)) {
		t.Error("a record with no recognized key was let through")
	}
}

func TestGenericSkipsRecordsWithNoCounters(t *testing.T) {
	// The prefilter's whole claim: a record the walk finds nothing in parses
	// to nothing, whether or not the decode was skipped.
	for _, line := range []string{
		`{"type":"user","content":[{"type":"text","text":"fix the bench"}]}`,
		`{"type":"tool.result","result":"total tokens are not in this string"}`,
		`{"kind":"progress","phase":"indexing","files":420}`,
	} {
		if v, cwd, ok := parseGeneric([]byte(line)); ok {
			t.Errorf("%s reported %+v cwd %q, want no record", line, v, cwd)
		}
	}
}

// TestGenericReadsEveryShapeTheAdaptersDo pins the envelope-agnostic walk
// against the per-agent decoders: a definition pointed at one of these logs
// reads it through parseGeneric, so a counter one of the adapters bills and
// the walk does not know is a turn that reports short. Each line here is one
// an adapter accepts, with the figure the walk has to reach.
func TestGenericReadsEveryShapeTheAdaptersDo(t *testing.T) {
	for _, tc := range []struct {
		line       string
		tool       string
		wantOutput int
		wantThink  int
		wantInput  int
	}{
		// Gemini writes thought tokens outside tokens.output, under a spelling
		// of its own.
		{`{"tokens":{"thoughts":7}}`, "gemini", 0, 7, 0},
		// dsh reports the cached prompt beside the uncached one, and Grok
		// spells the same two shares its own way.
		{`{"type":"assistant/message","usage":{"inputTokens":10,"cacheReadTokens":30,"cacheWriteTokens":5}}`, "dsh", 0, 0, 45},
		{`{"method":"_x.ai/session/update","params":{"update":{"sessionUpdate":"turn_completed","usage":{"inputTokens":10,"cachedReadTokens":30,"cacheCreationTokens":5}}}}`, "grok", 0, 0, 45},
	} {
		v, _, ok := parseGeneric([]byte(tc.line))
		if !ok {
			t.Errorf("%s: %s reported no usage, the adapter reads it", tc.tool, tc.line)
			continue
		}
		if v.output != tc.wantOutput || v.thinking != tc.wantThink || v.input != tc.wantInput {
			t.Errorf("%s: %s read as %+v, want output %d thinking %d input %d",
				tc.tool, tc.line, v, tc.wantOutput, tc.wantThink, tc.wantInput)
		}
	}
}

// TestParseJSONReadsPastAnUnrepresentableNumber pins the decode's tolerance: a
// number no float64 holds, in a field no adapter models, must not take the
// counters beside it down with it. The typed decoders skip the field and read
// the record, so the walk that stands in for them has to as well.
func TestParseJSONReadsPastAnUnrepresentableNumber(t *testing.T) {
	ev, ok := parseJSON([]byte(`{"usAge":{"params":1e700},"usage":{"output_tokens":3}}`))
	if !ok {
		t.Fatal("a record with an unrepresentable number beside its counters was dropped whole")
	}
	if ev.Usage.Output != 3 {
		t.Fatalf("output = %d, want 3", ev.Usage.Output)
	}
	// The same number in a recognized field is still not a measurement.
	ev, ok = parseJSON([]byte(`{"usage":{"output_tokens":1e700}}`))
	if !ok || ev.Usage.Output != 0 {
		t.Fatalf("out-of-range counter = %d ok=%v, want 0 and a record", ev.Usage.Output, ok)
	}
}

// The context total is the window the model read, so it cannot be smaller
// than the output the same reading reports. The generic walker rebuilt the
// total from the parts when a record omitted one and took it as given
// otherwise, so a record carrying total_tokens beside a larger completion
// count published a context no row supports. floorTotal is the shared rule
// every adapter in this package now applies.
func TestGenericWalkTotalIsFlooredAtOutput(t *testing.T) {
	for _, c := range []struct {
		name string
		line string
		want int
	}{
		{"below output", `{"usage":{"output_tokens":100,"total_tokens":5}}`, 100},
		{"real context", `{"usage":{"output_tokens":100,"total_tokens":900}}`, 900},
		{"no output to floor against", `{"usage":{"output_tokens":0,"total_tokens":7}}`, 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, _, ok := parseGeneric([]byte(c.line))
			if !ok {
				t.Fatal("a populated usage record was rejected")
			}
			if v.total != c.want {
				t.Fatalf("total = %d, want %d", v.total, c.want)
			}
			if v.output > 0 && v.total < v.output {
				t.Fatalf("total %d below output %d: %+v", v.total, v.output, v)
			}
		})
	}
}
