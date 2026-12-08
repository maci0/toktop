// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ansi_or_truecolor maps every colour name pyte can put in a cell to the
// palette, and everything else to default. It had no test: the render
// tests assert geometry, not pixels, so a name dropped from the table
// (or a bright variant mis-folded) would render in the default
// foreground with every test still green. The names below are pyte's
// own vocabulary for SGR 30-37/90-97, checked against a live pyte
// screen rather than guessed: 33 is "brown", not "yellow".
func TestScreenshotColourMapping(t *testing.T) {
	py := screenshotPython(t)
	script := filepath.Join(moduleRoot, "scripts")
	probe := `
import sys
sys.path.insert(0, sys.argv[1])
from screenshot import ansi_or_truecolor, ANSI16
names = ["black","red","green","brown","blue","magenta","cyan","white",
         "brightblack","brightred","brightgreen","brightbrown",
         "brightblue","brightmagenta","brightcyan","brightwhite"]
for n in names:
    print(n, ansi_or_truecolor(n))
for n in ["lightred","yellow","default","bogus",""]:
    print(n or "EMPTY", ansi_or_truecolor(n))
print("NONE", ansi_or_truecolor(None))
for h in ["#ff8800", "#FF8800", "ff8800", "#gg0000", "#ff88"]:
    print(h, ansi_or_truecolor(h))
print("ANSI16", [ANSI16[i] for i in range(8)])
`
	out, err := exec.Command(py, "-c", probe, script).CombinedOutput()
	if err != nil {
		t.Fatalf("colour probe: %v\n%s", err, out)
	}
	got := string(out)
	// Each named/bright colour must resolve to its ANSI16 slot, never
	// to default: a missing entry prints "None" here.
	for _, want := range []string{
		"black (95, 107, 122)",
		"red (227, 109, 109)",
		"green (76, 195, 138)",
		"brown (227, 179, 65)",
		"blue (122, 162, 212)",
		"magenta (201, 149, 108)",
		"cyan (94, 200, 216)",
		"white (215, 221, 229)",
		"brightblack (95, 107, 122)",
		"brightred (227, 109, 109)",
		"brightbrown (227, 179, 65)",
		"brightwhite (215, 221, 229)",
		"lightred (227, 109, 109)", // "light" folds to "bright"
		"#ff8800 (255, 136, 0)",
		"#FF8800 (255, 136, 0)",
		"ff8800 (255, 136, 0)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("colour probe missing %q:\n%s", want, got)
		}
	}
	// Unknown, default, empty and malformed-hex fall back to None
	// (the renderer then uses its default foreground/background).
	for _, want := range []string{
		"yellow None", // pyte says "brown"; "yellow" is not its word
		"default None",
		"bogus None",
		"EMPTY None",
		"NONE None",
		"#gg0000 None",
		"#ff88 None",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("colour probe missing fallback %q:\n%s", want, got)
		}
	}
}
