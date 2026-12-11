//go:build linux

package sysmon

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/maci0/toktop/internal/core"
)

// FuzzScanTemps throws arbitrary file contents at scanTemps: the hwmon and
// thermal-zone walkers that read /sys on a host toktop may not own (a remote
// container root, a board-support package's sysfs). The chip name, sensor
// label and temperature bytes are firmware- and driver-written, and every
// label reaches a terminal while every MilliC reaches the strip's hottest
// sensor pick, so a hostile tree must not panic, plant a reading the files
// do not hold, mark a sensor a GPU it is not, exceed the sensor cap, lose
// the GPU-first hottest-first order, or hand back a label anything but the
// sanitized fold of the file it came from.
func FuzzScanTemps(f *testing.F) {
	for _, seed := range []string{
		"amdgpu\x00edge\x0067000\x00x86_pkg_temp\x0099000\n",
		"coretemp\x00Package id 0\x0052000\x00soc_thermal\x0045000\n",
		"nouveau\x00\x0031000\x00\x00\n",
		"amdgpu\x00junction\x0085000\x00gpu_thermal\x00120000\n",
		"\x001\x00-1\x00\x00-273150\x00",
		"999999999999999999999999999999\x00999999999999999999\x00not-a-number\x00\x001e999\x00",
		"cpu_thermal\x00\x00\x001\x00garbage\x00",
		"amdgpu\x00edge\x001\x0067000\n85000\x00\x00\n",
		"coretemp\x00\x1b]0;pwned\x07\x0052000\x00\x1b[2J\x00\x00",
		"amd\u212apu\x00edge\x0067000\x00\x00\x00",
		"amdgpu\x00hotspot\x00\xff\xfe\x0067000\x00x86_pkg_temp\x00\xff\x0067000\x00",
		"\x00\x00\x00\x00\x00",
		"a" + strings.Repeat("b", 5000) + "\x00" + strings.Repeat("g", 5000) + "\x00" + strings.Repeat("9", 5000) + "\x00\x00\x00",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed string) {
		var fields [5]string
		for i, part := range strings.SplitN(seed, "\x00", 5) {
			fields[i] = part
		}
		chipName, label, hwmonTemp, thermalType, thermalTemp := fields[0], fields[1], fields[2], fields[3], fields[4]

		root := t.TempDir()
		write := func(rel, content string) {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("hwmon/hwmon0/name", chipName)
		write("hwmon/hwmon0/temp1_input", hwmonTemp)
		write("hwmon/hwmon0/temp1_label", label)
		write("thermal/thermal_zone0/type", thermalType)
		write("thermal/thermal_zone0/temp", thermalTemp)

		temps := scanTemps(filepath.Join(root, "hwmon"), filepath.Join(root, "thermal"))

		// Which reading the tree holds, recomputed from the fuzzed bytes with
		// the stdlib parsers rather than readSensors: hwmon first, thermal
		// only when hwmon yields nothing (the fallback scanTemps promises).
		hwMilli, hwErr := strconv.Atoi(strings.TrimSpace(hwmonTemp))
		hwOK := false
		if hwErr == nil {
			hwMilli, hwOK = core.SatMilliC(hwMilli)
		}
		thMilli, thErr := strconv.Atoi(strings.TrimSpace(thermalTemp))
		thOK := false
		if thErr == nil {
			thMilli, thOK = core.SatMilliC(thMilli)
		}
		var wantLabel string
		var wantGPU bool
		var wantMilli int
		var want int
		switch {
		case hwOK:
			want, wantMilli = 1, hwMilli
			rawLabel := chipName
			if len(label) > 0 {
				rawLabel = label
			}
			wantLabel = sensorLabel(rawLabel)
			wantGPU = core.ContainsAny(sensorLabel(chipName), gpuChips...) ||
				core.ContainsAny(wantLabel, "gpu", "junction", "hotspot", "edge")
		case thOK:
			want, wantMilli = 1, thMilli
			wantLabel = sensorLabel(thermalType)
			wantGPU = core.ContainsAny(wantLabel, "gpu")
		}
		if len(temps) != want {
			t.Fatalf("scanTemps over chip=%q label=%q hwmon=%q thermal=%q/%q = %d readings %+v, want %d",
				chipName, label, hwmonTemp, thermalType, thermalTemp, len(temps), temps, want)
		}
		if want == 1 {
			got := temps[0]
			if got.Label != wantLabel || got.MilliC != wantMilli || got.IsGPU != wantGPU {
				t.Fatalf("reading = %+v, want label %q at %d milliC gpu %v (chip=%q label=%q hwmon=%q thermal=%q/%q)",
					got, wantLabel, wantMilli, wantGPU, chipName, label, hwmonTemp, thermalType, thermalTemp)
			}
		}

		// The shape every reading must keep whatever the files held: inside
		// the cap, GPU-first and hottest-first within each group, and a label
		// that is valid UTF-8 and a fixed point of its own fold.
		if len(temps) > maxTempSensors {
			t.Fatalf("scanTemps returned %d readings, cap %d", len(temps), maxTempSensors)
		}
		for i, r := range temps {
			if !utf8.ValidString(r.Label) {
				t.Fatalf("reading %d label %q is not valid UTF-8", i, r.Label)
			}
			if again := sensorLabel(r.Label); again != r.Label {
				t.Fatalf("reading %d label %q refolds to %q", i, r.Label, again)
			}
			for j := 0; j < len(r.Label); j++ {
				c := r.Label[j]
				if (c < 0x20 && c != '\n' && c != '\t') || c == 0x7f {
					t.Fatalf("reading %d label %q holds a control byte %#x", i, r.Label, c)
				}
			}
			if i > 0 {
				prev := temps[i-1]
				if prev.IsGPU != r.IsGPU {
					if r.IsGPU && !prev.IsGPU {
						t.Fatalf("GPU reading %d follows a non-GPU one: %+v", i, temps)
					}
				} else if r.MilliC > prev.MilliC {
					t.Fatalf("readings %d/%d out of hottest-first order: %+v", i-1, i, temps)
				}
			}
		}

		// A second sweep reads the same files back through the layout cache:
		// the readings must not change without the tree changing.
		if again := scanTemps(filepath.Join(root, "hwmon"), filepath.Join(root, "thermal")); fmt.Sprint(again) != fmt.Sprint(temps) {
			t.Fatalf("scanTemps is not deterministic: %+v then %+v", temps, again)
		}

		// The fold is ASCII: a chip spelled with U+212A (KELVIN SIGN) where
		// an "k" belongs must not satisfy an ASCII needle the kernel never
		// wrote, or a sensor is marked a GPU by a lookalike rune. Checked on
		// the same fuzzed bytes so the spoof rides whatever the fuzzer found.
		if spoofed := sensorLabel("amd\u212apu"); spoofed == "amdgpu" || core.ContainsAny(spoofed, gpuChips...) {
			t.Fatalf("sensorLabel folded a Kelvin-spoofed amdgpu to %q", spoofed)
		}
		if spoofed, ok := parseMilliC([]byte(seed)); ok {
			v, err := strconv.Atoi(strings.TrimSpace(seed))
			want, wantOK := core.SatMilliC(v)
			if err != nil || !wantOK || want != spoofed {
				t.Fatalf("parseMilliC(%q) = %d,%v, want %d,%v (atoi err %v)", seed, spoofed, ok, want, wantOK, err)
			}
		}
	})
}
