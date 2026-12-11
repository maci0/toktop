package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/maci0/toktop/internal/core"
)

// openAICompat scrapes any server exposing Prometheus /metrics plus
// /v1/models: vLLM, SGLang, llama.cpp-server, TGI, LocalAI, LiteLLM,
// GPUStack, Lemonade and anything else OpenAI-shaped.
type openAICompat struct {
	base    string
	label   string
	kind    string
	version versionCache
}

// NewOpenAICompat monitors any OpenAI-shaped server at base. label names it
// in the UI (an engine found by fingerprinting passes its kind, an endpoint
// attached with --add names itself) and kind is the fingerprint the rest of
// the dashboard keys behavior off.
func NewOpenAICompat(base, label, kind string) Provider {
	o := &openAICompat{base: strings.TrimRight(base, "/"), label: label, kind: kind}
	return Provider{Label: o.label, Addr: o.base, Kind: o.kind, Poll: o.poll}
}

func (o *openAICompat) poll(ctx context.Context) (*Metrics, error) {
	m := &Metrics{}
	var lm struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength int64  `json:"context_length"`
			MaxContextLen int64  `json:"max_context_length"` // LM Studio shape
		} `json:"data"`
	}
	// /metrics and /v1/models are independent GETs against the same host;
	// waiting out one before starting the other doubles poll latency on
	// the collector's critical path (every backend, every interval).
	var (
		text      string
		merr      error
		modelsErr error
	)
	var wg sync.WaitGroup
	wg.Go(func() {
		text, merr = getText(ctx, httpClient, o.base+"/metrics")
	})
	wg.Go(func() {
		modelsErr = getJSON(ctx, o.base+"/v1/models", &lm)
	})
	wg.Wait()
	if merr != nil && o.kind == core.KindVLLM {
		return nil, merr // vLLM without metrics is not worth showing
	}
	if merr == nil {
		classify(parseProm(text), m)
	}
	haveModels := modelsErr == nil
	if haveModels {
		for _, d := range lm.Data {
			if len(m.Models) >= core.ModelsMax {
				break
			}
			if name := core.ModelName(d.ID); name != "" {
				mi := core.ModelInfo{Name: name}
				if n := max(d.ContextLength, d.MaxContextLen); n > 0 {
					mi.CtxMax = core.SatCtxMax(uint64(n))
				}
				m.Models = append(m.Models, mi)
			}
		}
	}

	enriched := false
	var enrichErr error
	switch o.kind {
	case core.KindLMStudio:
		enriched, enrichErr = enrichLMStudio(ctx, o.base, m)
	case core.KindLemonade:
		enriched, enrichErr = enrichLemonade(ctx, o.base, m)
	}
	// A /metrics scrape that failed while the poll still answered leaves an
	// engine the dashboard draws as healthy with every throughput number zero:
	// the counters that produce them never arrived, and nothing on the frame
	// says so. Carrying the reason on the result lets the collector audit it
	// on its own boundary, instead of an operator reading an engine that
	// cannot be measured as one that is merely idle. Folded and bounded here,
	// where the engine's own text is first met, for the reason ScrapeErr
	// documents: an engine error embeds whatever literal tripped its decoder.
	if merr != nil {
		m.ScrapeErr = core.Snippet([]byte(core.RedactHome(merr.Error())))
	}
	// The model listing is the only poll output naming a model: classify
	// keys on metric family names, never labels. A listing that refused
	// while /metrics answered leaves counters flowing under no name the
	// operator can act on, and the poll reads healthy. Carry that failure
	// on the same degraded-sub-request carrier, except when an enrich
	// feed answered instead: then the listing failure is the expected
	// fallback (Lemonade's /v1/models is auth-walled by design), and the
	// native feed's models are the truth. When nothing answered, the
	// down-engine branch below reports it as part of the poll error.
	if modelsErr != nil && merr == nil && !enriched {
		e := core.Snippet([]byte(core.RedactHome(modelsErr.Error())))
		if m.ScrapeErr == "" {
			m.ScrapeErr = e
		} else {
			m.ScrapeErr = core.Snippet([]byte(m.ScrapeErr + "; " + e))
		}
	}
	// A native enrich endpoint that refuses while the thin listing still
	// answered leaves the poll reading healthy on the fallback listing, with
	// no loaded-state or context-length data and no reason on screen: the
	// enrich call's failure was discarded on the way back to false. Carry it
	// the same way a failed /metrics scrape rides above, so the collector
	// audits the degraded sub-request instead of the operator reading a
	// stale thin listing as the engine's truth. Only an enrich failure that
	// the down-engine branch below does not already report: when nothing
	// answered, that branch joins this error into the poll error itself
	// instead, so it is not reported twice.
	if enrichErr != nil && (haveModels || merr == nil || enriched) {
		e := core.Snippet([]byte(core.RedactHome(enrichErr.Error())))
		if m.ScrapeErr == "" {
			m.ScrapeErr = e
		} else {
			m.ScrapeErr = core.Snippet([]byte(m.ScrapeErr + "; " + e))
		}
	}
	// One of /metrics, /v1/models, or a native enrich endpoint is
	// enough; none of them answering is a down engine, not an idle one.
	// Both failures are reported: the one that reaches the operator is
	// often the one they do not need to fix.
	if !haveModels && merr != nil && !enriched {
		return nil, fmt.Errorf("no known endpoints on %s: %w", o.base, errors.Join(merr, modelsErr, enrichErr))
	}
	if m.Version == "" {
		m.Version = o.version.fetch(ctx, o.base)
	}
	return m, nil
}

// enrichLMStudio pulls the native /api/v0/models feed: loaded LLMs and
// context lengths that the thin OpenAI listing lacks. Unloaded catalog
// entries are dropped so a probe cannot JIT-load a cold weight.
func enrichLMStudio(ctx context.Context, base string, m *Metrics) (bool, error) {
	var v0 struct {
		Data []struct {
			ID            string `json:"id"`
			Type          string `json:"type"`
			State         string `json:"state"`
			MaxContextLen int64  `json:"max_context_length"`
		} `json:"data"`
	}
	if err := getJSON(ctx, base+"/api/v0/models", &v0); err != nil {
		return false, err
	}
	m.Models = m.Models[:0]
	for _, d := range v0.Data {
		if len(m.Models) >= core.ModelsMax {
			break
		}
		// FoldASCII, not EqualFold: "llm" and "loaded" are ASCII protocol
		// tokens, and EqualFold's simple fold also maps U+212A onto "k" and
		// U+017F onto "s". No letter of either token folds from a non-ASCII
		// rune today, but folding a protocol token by Unicode orbit is the
		// wrong rule to leave in place for the next token that gains an "s".
		if d.Type != "" && core.FoldASCII(d.Type) != "llm" {
			continue // embeddings and friends are noise here
		}
		// JIT-loading an unloaded catalog entry on 'p' burns VRAM and
		// folds load time into TTFT. Missing state (older servers) stays.
		if d.State != "" && core.FoldASCII(d.State) != "loaded" {
			continue
		}
		name := core.ModelName(d.ID)
		if name == "" { // no id, or an id made only of control characters
			continue // names no model
		}
		mi := core.ModelInfo{Name: name}
		if d.MaxContextLen > 0 {
			mi.CtxMax = core.SatCtxMax(uint64(d.MaxContextLen))
		}
		m.Models = append(m.Models, mi)
	}
	return true, nil
}

// enrichLemonade reads /v1/health: version plus loaded-model inventory.
func enrichLemonade(ctx context.Context, base string, m *Metrics) (bool, error) {
	var h struct {
		Version     string `json:"version"`
		ModelLoaded string `json:"model_loaded"`
		AllLoaded   []struct {
			ModelName string  `json:"model_name"`
			CtxSize   float64 `json:"ctx_size"`
		} `json:"all_models_loaded"`
	}
	if err := getJSON(ctx, base+"/v1/health", &h); err != nil {
		return false, err
	}
	if h.Version != "" {
		m.Version = capVersion(h.Version)
	}
	switch {
	case len(h.AllLoaded) > 0:
		m.Models = m.Models[:0]
		for _, mm := range h.AllLoaded {
			if len(m.Models) >= core.ModelsMax {
				break
			}
			name := core.ModelName(mm.ModelName)
			if name == "" {
				continue
			}
			mi := core.ModelInfo{Name: name}
			if mm.CtxSize > 0 {
				// SatCtxMax, not SatUint: the float spelling can carry
				// 1e300, and SatUint would saturate it to MaxUint64
				// (clamped to MaxInt64 here) — a 2^63-token window
				// presented as fact. Past the sane ceiling the reading
				// collapses to unknown, like the int64 listings above.
				mi.CtxMax = core.SatCtxMax(core.SatUint(mm.CtxSize))
			}
			m.Models = append(m.Models, mi)
		}
	case h.ModelLoaded != "":
		if name := core.ModelName(h.ModelLoaded); name != "" {
			m.Models = []core.ModelInfo{{Name: name}}
		}
	}
	return true, nil
}
