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
	} {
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
}
