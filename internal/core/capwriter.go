// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"bytes"
	"errors"
	"fmt"
)

// errOutputTooLarge reports a subprocess whose stdout passed its cap.
// Callers that poll on a timer surface it the way they surface any other
// listing failure: stale snapshot, one audit line.
var errOutputTooLarge = errors.New("subprocess output exceeds cap")

// CappedWriter is a bytes.Buffer that refuses to grow past its cap.
// A writer that fails closes the read end under the tool, so output
// stops at the cap instead of filling memory for the tool's lifetime.
// Built by NewCappedWriter; the zero value holds nothing.
type CappedWriter struct {
	buf bytes.Buffer
	cap int
}

// NewCappedWriter returns a writer holding at most cap bytes.
func NewCappedWriter(cap int) *CappedWriter {
	return &CappedWriter{cap: cap}
}

// Write appends p, or fails once the cap would pass.
func (c *CappedWriter) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.cap {
		return 0, fmt.Errorf("%w: %d bytes", errOutputTooLarge, c.cap)
	}
	return c.buf.Write(p)
}

// Bytes returns what was buffered.
func (c *CappedWriter) Bytes() []byte { return c.buf.Bytes() }

// Len returns what was buffered, in bytes.
func (c *CappedWriter) Len() int { return c.buf.Len() }
