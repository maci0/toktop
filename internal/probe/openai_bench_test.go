package probe

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// benchOpenAIStream serves body as one SSE stream and returns the URL of the
// engine answering it. The benchmark drives probeOpenAI rather than a
// frame-reading helper because the streaming loop is inline in probeOpenAI:
// a benchmark that called its own copy of the loop would measure that copy.
func benchOpenAIStream(b *testing.B, body string) string {
	b.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f := http.NewResponseController(w)
		for line := range strings.SplitSeq(body, "\n\n") {
			if line == "" {
				continue
			}
			fmt.Fprint(w, line+"\n\n")
			f.Flush()
		}
	}))
	b.Cleanup(srv.Close)
	return srv.URL
}

// openAISample is a probe sample with a start instant already set, so the
// benchmark's ttft measurement costs what a real probe's costs.
func openAISample() *core.ProbeSample {
	return &core.ProbeSample{At: time.Now()}
}

// BenchmarkOpenAIStreamFrames measures the per-frame cost of parsing an
// OpenAI-compatible SSE completion: one frame per generated token, up to the
// probeTokens budget the loop stops reading at.
func BenchmarkOpenAIStreamFrames(b *testing.B) {
	var sb strings.Builder
	for i := range probeTokens {
		fmt.Fprintf(&sb, "data: {\"choices\":[{\"delta\":{\"content\":\"tok%d \"}}]}\n\n", i)
	}
	sb.WriteString("data: [DONE]\n\n")
	url := benchOpenAIStream(b, sb.String())

	b.ReportAllocs()
	var sink int
	for b.Loop() {
		n, ttft, err := probeOpenAI(context.Background(), Request{Base: url, Model: "m"}, openAISample(), "")
		if err != nil {
			b.Fatalf("probe stream: %v", err)
		}
		if n != probeTokens {
			b.Fatalf("tokens = %d, want %d", n, probeTokens)
		}
		sink += n + int(ttft)
	}
	_ = sink
}

// BenchmarkOpenAIStreamFramesReasoning measures the same loop on frames
// carrying a reasoning run alongside the content, the shape a reasoning model
// streams.
func BenchmarkOpenAIStreamFramesReasoning(b *testing.B) {
	// The budget the loop stops reading at counts content and reasoning
	// together (overBudget takes tokens+reasoning), so a frame carrying both
	// spends two units of it and half as many frames fill the budget. The
	// stream is sized to that so the benchmark measures a whole generation
	// rather than the overrun it would otherwise stop at.
	//
	// The proof is the hang-up the reasoning count forces. probeOpenAI
	// reports content tokens only, while reasoning spends the same
	// overBudget budget (tokens+reasoning): a frame carrying both spends
	// two units, so after probeTokens/2 frames the budget is spent and
	// the loop hangs up before decoding the extra frame this stream
	// carries past the budget. The returned count is the observable —
	// frames content tokens, not the +1 frame past the hang-up. A loop
	// that drops the reasoning branch spends one unit per frame, reads
	// the extra frame, and returns frames+1. A usage frame cannot
	// supply this verdict either way: resolveTokens prefers a plausible
	// reported count wholesale, so the number a usage frame hands back
	// says nothing about which branches counted toward the hang-up.
	const frames = probeTokens / 2
	var sb strings.Builder
	for i := range frames + 1 {
		fmt.Fprintf(&sb, "data: {\"choices\":[{\"delta\":{\"content\":\"tok%d\",\"reasoning_content\":\"a longer reasoning run \"}}]}\n\n", i)
	}
	sb.WriteString("data: [DONE]\n\n")
	url := benchOpenAIStream(b, sb.String())

	b.ReportAllocs()
	var sink int
	for b.Loop() {
		n, ttft, err := probeOpenAI(context.Background(), Request{Base: url, Model: "m"}, openAISample(), "")
		if err != nil {
			b.Fatalf("probe stream: %v", err)
		}
		if n != frames {
			b.Fatalf("tokens = %d, want %d: the loop did not hang up at the content+reasoning budget (a dropped reasoning count reads the frame past it)", n, frames)
		}
		sink += n + int(ttft)
	}
	_ = sink
}
