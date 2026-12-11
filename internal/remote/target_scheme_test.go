package remote

import "testing"

// RFC 3986 schemes are case-insensitive and url.Parse lowercases them, so
// SSH:// and ssh:// name one target. The prefix gate ran before the parse
// and refused the uppercase spelling outright, while the parser below it
// would have accepted it; the non-ASCII userinfo path (escapeRawUserinfo,
// fixed-offset slicing) must keep working on the uppercase spelling too.
func TestParseTargetAcceptsUppercaseScheme(t *testing.T) {
	for _, raw := range []string{
		"SSH://user@box:2222",
		"Ssh://user@box:2222",
		"ssh://user@box:2222",
		"SSH://café@box:2222",
		"SSH://cafe\u0301@box:2222",
	} {
		got, err := ParseTarget(raw)
		if err != nil {
			t.Fatalf("ParseTarget(%q) = %v, want nil", raw, err)
		}
		wantUser := "user"
		if got.Host != "box" || got.Port != 2222 {
			t.Fatalf("ParseTarget(%q) = %+v, want box:2222", raw, got)
		}
		if raw != "SSH://user@box:2222" && raw != "Ssh://user@box:2222" && raw != "ssh://user@box:2222" {
			wantUser = "café"
		}
		if got.User != wantUser {
			t.Fatalf("ParseTarget(%q).User = %q, want %q", raw, got.User, wantUser)
		}
	}
	// Case variants of one spelling collapse to one target, like the
	// normalization variants ParseTargets already collapses.
	got, dupes, err := ParseTargets([]string{"SSH://user@box:2222", "ssh://user@box:2222"})
	if err != nil {
		t.Fatalf("ParseTargets(SSH/ssh) = %v, want nil", err)
	}
	if len(got) != 1 || len(dupes) != 1 {
		t.Fatalf("ParseTargets(SSH/ssh) = %+v / %+v, want one target and one duplicate", got, dupes)
	}
}

// The fold is ASCII-only: U+212A (KELVIN SIGN) and U+017F (long s) fold to
// ASCII letters under a full case fold, but they are not the scheme the
// operator wrote, so they must not pass the gate.
func TestParseTargetRejectsFoldLookalikeScheme(t *testing.T) {
	for _, raw := range []string{"\u212aSH://user@box:2222", "\u017fSH://user@box:2222", "SS\u212a://user@box:2222"} {
		if got, err := ParseTarget(raw); err == nil {
			t.Fatalf("ParseTarget(%q) = %+v, want an error", raw, got)
		}
	}
}
