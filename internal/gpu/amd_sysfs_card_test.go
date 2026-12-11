// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build linux

package gpu

import "testing"

// /sys/class/drm names connector entries card2-DP-1 beside the card2
// they hang off, and the glob card[0-9]* matches both. A connector entry
// whose device link resolves to the card carries the same
// mem_info_vram_used, so admitting it reports the one GPU twice — and
// with the index parsed by an ignored-error Atoi, the alias lands at
// index 0 beside a real card0. Only an exact cardN basename is a card,
// the rule the ROCm JSON parser now applies (rocm_cardkey_test.go).
func TestScanAmdSysfsRejectsConnectorAliases(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) { writeSysfs(t, root, rel, content) }
	write("card2/device/mem_info_vram_used", "1024")
	write("card2/device/mem_info_vram_total", "2048")
	write("card2/device/gpu_busy_percent", "10")
	write("card2/device/product_name", "GPU2\n")
	write("card2-DP-1/device/mem_info_vram_used", "1024")
	write("card2-DP-1/device/mem_info_vram_total", "2048")
	write("card2-DP-1/device/gpu_busy_percent", "10")
	write("card2-DP-1/device/product_name", "GPU2\n")
	write("card2x/device/mem_info_vram_used", "1024")
	write("card2x/device/mem_info_vram_total", "2048")

	devs := scanAmdSysfs(root)
	if len(devs) != 1 {
		t.Fatalf("devices = %+v, want only card2", devs)
	}
	if devs[0].Index != 2 {
		t.Errorf("device index = %d, want 2", devs[0].Index)
	}
}
