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
	if _, err := w.Write([]byte("x")); !errors.Is(err, errOutputTooLarge) {
		t.Fatalf("write past cap error = %v, want errOutputTooLarge", err)
	}
	if len(w.Bytes()) != 8 {
		t.Fatalf("buffered %d bytes, cap is 8", len(w.Bytes()))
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

func TestCappedWriterBounds(t *testing.T) {
	w := NewCappedWriter(8)
	if _, err := w.Write([]byte("01234567")); err != nil {
		t.Fatalf("at-limit write refused: %v", err)
	}
	if _, err := w.Write([]byte("9")); err == nil {
		t.Fatal("over-limit write accepted")
	}
	if len(w.Bytes()) != 8 {
		t.Fatalf("buffer grew past limit: %d", len(w.Bytes()))
	}
}
