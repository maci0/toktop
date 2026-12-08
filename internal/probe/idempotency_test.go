// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// TestProbePostIdempotencyKeyStableAcrossShapeWalk runs a logical probe
// whose first shape is refused with a 400 and whose accepted shape
// generates. The refusal happens before generation on a real engine, but
// the walk is still a re-execution of one logical probe: every attempt must
// carry the same Idempotency-Key, generated once per logical operation
// rather than once per attempt, so a gateway honouring the key can
// collapse a retry whose first attempt actually generated (a proxy that
// answers 400 after dispatch, a lost response replaced by a shape walk)
// onto one billed generation instead of two.
func TestProbePostIdempotencyKeyStableAcrossShapeWalk(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		n := len(keys)
		mu.Unlock()
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode probe request: %v", err)
		}
		if _, ok := body["max_tokens"]; ok {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"unsupported parameter: max_tokens"}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
		_ = n
	}))
	defer srv.Close()

	s := Run(context.Background(), Request{Kind: core.KindVLLM, Base: srv.URL, Model: "m"})
	if !s.OK {
		t.Fatalf("probe failed: %+v", s)
	}
	if len(keys) != 2 {
		t.Fatalf("POSTs = %d, want 2 (one refusal, one accepted shape); keys=%v", len(keys), keys)
	}
	if keys[0] == "" {
		t.Fatal("first attempt carried no Idempotency-Key: a billed generation retry cannot be deduped by the gateway")
	}
	if keys[0] != keys[1] {
		t.Fatalf("Idempotency-Key changed across attempts of one logical probe: %q then %q; every retry looks like a new operation", keys[0], keys[1])
	}
}

// TestProbePostIdempotencyKeyUniquePerLogicalOperation runs the same probe
// twice and requires distinct keys: a key minted once per logical
// operation must not collapse two genuinely separate probes into one.
func TestProbePostIdempotencyKeyUniquePerLogicalOperation(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"))
		w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	for range 2 {
		s := Run(context.Background(), Request{Kind: core.KindVLLM, Base: srv.URL, Model: "m"})
		if !s.OK {
			t.Fatalf("probe failed: %+v", s)
		}
	}
	if len(keys) != 2 {
		t.Fatalf("POSTs = %d, want 2", len(keys))
	}
	if keys[0] == "" || keys[1] == "" {
		t.Fatalf("probe POST carried no Idempotency-Key: %v", keys)
	}
	if keys[0] == keys[1] {
		t.Fatalf("two distinct logical probes shared Idempotency-Key %q", keys[0])
	}
}

// TestProbeOllamaPostCarriesIdempotencyKey: the Ollama dialect is the same
// billed POST on a gateway in front of the daemon; it gets the header too.
func TestProbeOllamaPostCarriesIdempotencyKey(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Write([]byte(`{"response":"one","done":false}` + "\n" +
			`{"response":"","done":true,"eval_count":9,"eval_duration":3000000000}` + "\n"))
	}))
	defer srv.Close()

	s := Run(context.Background(), Request{Kind: core.KindOllama, Base: srv.URL, Model: "m"})
	if !s.OK {
		t.Fatalf("probe failed: %+v", s)
	}
	if len(keys) != 1 || keys[0] == "" {
		t.Fatalf("ollama probe keys = %v, want one non-empty Idempotency-Key", keys)
	}
	// Distinct from a later logical probe of the same engine.
	s = Run(context.Background(), Request{Kind: core.KindOllama, Base: srv.URL, Model: "m"})
	if !s.OK {
		t.Fatalf("second probe failed: %+v", s)
	}
	if len(keys) != 2 || keys[0] == keys[1] {
		t.Fatalf("ollama probe keys = %v, want two distinct keys", keys)
	}
	_ = time.Now
}
