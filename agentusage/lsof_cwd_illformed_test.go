package agentusage

import (
	"testing"
	"unicode/utf8"

	"github.com/maci0/toktop/internal/core"
)

// TestLsofCwdBoundaryDropsIllFormed pins the darwin cwdOf boundary: lsof
// prints a directory name's bytes as stored, which need not be valid
// UTF-8, and cwdOf decodes them through core.DropIllFormedBytes (the
// decode the /proc walk applies at its boundary) before parseLsofCwd.
// A raw decode would leave the ill-formed byte in Dir, a key no
// transcript path DirKey folds it against can produce.
func TestLsofCwdBoundaryDropsIllFormed(t *testing.T) {
	out := "p1\nfcwd\nn/Users/dev/caf\xe9-proj\n"
	got := parseLsofCwd(core.DropIllFormedBytes([]byte(out)))
	if got != "/Users/dev/caf-proj" {
		t.Errorf("cwd = %q, want %q (ill-formed byte decoded away at the boundary)", got, "/Users/dev/caf-proj")
	}
	if !utf8.ValidString(got) {
		t.Errorf("cwd = %q, want valid UTF-8", got)
	}
}
