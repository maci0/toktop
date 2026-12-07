// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"bytes"
	"errors"
	"testing"
)

func TestCappedWriterStopsAtCap(t *testing.T) {
	w := NewCappedWriter(8)
	if _, err := w.Write([]byte("12345678")); err != nil {
		t.Fatalf("write at cap: %v", err)
	}
	if _, err := w.Write([]byte("x")); !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("write past cap error = %v, want ErrOutputTooLarge", err)
	}
	if w.Len() != 8 {
		t.Fatalf("buffered %d bytes, cap is 8", w.Len())
	}
}

func TestCappedWriterHoldsUnderCap(t *testing.T) {
	w := NewCappedWriter(64)
	want := []byte(`{"ok":true}`)
	if _, err := w.Write(want); err != nil {
		t.Fatalf("write under cap: %v", err)
	}
	if !bytes.Equal(w.Bytes(), want) {
		t.Fatalf("buffer = %q, want %q", w.Bytes(), want)
	}
}
