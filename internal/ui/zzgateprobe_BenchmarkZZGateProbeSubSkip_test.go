// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import "testing"

func BenchmarkZZGateProbeSubSkip(b *testing.B) {
	b.Run("measured", func(b *testing.B) {
		for b.Loop() {
		}
	})
	b.Run("skipped", func(b *testing.B) {
		b.Skip("gate probe: planted sub-benchmark skip")
	})
}
