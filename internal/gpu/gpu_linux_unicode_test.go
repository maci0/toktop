// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build linux

package gpu

import "testing"

// A Latin-1 board name decodes with U+FFFD marking the loss, the way
// sysmon kernelText marks a firmware byte: ModelName alone drops the
// byte, so the panel would read Radon with nothing naming the gap.
func TestScanAmdSysfsMarksIllFormedProductName(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) { writeSysfs(t, root, rel, content) }
	write("card0/device/mem_info_vram_used", "1024")
	write("card0/device/product_name", "Rad\xe9on\n")
	devs := scanAmdSysfs(root)
	if len(devs) != 1 {
		t.Fatalf("devices = %d: %+v", len(devs), devs)
	}
	if devs[0].Name != "Rad�on" {
		t.Errorf("name = %q, want Latin-1 byte marked as U+FFFD", devs[0].Name)
	}
}
