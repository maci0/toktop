// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package selfupdate

import (
	"context"
	"net/http"
	"testing"
)

// A redirect back to api.github.com must not carry the token: the first
// request asked the API for the release, and a hop that returns there is a
// different request (a release asset the API redirects to a CDN, or a
// different API path) than the one the token was minted for.
func TestGitHubRedirectStripsAuthOnEveryHop(t *testing.T) {
	for _, target := range []string{
		"https://api.github.com/repos/maci0/toktop/releases/latest",
		"https://objects.githubusercontent.com/x",
		"https://github.com/x",
	} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer secret")
		via, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.github.com/repos/maci0/toktop/releases/latest", nil)
		via.Header.Set("Authorization", "Bearer secret")
		if err := githubRedirect(req, []*http.Request{via}); err != nil {
			t.Fatalf("redirect to %s: %v", target, err)
		}
		if got := req.Header.Get("Authorization"); got != "" {
			t.Fatalf("redirect to %s kept Authorization %q", target, got)
		}
	}
}
