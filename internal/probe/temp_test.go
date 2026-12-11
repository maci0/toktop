// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

// A probe exists to measure the same generation every wave. Temperature 0
// is what makes that true across engines: a pinned seed at 0.2 still draws
// fresh samples on engines that ignore seed or honor it only greedily, so
// tok/s noise read as regressions. Every shape that sends sampling values
// sends temp 0, and the reasoning shape sends neither (a model refusing
// sampling values refuses both). Ollama is the same pin.
func TestProbeTemperatureZero(t *testing.T) {
	for _, shape := range []openaiShape{shapeBoth, shapeCompletion, shapeLegacy, shapeReasoning} {
		b, err := openaiBody("m", shape)
		if err != nil {
			t.Fatalf("shape %d: %v", shape, err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("shape %d: %v", shape, err)
		}
		if shape == shapeReasoning {
			if _, ok := m["temperature"]; ok {
				t.Errorf("reasoning shape sent temperature: %s", b)
			}
			if _, ok := m["seed"]; ok {
				t.Errorf("reasoning shape sent seed: %s", b)
			}
			continue
		}
		if v, ok := m["temperature"]; !ok || v != float64(0) {
			t.Errorf("shape %d temperature = %v (present %v), want 0: %s", shape, m["temperature"], ok, b)
		}
		if v, ok := m["seed"]; !ok || v != float64(0) {
			t.Errorf("shape %d seed = %v (present %v), want pinned 0: %s", shape, m["seed"], ok, b)
		}
	}

	// Ollama carries the same pin in its options.
	var gotTemp, gotSeed float64
	var haveTemp, haveSeed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Options struct {
				Temperature *float64 `json:"temperature"`
				Seed        *int64   `json:"seed"`
			} `json:"options"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Options.Temperature != nil {
			haveTemp, gotTemp = true, *body.Options.Temperature
		}
		if body.Options.Seed != nil {
			haveSeed, gotSeed = true, float64(*body.Options.Seed)
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		fmt.Fprint(w, "{\"response\":\"one\",\"done\":true,\"eval_count\":1,\"eval_duration\":1000000000}\n")
	}))
	defer srv.Close()
	s := Run(context.Background(), Request{Kind: core.KindOllama, Base: srv.URL, Model: "m"})
	if !s.OK {
		t.Fatalf("ollama probe failed: %+v", s)
	}
	if !haveTemp || gotTemp != 0 {
		t.Errorf("ollama temperature present=%v value=%v, want 0", haveTemp, gotTemp)
	}
	if !haveSeed || gotSeed != 0 {
		t.Errorf("ollama seed present=%v value=%v, want pinned 0", haveSeed, gotSeed)
	}
}
