// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// A terminal 400 -- every request shape refused -- carries the same
// Retry-After floor as the 404 and 401/403 refusals: without it the
// collector's cadence re-POSTs the whole shape walk (up to four requests,
// each counted by a billed gateway) every ProbeBackendGap for the life of
// the run. The walk still happens once: the backoff spaces waves, it does
// not shorten the walk that finds the shape an engine accepts.
func TestRunTerminal400BacksOff(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
	}{
		{name: "bad request", code: http.StatusBadRequest},
		{name: "unprocessable", code: http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n++
				w.WriteHeader(tc.code)
				fmt.Fprint(w, `{"error":"bad request"}`)
			}))
			defer srv.Close()
			s := Run(context.Background(), Request{Kind: core.KindVLLM, Base: srv.URL, Model: "m"})
			if n != len(openaiShapes) {
				t.Fatalf("POSTs = %d, want %d (the whole shape walk, once)", n, len(openaiShapes))
			}
			if s.OK || s.RetryAfter != retryAfterBadRequest {
				t.Fatalf("%d sample = %+v, want RetryAfter %s", tc.code, s, retryAfterBadRequest)
			}
		})
	}

	// The Ollama dialect shares postJSONKeyed, so its terminal 400 carries
	// the same floor with a single POST -- no walk to exhaust first.
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n++
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"bad request"}`)
	}))
	defer srv.Close()
	s := Run(context.Background(), Request{Kind: core.KindOllama, Base: srv.URL, Model: "m"})
	if n != 1 {
		t.Fatalf("ollama POSTs = %d, want 1", n)
	}
	if s.OK || s.RetryAfter != retryAfterBadRequest {
		t.Fatalf("ollama 400 sample = %+v, want RetryAfter %s", s, retryAfterBadRequest)
	}
}

// Run refuses a generation POST to an embedding or reranking model. Those
// ids take no prompt tokens and report no decode rate, so the POST is billed
// spend for a number that cannot exist; the guard sits in Run itself, not
// only in SelectModel, so no caller can spend on an id it never vetted. The
// families that spell neither "embed" nor "rerank" (bge, e5, gte, voyage,
// minilm) are refused the same way.
//
// A transient 5xx from a gateway fronting the engine carries the same
// Retry-After floor as 429/503: without it the auto-probe tick re-POSTs a
// generation at the broken gateway every ProbeBackendGap for the life of the
// run, each attempt counted whether or not it generates. A Retry-After the
// gateway sends on the 5xx is honored through the same floor/cap.
func TestRunTransient5xxBacksOff(t *testing.T) {
	for _, tc := range []struct {
		name       string
		code       int
		retryAfter string
		want       time.Duration
	}{
		{name: "internal error floors", code: http.StatusInternalServerError, want: retryAfterDefault},
		{name: "bad gateway floors", code: http.StatusBadGateway, want: retryAfterDefault},
		{name: "gateway timeout floors", code: http.StatusGatewayTimeout, want: retryAfterDefault},
		{name: "honors gateway Retry-After", code: http.StatusBadGateway, retryAfter: "30", want: 30 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n++
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.code)
				fmt.Fprint(w, `{"error":"boom"}`)
			}))
			defer srv.Close()
			s := Run(context.Background(), Request{Kind: core.KindVLLM, Base: srv.URL, Model: "m"})
			if n != 1 {
				t.Fatalf("POSTs = %d, want 1 (no retry in-run)", n)
			}
			if s.OK || s.RetryAfter != tc.want {
				t.Fatalf("%d sample = %+v, want RetryAfter %s", tc.code, s, tc.want)
			}
		})
	}
}

func TestRunRefusesEmbedModel(t *testing.T) {
	for _, model := range []string{
		"bge-m3", "bge-large-en-v1.5", "text-embedding-3-small", "e5-base-v2",
		"gte-large", "voyage-3", "all-minilm-l6-v2", "m3e-reranker",
		"bge", "e5", "gte", "paraphrase-multilingual-mpnet-base-v2", "whisper-large-v3",
	} {
		var n int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n++
			w.Header().Set("Content-Type", "application/x-ndjson")
			fmt.Fprint(w, "{\"response\":\"one\",\"done\":true,\"eval_count\":1,\"eval_duration\":1000000000}\n")
		}))
		s := Run(context.Background(), Request{Kind: core.KindOllama, Base: srv.URL, Model: model})
		srv.Close()
		if n != 0 {
			t.Errorf("%q: POSTs = %d, want 0 (refused before any generation)", model, n)
		}
		if s.OK || s.Err != "not a generation model" {
			t.Errorf("%q: sample = %+v, want Err %q", model, s, "not a generation model")
		}
		if got := SelectModel([]core.ModelInfo{{Name: model, SizeVRAM: 1}}); got != "" {
			t.Errorf("%q: SelectModel = %q, want no probe target", model, got)
		}
	}
}
