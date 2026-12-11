// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"math"
	"testing"
)

func TestSatCtxMaxBoundsEngineWindows(t *testing.T) {
	for _, tc := range []struct {
		n    uint64
		want uint64
	}{
		{0, 0},
		{4096, 4096},
		{200000, 200000},
		{MaxSaneCtxMax, MaxSaneCtxMax},
		{MaxSaneCtxMax + 1, 0},
		{math.MaxInt64, 0},
		{math.MaxUint64, 0},
	} {
		if got := SatCtxMax(tc.n); got != tc.want {
			t.Errorf("SatCtxMax(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
}
