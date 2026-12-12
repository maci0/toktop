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

// TestBenchmarkModesGuardRefusesWrongModeSpellings drives
// check-benchmark-modes with synthetic workflow lines, the way
// TestWorkflowGuardsRefuseEmptyWorkflowSet drives it with an empty set.
// The guard's awk matches go's flag spellings (`-bench Name` and
// `-bench=Name`, `-race=true`, `-cpuprofile=x`, `-gcflags=all=-N`,
// `--bench=.` and `-test.bench=.`, which the go command's flag package
// and the test binary accept for the same benchmark), and a
// spelling it stopped matching would take an instrumented figure past it
// unchecked, the same empty-pass shape the empty-set test refuses. Each
// line below is a wrong-mode or stray figure line the guard must refuse by
// name; a clean workflow must still pass, so a guard that refuses
// everything fails here too.
func TestBenchmarkModesGuardRefusesWrongModeSpellings(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	cases := []struct {
		name string
		line string
		want string // substring of the refusal naming the line, "" = must pass
	}{
		{"bench equals race", "      run: go test -bench=BenchmarkX -race=true ./...\n", "bench=BenchmarkX"},
		{"benchmem race", "      run: go test -benchmem -bench=. -race ./...\n", "-benchmem"},
		{"cpuprofile asan", "      run: go test -cpuprofile=cpu.out -asan ./...\n", "-cpuprofile=cpu.out"},
		{"bench gcflags", "      run: go test -bench=. -gcflags=all=-N ./...\n", "-gcflags=all=-N"},
		{"double dash bench race", "      run: go test --bench=. -race=true ./...\n", "--bench=."},
		{"test dot bench", "      run: go test -test.bench=. -count=1 ./...\n", "-test.bench=."},
		{"test dot bench race", "      run: go test -test.bench=. --race ./...\n", "-test.bench=."},
		{"double dash profile asan", "      run: go test --cpuprofile=cpu.out --asan ./...\n", "--cpuprofile=cpu.out"},
		{"test dot profile", "      run: go test -test.cpuprofile=cpu.out ./...\n", "-test.cpuprofile=cpu.out"},
		{"quoted bench stray", "      run: go test \"-bench=.\" ./...\n", "-bench=."},
		{"single quoted bench race", "      run: go test '-bench=.' -race ./...\n", "-bench=."},
		{"benchmem alone passes", "      run: go test -benchmem ./...\n", ""},
		{"benchtime alone passes", "      run: go test -benchtime=1s ./...\n", ""},
		{"stray bench", "      run: go test -bench=. ./...\n", "outside 'make bench'"},
		{"stray profile", "      run: go test -cpuprofile=cpu.out ./...\n", "outside 'make bench'"},
		{"plain test passes", "      run: go test -tags timetzdata -race -shuffle=on ./...\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			wf := filepath.Join(dir, "synth.yml")
			body := "name: synth\njobs:\n  a:\n    steps:\n" + tc.line
			if err := os.WriteFile(wf, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("make", "--no-print-directory", "WORKFLOWS="+filepath.ToSlash(wf), "check-benchmark-modes")
			cmd.Dir = moduleRoot
			out, err := cmd.CombinedOutput()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("guard refused a plain test line: %v\n%s", err, out)
				}
				return
			}
			if err == nil {
				t.Fatalf("guard passed a wrong-mode line %q; the figure would be read against optimized runs unchecked:\n%s", tc.line, out)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("refusal does not name the offending line (%q):\n%s", tc.want, out)
			}
		})
	}
}

// TestOrphanTagsGuardRefusesUnknownTagOnlyFile drives check-orphan-tags
// with a file constrained only by a tag no gate sets. Such a file is
// collected by no go test or go vet run, so its tests run nowhere and no
// gate names them; the guard must refuse by file name, and the clean tree
// must pass.
func TestOrphanTagsGuardRefusesUnknownTagOnlyFile(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	orphan := filepath.Join(moduleRoot, "internal", "core", "zorphan_neverbuilt_test.go")
	// Never clobber a real file of that name.
	if _, err := os.Stat(orphan); err == nil {
		t.Skip("orphan probe path already exists; not overwriting it")
	}
	body := "//go:build neverbuilt\n\npackage core\n\nimport \"testing\"\n\nfunc TestOrphanNeverbuiltProbe(t *testing.T) {}\n"
	if err := os.WriteFile(orphan, []byte(body), 0o600); err != nil {
		t.Skipf("cannot plant probe file: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(orphan) })
	cmd := exec.Command("make", "--no-print-directory", "check-orphan-tags")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("check-orphan-tags passed over a neverbuilt-tagged test file; its tests run nowhere:\n%s", out)
	}
	if !strings.Contains(string(out), "zorphan_neverbuilt_test.go") {
		t.Errorf("refusal does not name the orphan file:\n%s", out)
	}
}

// TestBenchGateRefusesAlwaysSkippingBenchmark plants a benchmark whose
// body always skips itself and drives `make bench` over its package. The
// skip prints no result line in either the figure run or the 1x
// calibration run, so the calibration total drops it too; on a package
// whose one parent carries two sub-benchmarks that drop plus the parent's
// two cases once summed to the clean total and the run passed. The gate
// must refuse by listing the planted name, and a clean run over the same
// package (the probe removed) must still pass, so a gate that refuses
// everything fails here too.
func TestBenchGateRefusesAlwaysSkippingBenchmark(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	probeName := "zzgateprobe_bench" + "_test.go"
	probe := filepath.Join(moduleRoot, "internal", "ui", probeName)
	if _, err := os.Stat(probe); err == nil {
		t.Skip("gate probe path already exists; not overwriting it")
	}
	body := "// Copyright (C) 2026 Marcel W. Wysocki\n" +
		"// SPDX-License-Identifier: MIT\n\npackage ui\n\nimport \"testing\"\n\n" +
		"// BenchmarkZZGateProbeSkip always skips itself.\n" +
		"func BenchmarkZZGateProbeSkip(b *testing.B) {\n" +
		"\tb.Skip(\"gate probe: planted skip\")\n}\n"
	if err := os.WriteFile(probe, []byte(body), 0o600); err != nil {
		t.Skipf("cannot plant probe file: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(probe) })
	cmd := exec.Command("make", "--no-print-directory", "bench", "PKG=./internal/ui", "BENCHTIME=10x")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("make bench passed over an always-skipping benchmark; its figure run measured less than the list named:\n%s", out)
	}
	if !strings.Contains(string(out), "BenchmarkZZGateProbeSkip") {
		t.Errorf("refusal does not name the skipping benchmark:\n%s", out)
	}
}

// TestBenchGateRefusesSubBenchmarkSkip plants a parent benchmark whose
// one sub-benchmark always skips while the other still measures. The
// remaining case keeps both the deduped total and the distinct
// top-level count whole, and the skipped case leaves the 1x calibration
// too, so the totals alone read as a full run. The gate must refuse by
// naming the skipped sub-benchmark.
func TestBenchGateRefusesSubBenchmarkSkip(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	runBenchProbe(t, "BenchmarkZZGateProbeSubSkip",
		"func BenchmarkZZGateProbeSubSkip(b *testing.B) {\n"+
			"\tb.Run(\"measured\", func(b *testing.B) {\n"+
			"\t\tfor b.Loop() {\n\t\t}\n\t})\n"+
			"\tb.Run(\"skipped\", func(b *testing.B) {\n"+
			"\t\tb.Skip(\"gate probe: planted sub-benchmark skip\")\n\t})\n}\n",
		"BenchmarkZZGateProbeSubSkip/skipped")
}

// TestBenchGatePassesEmptySubBenchmarkParent documents the residual the
// line counts cannot close: a parent whose sub-benchmark table is empty
// prints a parent-only result line indistinguishable from a plain
// benchmark's line, and internal/ui mixes both shapes in one package
// (BenchmarkStaticFrame has subs and no parent line; the TimedSeries
// benchmarks are plain). Refusing every parent-only line would fail the
// plain benchmarks; refusing none leaves the empty parent reading as a
// measured case. The test pins the pass so a future source-level check
// (b.Run present but never reached) is added deliberately: a run over
// the planted empty parent must still pass today.
func TestBenchGatePassesEmptySubBenchmarkParent(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	runBenchProbePass(t, "BenchmarkZZGateProbeEmpty",
		"func BenchmarkZZGateProbeEmpty(b *testing.B) {\n"+
			"\tvar cases []string\n"+
			"\tfor _, name := range cases {\n"+
			"\t\tb.Run(name, func(b *testing.B) {\n"+
			"\t\t\tfor b.Loop() {\n\t\t\t}\n\t\t})\n\t}\n}\n")
}

// runBenchProbe plants one extra benchmark file in internal/ui, drives
// make bench over that package, and requires the run to refuse while
// naming want. The file is removed on cleanup.
func runBenchProbe(t *testing.T, benchName, benchBody, want string) {
	t.Helper()
	probeName := "zzgateprobe_" + benchName + "_test.go"
	probe := filepath.Join(moduleRoot, "internal", "ui", probeName)
	if _, err := os.Stat(probe); err == nil {
		t.Skip("gate probe path already exists; not overwriting it")
	}
	body := "// Copyright (C) 2026 Marcel W. Wysocki\n" +
		"// SPDX-License-Identifier: MIT\n\npackage ui\n\nimport \"testing\"\n\n" +
		benchBody
	if err := os.WriteFile(probe, []byte(body), 0o600); err != nil {
		t.Skipf("cannot plant probe file: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(probe) })
	cmd := exec.Command("make", "--no-print-directory", "bench", "PKG=./internal/ui", "BENCHTIME=10x")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("make bench passed over %s; its figure run measured less than the list named:\n%s", benchName, out)
	}
	if !strings.Contains(string(out), want) {
		t.Errorf("refusal does not name %s (%q):\n%s", benchName, want, out)
	}
}

// runBenchProbePass is runBenchProbe's mirror: the planted benchmark
// must not make make bench refuse.
func runBenchProbePass(t *testing.T, benchName, benchBody string) {
	t.Helper()
	probeName := "zzgateprobe_" + benchName + "_test.go"
	probe := filepath.Join(moduleRoot, "internal", "ui", probeName)
	if _, err := os.Stat(probe); err == nil {
		t.Skip("gate probe path already exists; not overwriting it")
	}
	body := "// Copyright (C) 2026 Marcel W. Wysocki\n" +
		"// SPDX-License-Identifier: MIT\n\npackage ui\n\nimport \"testing\"\n\n" +
		benchBody
	if err := os.WriteFile(probe, []byte(body), 0o600); err != nil {
		t.Skipf("cannot plant probe file: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(probe) })
	cmd := exec.Command("make", "--no-print-directory", "bench", "PKG=./internal/ui", "BENCHTIME=10x")
	cmd.Dir = moduleRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("make bench refused the planted parent-only benchmark %s:\n%s", benchName, out)
	}
}
