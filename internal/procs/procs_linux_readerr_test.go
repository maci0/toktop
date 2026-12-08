//go:build linux

package procs

import (
	"os"
	"path/filepath"
	"testing"
)

// A read that fails partway is not EOF. The walk used to return the fragment
// as a whole file, so a partial cmdline was parsed as a process identity and
// a partial stat positionally. A directory in place of cmdline opens on
// Linux and fails its first Read (EISDIR): the process must be skipped,
// exactly as a vanished one is, not parsed from whatever came back.
func TestSamplerLinuxUnreadableCmdlineIsSkipped(t *testing.T) {
	root := t.TempDir()
	// pid 123: cmdline is a directory, read fails after open.
	if err := os.MkdirAll(filepath.Join(root, "123", "cmdline"), 0o755); err != nil {
		t.Fatal(err)
	}
	// pid 321: a healthy engine alongside, so the skip is per-process.
	if err := os.MkdirAll(filepath.Join(root, "321"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("321/cmdline", "ollama\x00serve\x00--port\x0011434\x00")
	write("321/stat", "321 (ollama) S 1 1 0 0 -1 0 0 0 0 0 100 50 0 0 0 0 1 0 0 0 512")

	oldRoot := procRoot
	procRoot = root
	defer func() { procRoot = oldRoot }()

	snap := NewSampler().Snapshot()
	for i := range snap {
		if snap[i].PID == 123 {
			t.Fatalf("process with unreadable cmdline in listing: %+v", snap[i])
		}
	}
	var found *Info
	for i := range snap {
		if snap[i].PID == 321 {
			found = &snap[i]
		}
	}
	if found == nil || found.Engine != "ollama" || found.RSS != 2048<<10 {
		t.Fatalf("healthy engine alongside the failed read is missing or wrong: %+v", found)
	}
}
