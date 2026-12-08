// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// screenshotPython locates an interpreter with the renderer's runtime pins
// installed, or skips the check. It is the scratch venv `make scripts-env`
// builds when it can and whatever python3 is on PATH after that, so the gate
// runs in CI's scripts env and stays silent on a machine that never installed
// one.
func screenshotPython(t *testing.T) string {
	t.Helper()
	candidates := []string{
		filepath.Join(moduleRoot, "dist", "scripts-env", "bin", "python"),
		filepath.Join(moduleRoot, "dist", "scripts-env", "Scripts", "python.exe"),
	}
	if p, err := exec.LookPath("python3"); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		// Each candidate is one of the paths built above, never user input.
		if err := exec.Command(c, "-c", "import pyte, wcwidth, PIL").Run(); err == nil {
			return c
		}
	}
	t.Skip("no interpreter with pyte, wcwidth and pillow installed; run make scripts-env first")
	return ""
}

// screenshotEnv returns the environment a render runs under. The renderer
// refuses to draw without a Meslo Nerd Font, but the row measurements these
// tests assert come from pyte/wcwidth, not from glyphs, so any monospace
// face measures the same cells: when no Meslo is installed the first fallback
// face the renderer itself found is pinned through TOKTOP_SCREENSHOT_FONT
// instead of failing a clean clone that has a perfectly good DejaVu Sans Mono
// on it. A machine with no monospace face at all skips, naming the fix,
// rather than failing on a font it was never told to install.
func screenshotEnv(t *testing.T, py string) []string {
	t.Helper()
	if os.Getenv("TOKTOP_SCREENSHOT_FONT") != "" {
		return os.Environ()
	}
	probe := `
import sys
sys.path.insert(0, sys.argv[1])
import screenshot as s
try:
    s.resolve_fonts()
    print("PRIMARY")
except SystemExit:
    fb = s.resolve_fallback_fonts()
    print("FB:" + fb[0] if fb else "NONE")
`
	// Stdout only: resolve_fonts prints its "no Meslo" notice to stderr
	// before raising SystemExit, which the probe catches. CombinedOutput
	// interleaves that notice ahead of the FB:/PRIMARY line, so TrimSpace
	// never equals PRIMARY and HasPrefix never matches FB: — every test
	// calling screenshotEnv then skips on a machine whose fallback font
	// would have run it, and the gate's pass covers no render.
	cmd := exec.Command(py, "-c", probe, filepath.Join(moduleRoot, "scripts"))
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Skipf("screenshot font probe failed (%v): %s%s; install a Meslo Nerd Font or set TOKTOP_SCREENSHOT_FONT", err, stdout.String(), stderr.String())
	}
	got := strings.TrimSpace(stdout.String())
	switch {
	case got == "PRIMARY":
		return os.Environ()
	case strings.HasPrefix(got, "FB:"):
		return append(os.Environ(), "TOKTOP_SCREENSHOT_FONT="+strings.TrimPrefix(got, "FB:"))
	default:
		t.Skip("no monospace font found for scripts/screenshot.py; install a Meslo Nerd Font or set TOKTOP_SCREENSHOT_FONT to a regular-weight .ttf")
		return nil
	}
}

// runScreenshot renders one capture through scripts/screenshot.py at scale 1
// and returns the "<out>: <w>x<h> from <cols>x<rows> cells" line it wrote.
func runScreenshot(t *testing.T, py string, env []string, capture, out string) string {
	t.Helper()
	script := filepath.Join(moduleRoot, "scripts", "screenshot.py")
	// The script and the paths come from this test and t.TempDir.
	cmd := exec.Command(py, script, capture, out, "1")
	cmd.Env = env
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("screenshot.py %s: %v\n%s", capture, err, got)
	}
	return string(got)
}

// A capture is a grid of terminal cells, so the renderer has to measure a row
// in cells rather than in characters. It measured len() of the decoded line,
// which counts a CJK ideograph, a Hangul syllable and a fullwidth form as one
// character where the terminal gives them two. The auto-detected column count
// came out a third short, pyte laid the row out at that width, and every cell
// past the cut was missing from the written image: a dashboard whose model ids
// are Japanese lost the right-hand third of itself out of the screenshot.
//
// Each class the terminal doubles is asserted, so a fix that special-cases CJK
// and not Hangul or Fullwidth fails, and Latin and the escape sequences are
// asserted as the baselines they are measured against.
func TestScreenshotMeasuresRowsInDisplayColumns(t *testing.T) {
	py := screenshotPython(t)
	env := screenshotEnv(t, py)
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		row  string
		cols int
	}{
		{"latin", "abcdefghijkl", 12},
		{"cjk", "日本語 model", 12},             // 3 ideographs at 2 cells, a space, 5 Latin
		{"hangul", "에이전트", 8},                // 4 Hangul syllables, East Asian Wide like CJK
		{"fullwidth", "ＡＢＣ", 6},              // Fullwidth Latin is the third Wide class
		{"emoji", "👩‍💻 ab", 5},               // 2 cells, the ZWJ between is none, then " ab"
		{"combining", "e\u0301 ab", 4},       // "e" plus a combining acute is one cell
		{"precomposed", "\u00e9 ab", 4},      // the same grapheme precomposed is also one
		{"escapes", "\x1b[31mabc\x1b[0m", 3}, // SGR runs are not cells
	} {
		t.Run(tc.name, func(t *testing.T) {
			capture := filepath.Join(dir, tc.name+".txt")
			if err := os.WriteFile(capture, []byte(tc.row+"\n"), 0o600); err != nil {
				t.Fatalf("write capture: %v", err)
			}
			out := filepath.Join(dir, tc.name+".png")
			line := runScreenshot(t, py, env, capture, out)
			want := "from " + strconv.Itoa(tc.cols) + "x1 cells"
			if !strings.Contains(line, want) {
				t.Errorf("row %q: %s, want %q", tc.row, strings.TrimSpace(line), want)
			}
			if _, err := os.Stat(out); err != nil {
				t.Errorf("image not written: %v", err)
			}
		})
	}
}

// An explicit column count is the caller's, so it has to survive the row
// measurement unchanged: the autodetect is the only path that measures, and a
// fix that measured unconditionally would crop a capture taken on a narrower
// terminal than its content needed.
func TestScreenshotHonorsAnExplicitColumnCount(t *testing.T) {
	py := screenshotPython(t)
	env := screenshotEnv(t, py)
	dir := t.TempDir()
	capture := filepath.Join(dir, "wide.txt")
	if err := os.WriteFile(capture, []byte("日本語 model\n"), 0o600); err != nil {
		t.Fatalf("write capture: %v", err)
	}
	out := filepath.Join(dir, "wide.png")
	script := filepath.Join(moduleRoot, "scripts", "screenshot.py")
	cmd := exec.Command(py, script, capture, out, "1", "40")
	cmd.Env = env
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("screenshot.py: %v\n%s", err, got)
	}
	if !strings.Contains(string(got), "from 40x1 cells") {
		t.Errorf("explicit cols 40: %s", strings.TrimSpace(string(got)))
	}
}

// The dashboard renders whatever an engine calls its model and whatever an
// agent calls itself, so the renderer draws names in any script. It drew every
// cell through one Latin Nerd Font, whose .notdef box came out for every
// character outside Latin: three different ideographs rendered as the same
// hollow rectangle, one per cell, and the screenshot then claimed to show a
// dashboard that shows the name.
//
// The renderer keeps a per-character face table and this asserts the table
// resolves, through the module the renderer itself uses, for CJK, Hangul,
// Cyrillic, Arabic and the box-drawing glyph the primary face already covers.
// A machine with none of the named CJK faces installed skips those
// characters rather than failing on what it cannot render at all; the
// generic Mono fallback below them can be present without carrying CJK,
// so presence alone is not coverage.
func TestScreenshotFallsBackPerCharacter(t *testing.T) {
	py := screenshotPython(t)
	env := screenshotEnv(t, py)
	probe := `
import sys
sys.path.insert(0, sys.argv[1])
import screenshot as s

regular, bold = s.resolve_fonts()
faces = [s.load_fonts(regular, bold, 16)[0]]
faces += s.load_fallback_fonts(s.resolve_fallback_fonts(), 16)
has_cjk = any("cjk" in p.lower() for p in s.resolve_fallback_fonts())
if len(faces) < 2 or not has_cjk:
    print("NOFALLBACK")
else:
    for ch in sys.argv[2]:
        print("yes" if any(s._covers(f, ch) for f in faces) else "no")
`
	for _, ch := range []string{"日", "語", "에", "Б", "ا", "ن", "文", "A", "│"} {
		cmd := exec.Command(py, "-c", probe, filepath.Join(moduleRoot, "scripts"), ch)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("coverage probe for %q: %v\n%s", ch, err, out)
		}
		got := string(out)
		if strings.Contains(got, "NOFALLBACK") {
			t.Skip("no fallback face installed; nothing outside the primary family can be drawn here")
		}
		if !strings.Contains(got, "yes") {
			t.Errorf("no face draws %q:\n%s", ch, got)
		}
	}
}
