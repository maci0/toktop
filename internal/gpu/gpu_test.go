package gpu

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

const nvidiaCSV = `0, NVIDIA GeForce RTX 4090, 65, 12345, 24564, 98, 350.51, 550.54.14
1, NVIDIA A100-SXM4-80GB, 71, 64000, 81920, 42, 275.00, [N/A]
2, Some, Name With Commas, 55, 100, 200, [N/A], [N/A], [N/A]
`

func TestParseNvidiaSMI(t *testing.T) {
	devs := ParseNvidiaSMI([]byte(nvidiaCSV))
	if len(devs) != 3 {
		t.Fatalf("devices = %d", len(devs))
	}
	d := devs[0]
	if d.Index != 0 || d.Name != "NVIDIA GeForce RTX 4090" || d.MilliC != 65000 {
		t.Errorf("dev0 = %+v", d)
	}
	if want := uint64(12345) << 20; d.MemUsed != want {
		t.Errorf("memused = %d want %d", d.MemUsed, want)
	}
	if d.UtilPct != 98 || d.PowerW != 350.51 {
		t.Errorf("util/power = %v/%v", d.UtilPct, d.PowerW)
	}
	if d.Driver != "550.54.14" {
		t.Errorf("extended fields: %+v", d)
	}
	if devs[1].Driver != "" { // "[N/A]" degrades to empty
		t.Errorf("driver N/A handling: %+v", devs[1])
	}
	if devs[2].Name != "Some, Name With Commas" || devs[2].PowerW != 0 ||
		devs[2].UtilPct != 0 || devs[2].Driver != "" {
		t.Errorf("comma-name / N/A handling: %+v", devs[2])
	}
}

// RocmArgs is consumed twice: the local sampler passes it to the resolved
// rocm-smi path and the remote stats script splices it into a shell string.
// Pinning the exact list keeps the two from drifting: an edited, dropped or
// reordered flag is a silent zero-reading (no parse error), and the returned
// slice must be a fresh copy so a caller cannot reorder it for the next one.
func TestRocmArgsIsThePinnedList(t *testing.T) {
	want := []string{"--showtemp", "--showusemem", "--showmeminfo", "vram", "--showuse", "--json"}
	got := RocmArgs()
	if len(got) != len(want) {
		t.Fatalf("RocmArgs() = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("RocmArgs()[%d] = %q, want %q; full list %q", i, got[i], want[i], got)
		}
	}
	got[0] = "MUTATED"
	if again := RocmArgs(); again[0] == "MUTATED" {
		t.Errorf("RocmArgs() returned a shared slice: mutating one result changed the next (%q)", again)
	}
}

const rocmJSON = `{
  "card0": {
    "Temperature (Sensor edge) (C)": "52.0",
    "Temperature (Sensor junction) (C)": ["61.0"],
    "VRAM Total Used Memory (B)": "17179869184",
    "VRAM Total Memory (B)": "68719476736",
    "GPU use (%)": "87"
  }
}`

func TestParseRocmSMI(t *testing.T) {
	devs := ParseRocmSMI([]byte(rocmJSON))
	if len(devs) != 1 {
		t.Fatalf("devices = %d", len(devs))
	}
	d := devs[0]
	if d.Vendor != "amd" || d.Index != 0 {
		t.Errorf("identity: %+v", d)
	}
	if d.MilliC != 52000 { // edge preferred over junction
		t.Errorf("temp = %d", d.MilliC)
	}
	if d.MemUsed != 16<<30 || d.MemTotal != 64<<30 {
		t.Errorf("vram = %d/%d", d.MemUsed, d.MemTotal)
	}
	if d.UtilPct != 87 {
		t.Errorf("util = %v", d.UtilPct)
	}
}

const xpuDiscoveryJSON = `{"devices":[{"device_id":0,"device_name":"Intel(R) Arc(TM) A770"},{"device_id":1,"device_name":"Intel(R) Data Center GPU Max"}]}`

const xpuMetricsJSON = `{"device_id":"0","metrics":{
		"gpu_utilization":{"values":[63.5]},
		"gpu_temperature":{"values":[58]},
		"memory_used":{"values":[1024]},
		"gpu_power":{"values":[180.5]}
	}}`

const xpuDiscoveryBare = `[{"device_id":3,"device_name":"iGPU"}]`

func TestParseXpuDiscoveryAndMetrics(t *testing.T) {
	order := parseXpuDiscovery([]byte(xpuDiscoveryJSON))
	if len(order) != 2 || order[1].Name != "Intel(R) Data Center GPU Max" {
		t.Fatalf("discovery parse: %+v", order)
	}
	dev, ok := parseXpuMetrics([]byte(xpuMetricsJSON), 0)
	if !ok {
		t.Fatal("metrics parse failed")
	}
	if dev.MilliC != 58000 || dev.UtilPct != 63.5 || dev.MemUsed != 1024 || dev.PowerW != 180.5 {
		t.Errorf("metrics: %+v", dev)
	}

	order = parseXpuDiscovery([]byte(xpuDiscoveryBare))
	if len(order) != 1 || order[0].ID != 3 {
		t.Errorf("bare array discovery: %+v", order)
	}
}

// Two temperature keys must pick the same winner every time: last write on
// sorted keys, matching ParseRocmSMI's stable visit order.
func TestParseXpuMetricsOverlappingSensorsAreStable(t *testing.T) {
	const body = `{"metrics":{
		"gpu_temperature_1":{"values":[90]},
		"gpu_temperature":{"values":[58]}
	}}`
	dev, ok := parseXpuMetrics([]byte(body), 0)
	if !ok {
		t.Fatal("metrics parse failed")
	}
	if dev.MilliC != 90000 {
		t.Errorf("temp = %d, want 90000 (last sorted temperature key)", dev.MilliC)
	}
	dev2, ok2 := parseXpuMetrics([]byte(body), 0)
	if !ok2 || dev2 != dev {
		t.Fatal("parseXpuMetrics is not deterministic")
	}
}

func TestFlexF(t *testing.T) {
	cases := map[string]float64{
		"[N/A]": 0, "[Not Supported]": 0, "42.5": 42.5, "-1": 0, " 12 ": 12,
		"NaN": 0, "nan": 0, "inf": 0, "+Inf": 0, "-Inf": 0, "Infinity": 0,
	}
	for in, want := range cases {
		if got := flexF(in); got != want {
			t.Errorf("flexF(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestFlexAnyRejectsNonFinite(t *testing.T) {
	if got := flexAny(math.Inf(1)); got != 0 {
		t.Errorf("flexAny(+Inf) = %v, want 0", got)
	}
	if got := flexAny(math.NaN()); got != 0 {
		t.Errorf("flexAny(NaN) = %v, want 0", got)
	}
	if got := flexAny(-3.0); got != 0 {
		t.Errorf("flexAny(-3) = %v, want 0", got)
	}
	if got := flexAny(87.0); got != 87 {
		t.Errorf("flexAny(87) = %v, want 87", got)
	}
}

func TestMibBytesFractional(t *testing.T) {
	if got := mibBytes(1.5); got != 1572864 {
		t.Errorf("mibBytes(1.5) = %d, want 1572864", got)
	}
	if got := mibBytes(0.5); got != 524288 {
		t.Errorf("mibBytes(0.5) = %d, want 524288", got)
	}
	if got := mibBytes(0); got != 0 {
		t.Errorf("mibBytes(0) = %d, want 0", got)
	}
	if got := mibBytes(math.NaN()); got != 0 {
		t.Errorf("mibBytes(NaN) = %d, want 0", got)
	}
}

func TestParseNvidiaSMIInfUtilIsZero(t *testing.T) {
	devs := ParseNvidiaSMI([]byte("0, GPU, 55, 100, 200, inf, inf, 550.54.14\n"))
	if len(devs) != 1 {
		t.Fatalf("devices = %d", len(devs))
	}
	if devs[0].UtilPct != 0 || devs[0].PowerW != 0 {
		t.Errorf("inf util/power leaked: %+v", devs[0])
	}
	if devs[0].MilliC != 55000 {
		t.Errorf("sane temp disturbed: %+v", devs[0])
	}
}

// Vendor output is untrusted: a broken CLI or JSON feed may report any
// finite magnitude, and the float->int conversion behind MilliC/MemUsed is
// implementation-defined past the type's range (on amd64 a huge temp
// renders as a huge negative number). Absurd magnitudes must saturate.
// A values wrapper nested past flattenMaxDepth is junk, not a hang or a
// stack blow-up: the parser must stop and report no reading.
func TestFlattenBoundsDeepValuesWrappers(t *testing.T) {
	inner := `"87"`
	wrapped := inner
	for range 32 {
		wrapped = `{"values":[` + wrapped + `]}`
	}
	devs := ParseRocmSMI([]byte(`{"card0":{"GPU use (%)":` + wrapped + `}}`))
	if len(devs) != 1 {
		t.Fatalf("devices = %d", len(devs))
	}
	if devs[0].UtilPct != 0 {
		t.Fatalf("deeply nested values wrapper parsed as %v; want 0", devs[0].UtilPct)
	}
}

func TestSaturatesAbsurdVendorNumbers(t *testing.T) {
	devs := ParseNvidiaSMI([]byte("0, GPU, 1e300, 24564, 81920, 50, 300, 550.54.14\n" +
		"1, GPU2, 55, 1e300, 81920, 50, 300, 550.54.14\n"))
	if len(devs) != 2 {
		t.Fatalf("devices = %d", len(devs))
	}
	if devs[0].MilliC != 0 {
		t.Errorf("MilliC = %d, want 0: an absurd temp is no reading, not a saturated crit band", devs[0].MilliC)
	}
	if devs[0].MemTotal != 81920<<20 || devs[0].UtilPct != 50 || devs[0].PowerW != 300 {
		t.Errorf("sane columns disturbed: %+v", devs[0])
	}
	if devs[1].MemUsed != math.MaxUint64 {
		t.Errorf("MemUsed = %d, want saturation", devs[1].MemUsed)
	}
}

// A vendor temp of 59.9 arrives as 59899.999... milli-degrees in binary;
// truncating stored 59899, below the warn band the "60°" display implied.
// Utilisation past 100 is not a percentage the readout can name.
func TestVendorTempRoundsAndUtilClamps(t *testing.T) {
	devs := ParseNvidiaSMI([]byte("0, GPU, 59.9, 1024, 81920, 250, 300, 550.54.14\n"))
	if len(devs) != 1 {
		t.Fatalf("devices = %d", len(devs))
	}
	if devs[0].MilliC != 59900 {
		t.Errorf("MilliC = %d, want 59900 (rounded, not truncated)", devs[0].MilliC)
	}
	if devs[0].UtilPct != 100 {
		t.Errorf("UtilPct = %v, want clamped to 100", devs[0].UtilPct)
	}
	rocm := ParseRocmSMI([]byte(`{"card0":{"Temperature (Edge)":"59.9","GPU use (%)":"250"}}`))
	if len(rocm) != 1 {
		t.Fatalf("rocm devices = %d", len(rocm))
	}
	if rocm[0].MilliC != 59900 || rocm[0].UtilPct != 100 {
		t.Errorf("rocm = %+v, want MilliC 59900 and UtilPct clamped to 100", rocm[0])
	}
}

// vendorOrder is a package literal, so sorting its own keys and comparing the
// result to a copy of those keys proves nothing. TestSampleOrdersVendorsAndIndices
// drives Sample and pins the order the dashboard actually draws. What is left
// to pin here is the table itself: every vendor the dashboard knows is ranked,
// no vendor is ranked twice, and the ranks say which order those panels take.
//
// The list is spelled with the core constants rather than literals, so a vendor
// the orderer ranks and a vendor a parser emits cannot be two spellings of one
// decision.
func TestVendorOrdering(t *testing.T) {
	want := []string{core.VendorNvidia, core.VendorAMD, core.VendorIntel, core.VendorApple}
	if len(vendorOrder) != len(want) {
		t.Fatalf("vendorOrder ranks %d vendors, want %d: %v", len(vendorOrder), len(want), vendorOrder)
	}
	seen := make(map[int]string, len(want))
	for i, v := range want {
		rank, ok := vendorOrder[v]
		if !ok {
			t.Fatalf("vendorOrder has no rank for %q", v)
		}
		if prev, dup := seen[rank]; dup {
			t.Fatalf("vendors %q and %q share rank %d", prev, v, rank)
		}
		seen[rank] = v
		if rank != i {
			t.Fatalf("vendorOrder[%q] = %d, want %d: the dashboard draws panels in rank order", v, rank, i)
		}
	}
	// A vendor outside the table ranks after every known one, never at the
	// zero the bare map lookup would give it ahead of AMD.
	for _, v := range []string{"", "unknown"} {
		if got := vendorRank(v); got != len(vendorOrder) {
			t.Errorf("vendorRank(%q) = %d, want %d (after every known vendor)", v, got, len(vendorOrder))
		}
	}
}

func TestLookupRetriesExpiredMisses(t *testing.T) {
	name := "toktop-missing-gpu-tool"
	// lookup absolutizes, so the fake must be absolute on every OS.
	later := filepath.Join(t.TempDir(), name)
	tools.Delete(name)
	orig := lookPath
	t.Cleanup(func() {
		lookPath = orig
		tools.Delete(name)
	})

	var n int
	lookPath = func(string) (string, error) {
		n++
		if n == 1 {
			return "", exec.ErrNotFound
		}
		return later, nil
	}

	if _, ok := lookup(name); ok {
		t.Fatal("first lookup of a missing tool must miss")
	}
	if _, ok := lookup(name); ok {
		t.Fatal("a fresh miss must still be served from cache")
	}
	if n != 1 {
		t.Fatalf("LookPath called %d times before expiry, want 1", n)
	}

	v, ok := tools.Load(name)
	if !ok {
		t.Fatal("miss was not stored")
	}
	v.(*toolInfo).at = time.Now().Add(-toolRetry - time.Second)

	path, ok := lookup(name)
	if !ok || path != later {
		t.Fatalf("expired miss = %q, %v; want the tool that appeared later", path, ok)
	}
	if n != 2 {
		t.Fatalf("LookPath called %d times, want 2 (retry after expiry)", n)
	}

	path, ok = lookup(name)
	if !ok || path != later || n != 2 {
		t.Fatalf("hit was re-probed: path=%q ok=%v calls=%d", path, ok, n)
	}
}

// A driver or container reinstall can move or remove a vendor CLI. A hit
// cached for the process lifetime would keep executing the stale path and
// leave the GPU row empty for the rest of the session, so the lookup is
// re-resolved once the hit window passes.
func TestLookupRetriesExpiredHit(t *testing.T) {
	name := "toktop-moving-gpu-tool"
	// lookup absolutizes, so the fakes must be absolute on every OS.
	older, newer := filepath.Join(t.TempDir(), "old", name), filepath.Join(t.TempDir(), "new", name)
	tools.Delete(name)
	orig := lookPath
	t.Cleanup(func() {
		lookPath = orig
		tools.Delete(name)
	})

	var n int
	lookPath = func(string) (string, error) {
		n++
		if n == 1 {
			return older, nil
		}
		return newer, nil
	}

	if path, ok := lookup(name); !ok || path != older {
		t.Fatalf("first lookup = %q, %v; want the original path", path, ok)
	}
	if path, ok := lookup(name); !ok || path != older || n != 1 {
		t.Fatalf("hit inside the window = %q, %v; calls=%d", path, ok, n)
	}

	v, ok := tools.Load(name)
	if !ok {
		t.Fatal("hit was not stored")
	}
	v.(*toolInfo).at = time.Now().Add(-toolHitTTL - time.Second)

	path, ok := lookup(name)
	if !ok || path != newer {
		t.Fatalf("expired hit = %q, %v; want the relocated tool", path, ok)
	}
	if n != 2 {
		t.Fatalf("LookPath called %d times, want 2 (re-resolve after expiry)", n)
	}
}

// A LookPath hit in the working directory (exec.ErrDot, returned alongside
// the relative path) is a plant, not the vendor CLI: caching it would run
// ./nvidia-smi from whatever directory toktop was launched in. A hit
// elsewhere is absolutized before caching so exec cannot re-resolve a bare
// name in a later cwd.
func TestLookupRefusesCwdHitAndAbsolutizes(t *testing.T) {
	name := "toktop-cwd-gpu-tool"
	tools.Delete(name)
	orig := lookPath
	t.Cleanup(func() {
		lookPath = orig
		tools.Delete(name)
	})

	lookPath = func(string) (string, error) {
		return "./" + name, exec.ErrDot
	}
	if path, ok := lookup(name); ok || path != "" {
		t.Fatalf("cwd hit = %q, %v; want a miss", path, ok)
	}

	rel := filepath.Join("relbin", name)
	lookPath = func(string) (string, error) { return rel, nil }
	v, _ := tools.Load(name)
	v.(*toolInfo).at = time.Now().Add(-toolRetry - time.Second)
	path, ok := lookup(name)
	want, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || path != want || !filepath.IsAbs(path) {
		t.Fatalf("relative hit = %q, %v; want absolutized %q", path, ok, want)
	}
}

// Sample on the host running the test. The ordering property is asserted
// against a known device set in TestSampleOrdersVendorsAndIndices, which
// needs no real accelerator; a CI runner has none, so the loop below proves
// nothing there and is kept for a host that has one. What holds everywhere
// is that every device names a vendor Sample knows how to order and label:
// an unknown key sorts as zero and renders as nothing.
func TestSample(t *testing.T) {
	ctx := t.Context()
	devs := Sample(ctx)
	for i := 1; i < len(devs); i++ {
		prev, cur := devs[i-1], devs[i]
		if vendorOrder[prev.Vendor] > vendorOrder[cur.Vendor] {
			t.Errorf("devices not sorted by vendorOrder: %s > %s", prev.Vendor, cur.Vendor)
		} else if vendorOrder[prev.Vendor] == vendorOrder[cur.Vendor] && prev.Index > cur.Index {
			t.Errorf("devices not sorted by index for vendor %s: %d > %d", prev.Vendor, prev.Index, cur.Index)
		}
	}
	for _, d := range devs {
		if _, ok := vendorOrder[d.Vendor]; !ok {
			t.Errorf("device %d reports vendor %q, which Sample has no order for", d.Index, d.Vendor)
		}
	}
}

// requireFakeCLIs skips where a fake vendor CLI cannot be started at all: the
// POSIX spelling is a shell script, so a host without sh cannot run one.
// Windows has sh on PATH (Git for Windows) but cannot execute a shebang
// script, so the fake there is a batch file and needs nothing extra.
func requireFakeCLIs(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("sh"); err != nil {
			t.Skip("sh unavailable")
		}
	}
}

// fakeTool writes a fake vendor CLI returning the path to run. A vendor CLI is
// a process, so the fake has to be one: a shell script with a shebang where
// the kernel reads one, and a batch file on Windows, where CreateProcess needs
// an image and a shebang script is not one. Each test spells its body for both.
func fakeTool(t *testing.T, dir, name, shBody, cmdBody string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, name+".cmd")
		if err := os.WriteFile(p, []byte("@echo off\r\n"+cmdBody), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+shBody), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// shCat is the shell body that prints doc verbatim.
func shCat(doc string) string {
	return "cat <<'OUT'\n" + strings.TrimRight(doc, "\n") + "\nOUT\n"
}

// cmdType writes doc to a side file and returns the batch body that prints it
// with `type`. Text passed through echo does not survive cmd: a lone percent is
// variable syntax and is dropped ("GPU use (%)" reached the parser as
// "GPU use ()"), and &, |, < and > end the command. A document that has to
// reach the parser byte for byte is typed from a file instead.
func cmdType(t *testing.T, dir, stem, doc string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, stem+".out"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	return "type \"%~dp0" + stem + ".out\"\r\n"
}

// A caller that cancels (the UI tearing down, the sysmon budget spent) must
// not pay runTimeout per vendor, and must not report a device the canceled
// sample never got to read. The fake CLI is present on PATH, so a Sample that
// ignored the cancellation would block for the full timeout and leave the
// marker behind.
func TestSampleCanceledContextSkipsVendorCLIs(t *testing.T) {
	requireFakeCLIs(t)
	dir := t.TempDir()
	marker := filepath.Join(dir, "cli-ran")
	fake := fakeTool(t, dir, "toktop-fake-smi",
		"touch "+marker+"\n"+nvidiaCSV,
		"type nul > \""+marker+"\"\r\n"+cmdType(t, dir, "nvidia-csv", nvidiaCSV))
	stubTools(t, func(string) (string, error) { return fake, nil })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	devs := Sample(ctx)
	if elapsed := time.Since(start); elapsed >= runTimeout {
		t.Errorf("canceled Sample took %s: it waited out the %s vendor timeout", elapsed, runTimeout)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("canceled Sample still spawned a vendor CLI")
	}
	for _, d := range devs {
		if strings.Contains(d.Name, "RTX") {
			t.Errorf("canceled Sample reported a device the canceled CLI never returned: %+v", d)
		}
	}
}

// The same stub with a live context must produce the device, so the
// cancellation assertions above cannot pass by the fake CLI simply never
// being reached.
func TestSampleReadsVendorCLIOutput(t *testing.T) {
	requireFakeCLIs(t)
	dir := t.TempDir()
	fake := fakeTool(t, dir, "toktop-fake-smi", shCat(nvidiaCSV), cmdType(t, dir, "nvidia-csv", nvidiaCSV))
	stubTools(t, func(string) (string, error) { return fake, nil })

	var nvidia []core.GPUDevice
	for _, d := range Sample(t.Context()) {
		if d.Vendor == "nvidia" {
			nvidia = append(nvidia, d)
		}
	}
	if len(nvidia) != 3 {
		t.Fatalf("nvidia devices = %d, want the 3 rows the fake CLI printed: %+v", len(nvidia), nvidia)
	}
	if nvidia[0].Name != "NVIDIA GeForce RTX 4090" || nvidia[2].Name != "Some, Name With Commas" {
		t.Errorf("nvidia devices = %+v, want the printed rows in order", nvidia)
	}
}

// Sample merges three vendors sampled concurrently, so the merge order is not
// the order the CLIs finished in. The host supplies whatever GPUs it has,
// which on a build machine is none: this pins the sort against a known
// three-vendor set so the ordering is checked on every machine.
func TestSampleOrdersVendorsAndIndices(t *testing.T) {
	requireFakeCLIs(t)
	dir := t.TempDir()
	// xpu-smi is called twice, once per subcommand; the discovery listing and
	// the per-device metrics are different documents, and the fake picks one by
	// the argument it was handed, which is argv on POSIX and %1 in a batch file.
	nvidiaOrder := "1, Fake NVIDIA B, 65, 1, 2, 98, 350, 550.0\n" +
		"0, Fake NVIDIA A, 65, 1, 2, 98, 350, 550.0\n"
	xpuSh := "case \"$1\" in\ndiscovery) " + shCat(xpuFakeDiscovery) + ";;\n*) " + shCat(xpuFakeMetrics) + ";;\nesac\n"
	xpuCmd := "if \"%~1\"==\"discovery\" goto discovery\r\n" + cmdType(t, dir, "xpu-metrics", xpuFakeMetrics) +
		"exit /b 0\r\n:discovery\r\n" + cmdType(t, dir, "xpu-discovery", xpuFakeDiscovery)
	// Intel's indices sort ahead of nvidia's on purpose: only the vendor rank
	// may decide the order, and a plain index sort would get it wrong.
	paths := map[string]string{
		"nvidia-smi": fakeTool(t, dir, "nvidia-smi", shCat(nvidiaOrder), cmdType(t, dir, "nvidia-order", nvidiaOrder)),
		"rocm-smi":   fakeTool(t, dir, "rocm-smi", shCat(rocmFakeJSON), cmdType(t, dir, "rocm-json", rocmFakeJSON)),
		"xpu-smi":    fakeTool(t, dir, "xpu-smi", xpuSh, xpuCmd),
	}
	stubTools(t, func(name string) (string, error) {
		p, ok := paths[name]
		if !ok {
			return "", exec.ErrNotFound
		}
		return p, nil
	})

	// The host's own /sys/class/drm cards come back too, and this machine may
	// have any number of them, so pick out the fakes by what only they carry.
	var got []string
	for _, d := range Sample(t.Context()) {
		switch {
		case strings.HasPrefix(d.Name, "Fake NVIDIA"):
			got = append(got, "nvidia/"+d.Name)
		case d.Vendor == "amd" && d.MemUsed == rocmFakeUsed:
			got = append(got, fmt.Sprintf("amd/card%d", d.Index))
		case strings.HasPrefix(d.Name, "Fake Intel"):
			got = append(got, fmt.Sprintf("intel/%d", d.Index))
		}
	}
	want := []string{"nvidia/Fake NVIDIA A", "nvidia/Fake NVIDIA B", "amd/card0", "amd/card1",
		"intel/0", "intel/1"}
	if !slices.Equal(got, want) {
		t.Fatalf("vendor/index order = %v, want %v", got, want)
	}
}

const rocmFakeUsed = 17179869184

const xpuFakeMetrics = `{"device_id":"0","metrics":{
	"gpu_utilization":{"values":[63.5]},
	"gpu_temperature":{"values":[58]},
	"memory_used":{"values":[1024]},
	"gpu_power":{"values":[180.5]}}}`

const rocmFakeJSON = `{"card0":{"Temperature (Sensor edge) (C)":"52.0",
	"VRAM Total Used Memory (B)":"17179869184","VRAM Total Memory (B)":"68719486736","GPU use (%)":"87"},
	"card1":{"Temperature (Sensor edge) (C)":"52.0",
	"VRAM Total Used Memory (B)":"17179869184","VRAM Total Memory (B)":"34359738368","GPU use (%)":"87"}}`

const xpuFakeDiscovery = `{"devices":[
	{"device_id":1,"device_name":"Fake Intel B"},
	{"device_id":0,"device_name":"Fake Intel A"}]}`

// stubTools points every vendor CLI lookup at fn and clears the process-wide
// tool cache, which otherwise keeps a hit (or an unexpired miss) for the
// rest of the test binary's life.
func stubTools(t *testing.T, fn func(string) (string, error)) {
	t.Helper()
	const names = "nvidia-smi\000rocm-smi\000xpu-smi"
	orig := lookPath
	clear := func() {
		for _, n := range strings.Split(names, "\x00") {
			tools.Delete(n)
		}
	}
	clear()
	lookPath = fn
	t.Cleanup(func() { lookPath = orig; clear() })
}

// A GPU name is one cell of the system panel, and the panel measures a cell
// with lipgloss.Width before splitting the rendered row on newlines, so a
// name carrying one does not stay inside its cell. Two of the four name
// sources are JSON and can hold an escaped newline, and SanitizeText keeps
// newlines on purpose, so the fold belongs where the name enters the program.
func TestParseXpuDiscoveryFoldsANewlineOutOfTheName(t *testing.T) {
	const body = `[{"device_id":0,"device_name":"Intel\u00ae Arc\u2122\nup 9/9 engines"}]`
	order := parseXpuDiscovery([]byte(body))
	if len(order) != 1 {
		t.Fatalf("parseXpuDiscovery = %+v, want one device", order)
	}
	got := order[0].Name
	if strings.ContainsAny(got, "\n\t") {
		t.Errorf("name = %q, want no newline or tab left in the cell", got)
	}
	if want := "Intel® Arc™ up 9/9 engines"; got != want {
		t.Errorf("name = %q, want %q", got, want)
	}
}

func TestCappedOutputStopsAtMax(t *testing.T) {
	c := core.NewCappedWriter(maxToolOutput)
	chunk := bytes.Repeat([]byte("x"), 64<<10)
	stopped := false
	for range maxToolOutput/len(chunk) + 1 {
		if _, err := c.Write(chunk); err != nil {
			stopped = true
			break
		}
	}
	if !stopped {
		t.Fatal("write past the cap was accepted")
	}
	if len(c.Bytes()) > maxToolOutput {
		t.Fatalf("buffered %d bytes, cap is %d", len(c.Bytes()), maxToolOutput)
	}
}

func TestCappedOutputHoldsUnderCap(t *testing.T) {
	c := core.NewCappedWriter(maxToolOutput)
	want := []byte(`{"SPDisplaysDataType":[]}`)
	if _, err := c.Write(want); err != nil {
		t.Fatalf("write under cap: %v", err)
	}
	if !bytes.Equal(c.Bytes(), want) {
		t.Fatalf("buffer = %q, want %q", c.Bytes(), want)
	}
}

func TestParseNvidiaSMISaturatesAbsurdPower(t *testing.T) {
	devs := ParseNvidiaSMI([]byte("0, GPU, 55, 100, 200, 50, 1e300, 550.54.14\n"))
	if len(devs) != 1 {
		t.Fatalf("devices = %d", len(devs))
	}
	if devs[0].PowerW != core.MaxSanePowerW {
		t.Errorf("PowerW = %v, want saturated at %v", devs[0].PowerW, float64(core.MaxSanePowerW))
	}
}

// A negative device index is corrupt vendor text: no driver numbers its
// devices from -1, and a negative index sorts first and renders as a
// device that does not exist. The sysfs walk refuses it by construction
// (card[0-9]*); the CLI parsers refuse the row instead.
func TestParseNegativeIndexRefused(t *testing.T) {
	devs := ParseNvidiaSMI([]byte("-1, Bad, 55, 1024, 24576, 42, 250, 1\n0, Good, 55, 1024, 24576, 42, 250, 1\n"))
	if len(devs) != 1 || devs[0].Index != 0 {
		t.Fatalf("nvidia devs = %+v, want only the index-0 row", devs)
	}
	rocm := ParseRocmSMI([]byte(`{"card-1":{"Temperature (Sensor edge)":"55"},"card0":{"Temperature (Sensor edge)":"60"}}`))
	if len(rocm) != 1 || rocm[0].Index != 0 {
		t.Fatalf("rocm devs = %+v, want only card0", rocm)
	}
	xpu := parseXpuDiscovery([]byte(`[{"device_id":-1,"device_name":"Bad"},{"device_id":0,"device_name":"Good"}]`))
	if len(xpu) != 1 || xpu[0].ID != 0 {
		t.Fatalf("xpu devs = %+v, want only device 0", xpu)
	}
}

// A vendor CLI on Windows writes its JSON with a byte-order mark;
// encoding/json refuses it, so the parsers strip one leading BOM.
func TestParseVendorJSONWithBOM(t *testing.T) {
	bom := []byte{0xef, 0xbb, 0xbf}
	if devs := ParseRocmSMI(append(append([]byte{}, bom...), rocmJSON...)); len(devs) != 1 {
		t.Errorf("ParseRocmSMI(BOM) = %d devices, want 1", len(devs))
	}
	if order := parseXpuDiscovery(append(append([]byte{}, bom...), xpuDiscoveryJSON...)); len(order) != 2 {
		t.Errorf("parseXpuDiscovery(BOM) = %+v, want 2 devices", order)
	}
	if _, ok := parseXpuMetrics(append(append([]byte{}, bom...), xpuMetricsJSON...), 0); !ok {
		t.Errorf("parseXpuMetrics(BOM) failed, want a device")
	}
}
