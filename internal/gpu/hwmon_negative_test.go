//go:build linux

package gpu

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/maci0/toktop/internal/core"
)

func TestScanAmdHwmonDropsNegativeTemp(t *testing.T) {
	dir := t.TempDir()
	hw := filepath.Join(dir, "hwmon0")
	if err := os.MkdirAll(hw, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hw, "temp1_input"), []byte("-5000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := core.GPUDevice{Vendor: core.VendorAMD}
	scanAmdHwmon(make([]byte, sysfsValueCap), dir, &d)

	if d.MilliC < 0 {
		t.Fatalf("negative MilliC %d stored, want dropped like every SatMilli producer", d.MilliC)
	}
}
