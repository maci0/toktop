package bearer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A throttled engine's Retry-After is the wait a retrying caller acts on,
// so it rides the message on 429/503 and nowhere else: a Retry-After on
// any other status governs a request this surface never made.
func TestStatusErrorSpellsRetryAfterOnThrottledOnly(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"429 names it", http.StatusTooManyRequests, "http 429 Too Many Requests (retry after 30)"},
		{"503 names it", http.StatusServiceUnavailable, "http 503 Service Unavailable (retry after 30)"},
		{"404 does not", http.StatusNotFound, "http 404 Not Found: missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "30")
				w.WriteHeader(tc.status)
				io.WriteString(w, "missing")
			}))
			defer srv.Close()
			resp, err := http.Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer DrainAndClose(resp.Body)
			got := StatusError(srv.URL, resp).Error()
			if !strings.Contains(got, tc.want) {
				t.Errorf("StatusError = %q, want it to contain %q", got, tc.want)
			}
			if tc.status == http.StatusNotFound && strings.Contains(got, "retry after") {
				t.Errorf("StatusError = %q, want no retry-after on a 404", got)
			}
		})
	}
}
