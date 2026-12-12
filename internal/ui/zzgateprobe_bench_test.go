// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import "testing"

// BenchmarkZZGateProbeSkip always skips itself.
func BenchmarkZZGateProbeSkip(b *testing.B) {
	b.Skip("gate probe: planted skip")
}
