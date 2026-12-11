//go:build linux

package sysmon

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A hwmon name/label is firmware-written text on a mount toktop may not
// own. A non-UTF-8 byte (a Latin-1 "café", a Shift-JIS chip label) must
// cross the one boundary every other Linux reader in this package uses
// (kernelText: U+FFFD per ill-formed byte), not SanitizeText's drop,
// which would present "caf�" as "caf" with no sign anything was lost —
// and, worse, could join two halves into a needle the producer never
// wrote ("am<0xe9>dgpu" reading as the GPU chip "amdgpu").
func TestSensorLabelMarksIllFormedBytes(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"caf\xe9\n", "caf\uFFFD"},
		{"am\xe9dgpu\n", "am\uFFFDdgpu"},
		{"coretemp\n", "coretemp"},
		{"\xc3\xa9quipe\n", "équipe"},
	} {
		if got := sensorLabel(tc.in); got != tc.want {
			t.Errorf("sensorLabel(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := sensorLabel("caf\xe9"); !utf8.ValidString(got) || !strings.Contains(got, "\uFFFD") {
		t.Errorf("sensorLabel(caf\\xe9) = %q, want valid UTF-8 marking the lost byte", got)
	}
	// The manufactured needle must not classify as a GPU chip.
	if got := sensorLabel("am\xe9dgpu"); got == "amdgpu" {
		t.Errorf("sensorLabel joined a dropped byte into the amdgpu needle: %q", got)
	}
}
