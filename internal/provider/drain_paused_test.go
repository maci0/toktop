package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestGetJSONPausedTailIsTimeBounded pins the tail shape the cap cannot
// see: an engine answers one JSON value and then pauses mid-body, sending
// nothing for the cap to stop at. A synchronous drain waited out the
// shared client's full timeout (1.5s) on every poll; the drain shares
// the 1s deadline every other bearer drain already had.
func TestGetJSONPausedTailIsTimeBounded(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ready":true}`))
		w.(http.Flusher).Flush()
		<-done
	}))
	t.Cleanup(func() {
		close(done)
		srv.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var out struct {
		Ready bool `json:"ready"`
	}
	got := make(chan error, 1)
	go func() { got <- getJSON(ctx, srv.URL, &out) }()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("getJSON: %v", err)
		}
		if !out.Ready {
			t.Error("getJSON decoded ready=false from the served value")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("getJSON waited on a paused tail past the drain deadline")
	}
}

// TestDecodeScanJSONPausedTailIsTimeBounded pins the discovery shape of
// the same tail: a squatted port answers one JSON value then pauses, and
// the scan drain must give up at the bearer deadline rather than holding
// the sweep on a synchronous copy until the client timeout.
func TestDecodeScanJSONPausedTailIsTimeBounded(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a"}]}`))
		w.(http.Flusher).Flush()
		<-done
	}))
	t.Cleanup(func() {
		close(done)
		srv.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := make(chan *modelsResp, 1)
	go func() { got <- getOpenAIModels(ctx, srv.URL) }()
	select {
	case mr := <-got:
		if mr == nil || len(mr.Data) != 1 {
			t.Fatalf("getOpenAIModels = %+v, want one model", mr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("discovery scan waited on a paused tail past the drain deadline")
	}
}
