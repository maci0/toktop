// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package remote

import (
	"strings"
	"testing"
)

// ParseTarget's table only reaches validTargetField's whitespace branch: every
// control character it rejects also has to survive url.Parse to get there. A
// host carrying ESC or DEL does, and it is the one that matters, because the
// first-use, forwarding-failure, and connection-lost messages print it to the
// operator's terminal.
func TestValidTargetField(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		wantErr string
	}{
		{"empty user is legal", "", ""},
		{"an ordinary host", "gpu-box.lab", ""},
		{"punycode and dots", "xn--bcher-kva.example.com", ""},
		{"an ipv6 literal", "[2001:db8::1]", ""},
		{"a space", "bad host", "whitespace"},
		{"a tab", "bad\thost", "whitespace"},
		{"a carriage return", "bad\rhost", "whitespace"},
		{"a newline", "bad\nhost", "whitespace"},
		{"a NUL", "bad\x00host", "whitespace"},
		{"an ESC", "bad\x1bhost", "control"},
		{"a CSI title-set", "bad\x1b]0;pwned\x07host", "control"},
		{"BEL on its own", "bad\x07host", "control"},
		{"the C0 boundary below newline", "bad\x1fhost", "control"},
		{"DEL", "bad\x7fhost", "control"},
		{"a control character only after a long host", strings.Repeat("a", 200) + "\x1b", "control"},
		{"a right-to-left override", "bad\u202ehost", "invisible"},
		{"a left-to-right mark", "bad\u200fhost", "invisible"},
		{"a zero-width space", "bad\u200bhost", "invisible"},
		{"a soft hyphen", "bad\u00adhost", "invisible"},
		{"a variation selector", "bad\ufe0fhost", "invisible"},
		{"a tag character", "bad\U000e0061host", "invisible"},
		{"a Unicode space", "bad\u00a0host", "whitespace"},
		{"an em space", "bad\u2003host", "whitespace"},
		{"an ideographic space", "bad\u3000host", "whitespace"},
		{"a dash-led field reads as an ssh option", "-oProxyCommand=evil", "option"},
		{"a dash-only field", "-", "option"},
		{"an accented host stays legal", "équipe.example.com", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validTargetField(c.in)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("validTargetField(%q) = %v, want nil", c.in, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validTargetField(%q) = nil, want an error mentioning %q", c.in, c.wantErr)
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("validTargetField(%q) = %q, want it to mention %q", c.in, err, c.wantErr)
			}
		})
	}
}

// The end-to-end proof that the control branch is reached, not just the
// unit-level one: an ssh URL is the only way an operator supplies a host, and
// the escape must not survive the round trip to a dial.
func TestParseTargetRejectsTerminalEscapesInHostAndUser(t *testing.T) {
	for _, raw := range []string{
		"ssh://bad\x1b]0;pwned\x07host",
		"ssh://bad\x7fhost",
		"ssh://bad\x1bhost",
		"ssh://bad\x1buser@host",
	} {
		if got, err := ParseTarget(raw); err == nil {
			t.Errorf("ParseTarget(%q) = %+v, want an error", raw, got)
		}
	}
}

// UserHost is what goes into the ssh argv, so an absent user must produce the
// bare host and ssh applies its own default.
func TestTargetUserHost(t *testing.T) {
	if got := (Target{Host: "box"}).UserHost(); got != "box" {
		t.Errorf("UserHost with no user = %q, want %q", got, "box")
	}
	if got := (Target{User: "root", Host: "box"}).UserHost(); got != "root@box" {
		t.Errorf("UserHost = %q, want %q", got, "root@box")
	}
	if got := (Target{}).UserHost(); got != "" {
		t.Errorf("UserHost with neither = %q, want empty", got)
	}
}

// The audit log keeps the host and drops the account: a line that outlives the
// run gets quoted into a bug report, and a login names a person on the host.
// RedactUser is the same fold for an error text a dial already prefixed with
// the target, and it must leave the host and every other word alone.
func TestTargetLogHostAndRedactUser(t *testing.T) {
	tgt := Target{User: "root", Host: "box"}
	if got := tgt.LogHost(); got != "box" {
		t.Errorf("LogHost = %q, want %q", got, "box")
	}
	for _, tc := range []struct{ msg, want string }{
		{"ssh root@box: unable to authenticate", "ssh @box: unable to authenticate"},
		{"root@box twice: root@box", "@box twice: @box"},
		{"refused by a server named root@box.example", "refused by a server named @box.example"},
		{"no account in this one", "no account in this one"},
	} {
		if got := tgt.RedactUser(tc.msg); got != tc.want {
			t.Errorf("RedactUser(%q) = %q, want %q", tc.msg, got, tc.want)
		}
	}
	// An empty user is not the empty string to be replaced everywhere: the
	// fold would turn every bare "@" in the text into a match.
	anon := Target{Host: "box"}
	if got := anon.RedactUser("a@b and @box"); got != "a@b and @box" {
		t.Errorf("RedactUser with no user = %q, want it unchanged", got)
	}
}

func TestTargetUserOr(t *testing.T) {
	if got := (Target{User: "root", Host: "box"}).userOr("fallback"); got != "root" {
		t.Errorf("userOr = %q, want the explicit user", got)
	}
	if got := (Target{Host: "box"}).userOr("fallback"); got != "fallback" {
		t.Errorf("userOr with no user = %q, want the default", got)
	}
}

func TestParseTargets(t *testing.T) {
	got, _, err := ParseTargets(nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("ParseTargets(nil) = %v, %v; want no targets and no error", got, err)
	}
	got, _, err = ParseTargets([]string{"ssh://user@box:2222", "ssh://other"})
	if err != nil {
		t.Fatalf("ParseTargets(valid) = %v, want nil", err)
	}
	if len(got) != 2 || got[0].Host != "box" || got[0].Port != 2222 {
		t.Fatalf("ParseTargets(valid) = %+v, want box:2222 and other", got)
	}
	for _, bad := range []string{"ssh://", "ssh://user:secret@box", "ssh://a b"} {
		if _, _, err := ParseTargets([]string{bad}); err == nil {
			t.Fatalf("ParseTargets(%q) = nil error, want rejection", bad)
		}
	}
}

// One host, two spellings. The NFD spelling is what a macOS terminal hands
// the operator for an accented host, and it is the same host: attaching it
// twice forwards the same remote ports twice and lists the same engines
// under two local addresses, so their tokens land in the totals twice.
func TestParseTargetsCollapsesNormalizationVariants(t *testing.T) {
	const composed = "caf\u00e9.example"    // é as one code point
	const decomposed = "cafe\u0301.example" // e + combining acute
	got, dupes, err := ParseTargets([]string{
		"ssh://user@" + composed + ":2222",
		"ssh://user@" + decomposed + ":2222",
	})
	if err != nil {
		t.Fatalf("ParseTargets(nfd) = %v, want nil", err)
	}
	if len(got) != 1 {
		t.Fatalf("ParseTargets(nfd) = %+v, want one target", got)
	}
	if len(dupes) != 1 {
		t.Fatalf("ParseTargets(nfd) duplicates = %+v, want the NFD spelling dropped", dupes)
	}
	if foldHost(composed) != foldHost(decomposed) {
		t.Fatalf("foldHost(%q) = %q, foldHost(%q) = %q; want one key",
			composed, foldHost(composed), decomposed, foldHost(decomposed))
	}
}

// The host fold is simple case folding over the composed form, so a
// capital accented host keys with its lowercase spelling (the pin and the
// ssh_config block the operator wrote lowercase), while the runes a full
// case mapping would erase onto ASCII stay distinct hosts.
func TestFoldHostCases(t *testing.T) {
	same := [][2]string{
		{"CAF\u00c9.example", "caf\u00e9.example"},
		{"STRASSE.example", "strasse.example"},
		{"box.example.", "box.example"}, // trailing dot is the DNS root
	}
	for _, pair := range same {
		if foldHost(pair[0]) != foldHost(pair[1]) {
			t.Errorf("foldHost(%q) = %q, foldHost(%q) = %q; want one key", pair[0], foldHost(pair[0]), pair[1], foldHost(pair[1]))
		}
	}
	distinct := [][2]string{
		{"\u0130.example", "i.example"},            // U+0130 folds to itself, not "i"
		{"stra\u00dfe.example", "strasse.example"}, // ß folds to itself, not "ss"
	}
	for _, pair := range distinct {
		if foldHost(pair[0]) == foldHost(pair[1]) {
			t.Errorf("foldHost folded %q onto %q (%q): distinct hosts must not match", pair[0], pair[1], foldHost(pair[0]))
		}
	}
}

// A target named twice must attach once. Attaching it twice opens a second
// ssh connection, forwards the same remote ports onto a second set of local
// listeners, and lists that host's engines again under different local
// addresses, so its tokens land in the totals twice.
func TestParseTargetsCollapsesRepeats(t *testing.T) {
	got, dupes, err := ParseTargets([]string{"ssh://user@dupbox:2222", "ssh://user@dupbox:2222", "ssh://user@DUPBOX:2222"})
	if err != nil {
		t.Fatalf("ParseTargets(repeat) = %v, want nil", err)
	}
	if len(got) != 1 {
		t.Fatalf("ParseTargets(repeat) = %+v, want one target", got)
	}
	if len(dupes) != 2 || dupes[0].Host != "dupbox" {
		t.Fatalf("ParseTargets(repeat) duplicates = %+v, want the two dropped targets", dupes)
	}
	// A different port or account on the same host is a different target.
	got, dupes, err = ParseTargets([]string{"ssh://user@dupbox:2222", "ssh://user@dupbox:2223", "ssh://other@dupbox:2222"})
	if err != nil {
		t.Fatalf("ParseTargets(distinct) = %v, want nil", err)
	}
	if len(got) != 3 || len(dupes) != 0 {
		t.Fatalf("ParseTargets(distinct) = %+v with %d duplicates, want three targets", got, len(dupes))
	}
}

// An accented Host pattern in ~/.ssh/config is the same host as the accented
// name on the command line, whichever normalization form each side was
// written in. A macOS editor saves the config decomposed while the URL and
// DNS speak the composed form, and path.Match compares runes, so folding only
// the name left the block unmatched: its HostName, User, Port and
// IdentityFile were all skipped, and the dial went to the default port with
// the default key.
func TestParseSSHConfigMatchesAccentedPatternInEitherForm(t *testing.T) {
	const composed = "caf\u00e9.example"    // é as one code point
	const decomposed = "cafe\u0301.example" // e + combining acute

	for _, tc := range []struct {
		name    string
		pattern string
	}{
		{"composed pattern", composed},
		{"decomposed pattern", decomposed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := []byte("Host " + tc.pattern + "\n  HostName 10.0.0.5\n  Port 2222\n  User deploy\n")
			// The name arrives decomposed, as a macOS terminal supplies it.
			entry := parseSSHConfig(cfg, decomposed)
			if entry == nil {
				t.Fatalf("parseSSHConfig(%s) = nil, want the block to match", tc.pattern)
			}
			if entry.HostName != "10.0.0.5" || entry.Port != 2222 || entry.User != "deploy" {
				t.Errorf("parseSSHConfig(%s) = %+v, want 10.0.0.5:2222 as deploy", tc.pattern, entry)
			}
		})
	}
}

// A config saved as UTF-8 with BOM still yields its first Host block, and a
// decomposed HostName is composed like the URL host fold, so the dial and
// the host-key store see one host rather than two spellings of it.
func TestParseSSHConfigStripsBOMAndComposesHostName(t *testing.T) {
	cfg := []byte("\ufeffHost box\n  HostName cafe\u0301.example\n  User deploy\n")
	entry := parseSSHConfig(cfg, "box")
	if entry == nil {
		t.Fatalf("parseSSHConfig(BOM) = nil, want the block to match")
	}
	if entry.HostName != "caf\u00e9.example" || entry.User != "deploy" {
		t.Errorf("parseSSHConfig(BOM) = %+v, want composed HostName as deploy", entry)
	}
}

// The user is composed at ingestion the way the host is folded, so one
// account spelled NFC and NFD (percent-encoded either way, or typed raw)
// is one target; the account name itself is not case-folded, because
// accounts are case-sensitive where hosts are not.
func TestParseTargetsCollapsesUserNormalizationVariants(t *testing.T) {
	got, dupes, err := ParseTargets([]string{
		"ssh://caf%C3%A9@box:2222",
		"ssh://cafe%CC%81@box:2222",
	})
	if err != nil {
		t.Fatalf("ParseTargets(user variants) = %v, want nil", err)
	}
	if len(got) != 1 {
		t.Fatalf("ParseTargets(user variants) = %+v, want one target", got)
	}
	if len(dupes) != 1 {
		t.Fatalf("ParseTargets(user variants) duplicates = %+v, want the NFD spelling dropped", dupes)
	}
	if got[0].User != "café" {
		t.Fatalf("target user = %q, want the composed NFC spelling", got[0].User)
	}
	got, dupes, err = ParseTargets([]string{"ssh://User@box:2222", "ssh://user@box:2222"})
	if err != nil {
		t.Fatalf("ParseTargets(user case) = %v, want nil", err)
	}
	if len(got) != 2 || len(dupes) != 0 {
		t.Fatalf("ParseTargets(user case) = %+v / %+v, want two targets (accounts stay case-sensitive)", got, dupes)
	}
}

// url.Parse rejects raw non-ASCII userinfo while accepting it in the host,
// so ssh://josé@box was refused as unparseable where the field validator
// permits the account. The raw spelling parses to the same account the
// percent-encoded one names.
func TestParseTargetAcceptsRawNonASCIIUser(t *testing.T) {
	for _, raw := range []string{"ssh://café@box:2222", "ssh://café@box:2222"} {
		got, err := ParseTarget(raw)
		if err != nil {
			t.Fatalf("ParseTarget(%q) = %v, want nil", raw, err)
		}
		if got.User != "café" || got.Host != "box" || got.Port != 2222 {
			t.Fatalf("ParseTarget(%q) = %+v, want composed user on box:2222", raw, got)
		}
	}
}
