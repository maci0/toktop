// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package selfupdate

import "testing"

func TestGitHubTokenTrimsSurroundingWhitespace(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"tok\n", "tok"},
		{" tok ", "tok"},
		{"\ttok\r\n", "tok"},
		{"  \n", ""},
		{"\ufefftok", "tok"},
		{"\ufeff", ""},
	} {
		t.Setenv(TokenFallbackEnv, "")
		t.Setenv(TokenEnv, tt.in)
		got, err := githubToken()
		if err != nil {
			t.Fatalf("%q: unexpected error %v", tt.in, err)
		}
		if got != tt.want {
			t.Fatalf("githubToken(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	t.Setenv(TokenEnv, "a\nb")
	if _, err := githubToken(); err == nil {
		t.Fatal("interior line break must be refused")
	}
	// A BOM-only value carries no token: it falls through to the fallback
	// rather than winning as a credential net/http refuses.
	t.Setenv(TokenFallbackEnv, "ghp_gh")
	t.Setenv(TokenEnv, "\ufeff")
	if got, err := githubToken(); err != nil || got != "ghp_gh" {
		t.Fatalf("BOM-only GITHUB_TOKEN: got %q, %v; want ghp_gh", got, err)
	}
}

// GH_TOKEN is the fallback gh exports: it authenticates when GITHUB_TOKEN
// is unset or blank, and GITHUB_TOKEN wins when both carry a token.
func TestGitHubTokenFallsBackToGH(t *testing.T) {
	t.Setenv(TokenEnv, "")
	t.Setenv(TokenFallbackEnv, "ghp_gh\n")
	if got, err := githubToken(); err != nil || got != "ghp_gh" {
		t.Fatalf("GH_TOKEN only: got %q, %v; want ghp_gh", got, err)
	}
	t.Setenv(TokenEnv, "ghp_main")
	if got, err := githubToken(); err != nil || got != "ghp_main" {
		t.Fatalf("both set: got %q, %v; want ghp_main", got, err)
	}
	t.Setenv(TokenEnv, "")
	t.Setenv(TokenFallbackEnv, "a\nb")
	if _, err := githubToken(); err == nil {
		t.Fatal("interior line break in GH_TOKEN must be refused")
	}
}
