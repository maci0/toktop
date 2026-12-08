//go:build linux

package sysmon

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestReadMilliCBufShortRead: a single Read on a FIFO returns only the
// bytes a writer has flushed so far. The buffered reader must keep reading
// to EOF, as os.ReadFile does, rather than parsing that first fragment as
// the whole reading.
func TestReadMilliCBufShortRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "temp1_input")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("no FIFO support here: %v", err)
	}
	go func() {
		f, err := os.OpenFile(path, os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		defer f.Close()
		_, _ = f.WriteString("4")
		time.Sleep(50 * time.Millisecond)
		_, _ = f.WriteString("2000\n")
	}()
	buf := make([]byte, sensorBufBytes)
	got, ok := readMilliCBuf(buf, path)
	if !ok || got != 42000 {
		t.Fatalf("readMilliCBuf over a split write = (%d, %v), want (42000, true)", got, ok)
	}
}
