// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"bytes"
	"errors"
	"fmt"
)

// ErrOutputTooLarge reports a subprocess whose stdout passed its cap.
// Callers that poll on a timer surface it the way they surface any other
// listing failure: stale snapshot, one audit line.
var ErrOutputTooLarge = errors.New("subprocess output exceeds cap")

// CappedWriter is a bytes.Buffer that refuses to grow past its cap.
// A writer that fails closes the read end under the tool, so output
// stops at the cap instead of filling memory for the tool's lifetime.
// Limit and Buffer are exported for callers that construct the writer
// by literal; NewCappedWriter sets Limit, so either form bounds the same.
type CappedWriter struct {
	Limit  int
	Buffer bytes.Buffer
	cap    int
}

// NewCappedWriter returns a writer holding at most cap bytes.
func NewCappedWriter(cap int) *CappedWriter {
	return &CappedWriter{Limit: cap, cap: cap}
}

// limit is the effective cap: the constructor cap wins over Limit so a
// literal assignment after NewCappedWriter cannot silently widen it,
// and a literal-built writer has only Limit.
func (c *CappedWriter) limit() int {
	if c.cap != 0 {
		return c.cap
	}
	return c.Limit
}

// Write appends p, or fails once the cap would pass.
func (c *CappedWriter) Write(p []byte) (int, error) {
	if c.Buffer.Len()+len(p) > c.limit() {
		return 0, fmt.Errorf("%w: %d bytes", ErrOutputTooLarge, c.limit())
	}
	return c.Buffer.Write(p)
}

// Bytes returns what was buffered.
func (c *CappedWriter) Bytes() []byte { return c.Buffer.Bytes() }

// Len returns what was buffered, in bytes.
func (c *CappedWriter) Len() int { return c.Buffer.Len() }
