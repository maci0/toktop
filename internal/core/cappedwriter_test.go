// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import "testing"

func TestCappedWriterBounds(t *testing.T) {
	w := NewCappedWriter(8)
	if _, err := w.Write([]byte("01234567")); err != nil {
		t.Fatalf("at-limit write refused: %v", err)
	}
	if _, err := w.Write([]byte("9")); err == nil {
		t.Fatal("over-limit write accepted")
	}
	if w.Len() != 8 {
		t.Fatalf("buffer grew past limit: %d", w.Len())
	}
}
