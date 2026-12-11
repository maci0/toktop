// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package collector

import (
	"bytes"
	"runtime"
	"strconv"
)

// goroutineID reads the calling goroutine's id off its stack header, the
// line runtime.Stack writes first. Test-only: the armed clock in
// probepanic_test.go must panic on the wave goroutine, never on the
// goroutine that launched it.
func goroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	fields := bytes.Fields(buf[:n])
	if len(fields) < 2 || string(fields[0]) != "goroutine" {
		return 0
	}
	id, err := strconv.ParseUint(string(fields[1]), 10, 64)
	if err != nil {
		return 0
	}
	return id
}
