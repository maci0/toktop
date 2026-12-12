// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Path.glob is case-sensitive where the filesystem is (Linux), and font
// packages ship the same face under differently-cased stems:
// MESLO-...REGULAR.TTF, meslo-nerd-regular.ttf. The renderer's patterns ask
// for one casing, so on Linux a differently-cased install resolved to no
// font at all where Windows/macOS matched it. The search also tries the
// lowercased pattern and a case-folded walk, so resolve_fonts finds the
// face on every case-sensitive host too.
func TestScreenshotFontSearchIsCaseInsensitive(t *testing.T) {
	py := screenshotPython(t)
	dir := t.TempDir()
	for _, name := range []string{"MESLO-LG-NERD-FONT-REGULAR.TTF", "meslo-nerd-regular.ttf"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	probe := `
import sys
sys.path.insert(0, sys.argv[1])
import screenshot as s
s.FONT_ROOTS = (sys.argv[2],)
hits = [h.replace(chr(92), "/").rsplit("/", 1)[-1] for h in s._search("Meslo*Nerd*[Rr]egular*.ttf")]
for want in ("MESLO-LG-NERD-FONT-REGULAR.TTF", "meslo-nerd-regular.ttf"):
    print(want, "yes" if want in hits else "no:" + ",".join(hits))
`
	cmd := exec.Command(py, "-c", probe, filepath.Join(moduleRoot, "scripts"), dir)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("font search probe: %v\n%s%s", err, stdout.String(), stderr.String())
	}
	got := stdout.String()
	for _, want := range []string{"MESLO-LG-NERD-FONT-REGULAR.TTF", "meslo-nerd-regular.ttf"} {
		if !strings.Contains(got, want+" yes") {
			t.Errorf("font search missed %s:\n%s%s", want, got, stderr.String())
		}
	}
}
