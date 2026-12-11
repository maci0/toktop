// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"path/filepath"
	"strings"

	"github.com/maci0/toktop/internal/core"
)

// pathSlug is the single path component an agent uses for a working
// directory. Separators and ':' become '-', so the name is legal on Windows
// and does not introduce another directory. A component that already
// contains '-' is not recoverable from the slug; callers compare a path
// they have, they do not decode one.
func pathSlug(dir string) string {
	if dir == "" {
		return ""
	}
	// Both separators, on either OS: a Windows path written into a fixture
	// still has to become one component when the test runs on Linux, where
	// filepath.ToSlash leaves '\' alone.
	s := strings.ReplaceAll(filepath.Clean(dir), "\\", "/")
	s = strings.TrimPrefix(s, "/")
	s = strings.ReplaceAll(s, ":", "-")
	s = strings.ReplaceAll(s, "/", "-")
	// The rest of the Windows-invalid set ('<', '>', '"', '|', '?', '*' and
	// the control characters) gets the same treatment as ':' above, on every
	// OS: this program ships Windows binaries, and a slug still carrying one
	// of them joins onto a store path its own OS refuses to open, so the
	// agent's sessions read as another project's. A POSIX agent that named
	// its directory with one of these bytes spelled it the only way its
	// filesystem allowed it to be spelled back, and the lookup here is the
	// same name the agent wrote, on the same machine.
	// Byte-wise, not strings.Map: a POSIX name may carry bytes that are not
	// valid UTF-8, and Map would rewrite each to U+FFFD, renaming a slug the
	// store holds under its raw bytes. Every byte folded here is ASCII, and
	// no multi-byte sequence contains an ASCII byte, so the fold cannot
	// reach inside one.
	b := []byte(s)
	for i, c := range b {
		if c < 0x20 || c == 0x7f || strings.IndexByte(`<>"|?*`, c) >= 0 {
			b[i] = '-'
		}
	}
	s = string(b)
	// Windows strips a component's trailing dots and spaces before it looks
	// the name up, and reserves the device stems (CON, AUX, NUL, PRN, COM1-9,
	// LPT1-9, extension included) outright: a slug that ends in either, or
	// whose stem is one of those, names nothing the store can hold there.
	// Trimming and the trailing '-' keep a second pass stable.
	s = strings.TrimRight(s, ". ")
	if isReservedDeviceStem(s) {
		// The '-' goes before the stem's first dot, not at the end: the end
		// of "aux.txt" is re-read as the same reserved stem on a second pass
		// and grows a dash per pass, while "aux-.txt" is no longer reserved
		// and passes through unchanged.
		if i := strings.IndexByte(s, '.'); i >= 0 {
			s = s[:i] + "-" + s[i:]
		} else {
			s += "-"
		}
	}
	// ".." is a working directory like any other, and a caller that joins the
	// slug onto a store path would walk out of it, so it is dropped with "."
	// rather than passed through as the one component that names a parent.
	if s == "" || s == "." || s == ".." {
		return ""
	}
	return s
}

// isReservedDeviceStem reports whether slug's stem — the part before its
// first dot, which is what Windows compares — is a device name no directory
// on Windows may carry.
func isReservedDeviceStem(slug string) bool {
	stem, _, _ := strings.Cut(slug, ".")
	// ASCII fold only, never strings.ToUpper: the stems compared here
	// are ASCII literals, and a full case mapping folds runes beyond
	// A-Z (U+0131 dotless i uppercases to "I", U+017F long s to "S"),
	// so a slug whose stem no Windows volume treats as a device name
	// gained a spurious trailing '-' and named a different store
	// directory than the one on disk. FoldCase's ASCII-only sibling
	// FoldASCII lowers A-Z and leaves every other byte alone, which
	// is the comparison against the lowercase literals below.
	switch core.FoldASCII(stem) {
	case "aux", "con", "nul", "prn",
		"com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9":
		return true
	}
	return false
}
