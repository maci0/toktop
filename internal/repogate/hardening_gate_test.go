// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package repogate

import (
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestReleaseBinariesCarryHardeningFlags pins the hardening the release
// flags promise. GO_BUILDFLAGS carries -buildmode=pie and LDFLAGS carries
// -bindnow (-Wl,-z,now) on every platform, and the comments at those
// definitions claim the linux ELF ships full RELRO with a non-executable
// stack as a result. Nothing checked the shipped bytes: dropping
// -buildmode=pie or -bindnow from a flag string still compiled, passed
// every test, and published a non-PIE or lazy-bound binary under the same
// names, because the smoke test only proves the binary runs. So the
// release build (test-dist, the one build every release asset is reached
// through) is run for one platform of each shipped format and the bytes
// are read back with the standard library's object readers, which need
// no host tool (readelf is absent on the macOS and Windows legs):
//
//   - linux (ELF): ET_DYN (PIE), a PT_GNU_RELRO segment, DT_BIND_NOW or
//     the DF_BIND_NOW flag (full RELRO), and a PT_GNU_STACK segment
//     without PF_X (non-executable stack).
//   - windows (PE): DYNAMIC_BASE (ASLR) and NX_COMPAT (DEP) in the
//     optional header's DllCharacteristics.
//   - darwin (Mach-O): the PIE flag in the header.
//
// A missing file is a failed build, not a skip: the test drives the real
// recipe, so an artifact that is not there is the recipe's failure to
// report, and a skip would read as coverage the run never gave.
func TestReleaseBinariesCarryHardeningFlags(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make unavailable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moduleRoot, "Makefile")); err != nil {
		t.Skipf("Makefile unavailable: %v", err)
	}
	const version = "repogate-hardening-probe"
	platforms := []struct {
		target string
		ext    string
	}{
		{"linux/amd64", ""},
		{"windows/amd64", ".exe"},
		{"darwin/arm64", ""},
	}
	artifact := func(p struct {
		target string
		ext    string
	}) string {
		goos, goarch, _ := strings.Cut(p.target, "/")
		return filepath.Join(moduleRoot, "dist", "toktop_"+version+"_"+goos+"_"+goarch+p.ext)
	}
	// One test-dist invocation over the three platforms, the way the
	// pinned-inputs gate drives one platform: the recipe cross-builds
	// each target it is handed, and VERSION names the artifacts so the
	// probe never collides with a release cut in dist/.
	targets := make([]string, len(platforms))
	for i, p := range platforms {
		targets[i] = p.target
	}
	build := exec.Command("make", "--no-print-directory", "test-dist",
		"VERSION="+version, "PLATFORMS="+strings.Join(targets, " "))
	build.Dir = moduleRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("make test-dist %s: %v\n%s", strings.Join(targets, " "), err, out)
	}
	for _, p := range platforms {
		path := artifact(p)
		t.Cleanup(func() { _ = os.Remove(path) })
	}
	goosOf := func(target string) string {
		goos, _, _ := strings.Cut(target, "/")
		return goos
	}
	for _, p := range platforms {
		path := artifact(p)
		switch goosOf(p.target) {
		case "linux":
			checkELFHardening(t, path)
		case "windows":
			checkPEHardening(t, path)
		case "darwin":
			checkMachOHardening(t, path)
		}
	}
}

func checkELFHardening(t *testing.T, path string) {
	t.Helper()
	f, err := elf.Open(path)
	if err != nil {
		t.Fatalf("open %s as ELF: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	if f.Type != elf.ET_DYN {
		t.Errorf("%s: ELF type %v, want ET_DYN (PIE from -buildmode=pie)", path, f.Type)
	}
	relro, stack := false, false
	for _, prog := range f.Progs {
		switch prog.Type {
		case elf.PT_GNU_RELRO:
			relro = true
		case elf.PT_GNU_STACK:
			stack = true
			if prog.Flags&elf.PF_X != 0 {
				t.Errorf("%s: PT_GNU_STACK is executable (PF_X set); the stack must be non-executable", path)
			}
		}
	}
	if !relro {
		t.Errorf("%s: no PT_GNU_RELRO segment; the release ELF must carry full RELRO", path)
	}
	if !stack {
		t.Errorf("%s: no PT_GNU_STACK segment; the stack executability is unstated", path)
	}
	if !elfBindNow(f) {
		t.Errorf("%s: no DT_BIND_NOW/DF_BIND_NOW (full RELRO from -bindnow); symbols resolve lazily", path)
	}
}

// elfBindNow reports whether the dynamic section binds every symbol at
// load time: either a DT_BIND_NOW entry, or the DF_BIND_NOW bit of
// DT_FLAGS. The internal linker in this tree's recorded output spells
// the FLAGS bit; a toolchain that spells the entry instead must pass the
// same check, so both spellings are accepted and neither is required.
func elfBindNow(f *elf.File) bool {
	if _, err := f.DynValue(elf.DT_BIND_NOW); err == nil {
		return true
	}
	flags, err := f.DynValue(elf.DT_FLAGS)
	if err != nil {
		return false
	}
	for _, v := range flags {
		if v&uint64(elf.DF_BIND_NOW) != 0 {
			return true
		}
	}
	return false
}

func checkPEHardening(t *testing.T, path string) {
	t.Helper()
	f, err := pe.Open(path)
	if err != nil {
		t.Fatalf("open %s as PE: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		t.Fatalf("%s: optional header is %T, want *pe.OptionalHeader64", path, f.OptionalHeader)
	}
	// DllCharacteristics bits (winnt.h IMAGE_DLLCHARACTERISTICS_*). Go's
	// debug/pe does not name them, so the values are spelled here: the
	// same absence of a named constant MAX/MIN does not hide behind.
	const (
		dynamicBase = 0x0040 // IMAGE_DLLCHARACTERISTICS_DYNAMIC_BASE
		nxCompat    = 0x0100 // IMAGE_DLLCHARACTERISTICS_NX_COMPAT
	)
	dll := oh.DllCharacteristics
	if dll&dynamicBase == 0 {
		t.Errorf("%s: DYNAMIC_BASE clear (DllCharacteristics %#04x); ASLR is off for this binary", path, dll)
	}
	if dll&nxCompat == 0 {
		t.Errorf("%s: NX_COMPAT clear (DllCharacteristics %#04x); DEP is off for this binary", path, dll)
	}
}

func checkMachOHardening(t *testing.T, path string) {
	t.Helper()
	f, err := macho.Open(path)
	if err != nil {
		t.Fatalf("open %s as Mach-O: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	const mhPIE = 0x200000 // MH_PIE in mach-o/loader.h
	if f.Flags&mhPIE == 0 {
		t.Errorf("%s: Mach-O flags %#x have no MH_PIE; the binary is not position-independent", path, uint32(f.Flags))
	}
}
