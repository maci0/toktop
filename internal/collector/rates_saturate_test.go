// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/provider"
)

// A finite gauge jump over a nanosecond interval derives a finite but
// absurd quotient (1e290 tokens in 1ns is 1e299 tok/s): it must saturate at
// the same ceiling an engine-reported gauge gets, not poison the EMA and
// the JSON report with a ~300-digit rate.
func TestRatesSaturateDerivedQuotient(t *testing.T) {
	c := New(nil, time.Second)
	now := time.Now()
	c.rates("p", &provider.Metrics{OutTotal: 0, InTotal: 0}, now)
	out, in := c.rates("p", &provider.Metrics{OutTotal: 1e290, InTotal: 1e290}, now.Add(time.Nanosecond))
	if want := core.MaxSaneTokPS * emaAlpha; out != want || in != want {
		t.Fatalf("derived rates = %v/%v, want saturated %v", out, in, want)
	}
}
