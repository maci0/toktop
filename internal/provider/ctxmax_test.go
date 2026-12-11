package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

// An engine listing is untrusted model-shaped output: the context length
// it claims renders verbatim as fact, so a past-ceiling count (the int64
// a listing field can carry, or a 1e300 float) must collapse to unknown
// (0) on every ingestion path rather than present a 2^63-token window.
// A legitimate window survives untouched.
func TestPollBoundsEngineCtxMax(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind string
		path string
		body string
		want uint64
	}{
		{
			name: "openai listing hostile",
			kind: core.KindOpenAI,
			path: "/v1/models",
			body: `{"data":[{"id":"m","context_length":9223372036854775807}]}`,
			want: 0,
		},
		{
			name: "openai listing legitimate",
			kind: core.KindOpenAI,
			path: "/v1/models",
			body: `{"data":[{"id":"m","context_length":200000}]}`,
			want: 200000,
		},
		{
			name: "lmstudio enrich hostile",
			kind: core.KindLMStudio,
			path: "/api/v0/models",
			body: `{"data":[{"id":"m","type":"llm","state":"loaded","max_context_length":9223372036854775807}]}`,
			want: 0,
		},
		{
			name: "lemonade float hostile",
			kind: core.KindLemonade,
			path: "/v1/health",
			body: `{"status":"ok","version":"1","all_models_loaded":[{"model_name":"m","ctx_size":1e300}]}`,
			want: 0,
		},
		{
			name: "lemonade float legitimate",
			kind: core.KindLemonade,
			path: "/v1/health",
			body: `{"status":"ok","version":"1","all_models_loaded":[{"model_name":"m","ctx_size":4096}]}`,
			want: 4096,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case tc.path:
					w.Write([]byte(tc.body))
				case "/v1/models":
					w.Write([]byte(`{"data":[{"id":"fallback"}]}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			p := NewOpenAICompat(srv.URL, "t", tc.kind)
			m, err := p.Poll(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Models) != 1 {
				t.Fatalf("models = %+v", m.Models)
			}
			if m.Models[0].CtxMax != tc.want {
				t.Errorf("CtxMax = %d, want %d", m.Models[0].CtxMax, tc.want)
			}
		})
	}
}
