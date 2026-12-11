//go:build linux

package gpu

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzScanAmdSysfs drives the amdgpu sysfs walker with a synthetic tree
// built from fuzzed file contents. The tree stands in for /sys/class/drm on
// a host the operator does not control (a remote host's vitals sweep reads
// the same shape): a hostile or corrupted sysfs must not plant negative
// or non-finite sensor readings, huge VRAM counters, or a device with a
// vendor other than the one this walker reports.
func FuzzScanAmdSysfs(f *testing.F) {
	for _, seed := range []string{
		"4096\x0017187986912\x0073\x0058000\x00150000000\x00AMD Radeon PRO W7900\n",
		"0\n0\n0\n0\n0\n\n",
		"-1\n-2\n-3\n-4\n-5\nx\n",
		"99999999999999999999\n18446744073709551615\ninf\nnan\n1e309\nN/A\n",
		"[N/A]\n[Not Supported]\n250\n-273150\n1e300\n",
		"1024\n2048\nnan\n58000\nnan\n",
		"1024\x002048\x0073\x00-5000\x00150000000\x00AMD Radeon\n",
		"",
		"garbage",
		"  12  \n\t34\t\n 73 %\n+58000\n250000000\n  A  B  \n",
		"1e20\n2.5e2\n1e-3\n0x10\n0b101\n\x00\xff\xfe\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed string) {
		// Six NUL-separated fields: vram used, vram total, busy percent,
		// temp milliC, power microwatts, product name. Split on NUL so a
		// newline inside a field reaches the parsers as part of the value.
		fields := splitNULFields(seed)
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
		write("card0/device/mem_info_vram_used", fields[0])
		write("card0/device/mem_info_vram_total", fields[1])
		write("card0/device/gpu_busy_percent", fields[2])
		write("card0/device/hwmon/hwmon0/temp1_input", fields[3])
		write("card0/device/hwmon/hwmon0/power1_average", fields[4])
		write("card0/device/product_name", fields[5])
		// A second card with implausible index spelling must not yield a
		// negative or absurd device index.
		write("card99999999999999999999/device/mem_info_vram_used", fields[0])
		write("card-3/device/mem_info_vram_used", fields[0])

		devs := scanAmdSysfs(root)
		for i, d := range devs {
			if d.Vendor != "amd" {
				t.Fatalf("dev %d vendor = %q, want amd", i, d.Vendor)
			}
			if d.Index < 0 {
				t.Fatalf("dev %d index = %d, want >= 0", i, d.Index)
			}
			if d.UtilPct < 0 || d.UtilPct > 100 || math.IsNaN(d.UtilPct) || math.IsInf(d.UtilPct, 0) {
				t.Fatalf("dev %d util = %v, want finite in 0..100", i, d.UtilPct)
			}
			if d.PowerW < 0 || math.IsNaN(d.PowerW) || math.IsInf(d.PowerW, 0) {
				t.Fatalf("dev %d power = %v, want finite >= 0", i, d.PowerW)
			}
			if d.MilliC < 0 {
				t.Fatalf("dev %d milliC = %d, want >= 0", i, d.MilliC)
			}
			if strings.ContainsAny(d.Name, "\n\r\t\x00") || !utf8.ValidString(d.Name) {
				t.Fatalf("dev %d name = %q, want single-line valid UTF-8", i, d.Name)
			}
		}
		again := scanAmdSysfs(root)
		if len(again) != len(devs) {
			t.Fatalf("scanAmdSysfs not deterministic: %d vs %d devices", len(devs), len(again))
		}
		for i := range devs {
			if again[i] != devs[i] {
				t.Fatalf("scanAmdSysfs not deterministic at %d: %+v vs %+v", i, devs[i], again[i])
			}
		}
	})
}

func splitNULFields(s string) [6]string {
	var out [6]string
	for i, part := range strings.Split(s, "\x00") {
		if i >= 6 {
			break
		}
		out[i] = part
	}
	return out
}
