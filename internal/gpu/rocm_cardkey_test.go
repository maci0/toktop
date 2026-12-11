// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package gpu

import "testing"

// ParseRocmSMI reads rocm-smi --json output keyed by "cardN" (parse.go).
// A key that is not cardN names no device — the same refusal
// TestParseNegativeIndexRefused applies to card-1, and to the sysfs walk
// whose card[0-9]* construction matches only card<digits>. Before the
// fix, Cut(card, "card") accepted any key containing "card" and defaulted
// the index to 0, so "subcard1", "cardboard" and "card1x" all invented a
// device (two of them at index 0, colliding with a real card0).
func TestParseRocmRejectsNonCardKeys(t *testing.T) {
	body := `{
		"card0": {"Temperature (Sensor edge) (C)": "50"},
		"subcard1": {"Temperature (Sensor edge) (C)": "55"},
		"cardboard": {"Temperature (Sensor edge) (C)": "56"},
		"card1x": {"Temperature (Sensor edge) (C)": "57"},
		"card-1": {"Temperature (Sensor edge) (C)": "58"},
		"CARD2": {"Temperature (Sensor edge) (C)": "59"}
	}`
	devs := ParseRocmSMI([]byte(body))
	if len(devs) != 1 {
		t.Fatalf("devices = %+v, want only card0", devs)
	}
	if devs[0].Index != 0 || devs[0].MilliC != 50000 {
		t.Errorf("device = %+v, want card0 at 50C", devs[0])
	}
}
