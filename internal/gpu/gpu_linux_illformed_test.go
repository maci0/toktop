// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build linux

package gpu

import "testing"

// A product name written in another encoding is firmware text: its
// ill-formed bytes take U+FFFD at the boundary, the way the kernel and
// remote vitals readers mark them, rather than vanishing inside ModelName.
func TestScanAmdSysfsMarksIllFormed(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) { writeSysfs(t, root, rel, content) }
	write("card0/device/mem_info_vram_used", "1024")
	write("card0/device/mem_info_vram_total", "2048")
	write("card0/device/gpu_busy_percent", "1")
	write("card0/device/product_name", "Carte caf\xe9\n")

	devs := scanAmdSysfs(root)
	if len(devs) != 1 {
		t.Fatalf("devices = %d: %+v", len(devs), devs)
	}
	if want := "Carte caf\uFFFD"; devs[0].Name != want {
		t.Errorf("product name = %q, want %q", devs[0].Name, want)
	}
}
