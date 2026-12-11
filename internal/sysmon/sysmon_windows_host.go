//go:build windows

package sysmon

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/maci0/toktop/internal/core"
)

var (
	ntdll             = windows.NewLazySystemDLL("ntdll.dll")
	procRtlGetVersion = ntdll.NewProc("RtlGetVersion")
	kernel32Tick      = kernel32.NewProc("GetTickCount64")
)

// osVersionInfoW mirrors RTL_OSVERSIONINFOW.
type osVersionInfoW struct {
	DwOSVersionInfoSize uint32
	DwMajorVersion      uint32
	DwMinorVersion      uint32
	DwBuildNumber       uint32
	DwPlatformID        uint32
	SZCSDVersion        [128]uint16
}

func init() {
	platformHost = hostInfoWindows
}

func hostInfoWindows(s *core.SysSample) {
	// TrimSpace: a failed RtlGetVersion leaves "" here, which rendered
	// "Windows " with a trailing space the strip then printed.
	s.OsName = strings.TrimSpace("Windows " + windowsVersion())
	s.HostUptime = tickUptime()
}

func windowsVersion() string {
	var vi osVersionInfoW
	vi.DwOSVersionInfoSize = uint32(unsafe.Sizeof(vi))
	if r1, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&vi))); r1 != 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", vi.DwMajorVersion, vi.DwMinorVersion, vi.DwBuildNumber)
}

func tickUptime() time.Duration {
	r1, _, _ := kernel32Tick.Call()
	return durationFromTicksMs(uint64(r1))
}

// durationFromTicksMs converts a GetTickCount64 millisecond count to a
// Duration, saturating at MaxInt64 the way durationFromSecs does for
// /proc/uptime: the product wraps negative past ~292 years of milliseconds
// (and, on an implausible tick value near MaxUint64, lands on a small
// negative duration), which would render as a negative host uptime where
// every other platform saturates.
func durationFromTicksMs(ms uint64) time.Duration {
	const maxMs = uint64(math.MaxInt64 / int64(time.Millisecond))
	if ms >= maxMs {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(ms) * time.Millisecond
}
