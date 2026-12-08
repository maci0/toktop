// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// Every frame the dashboard draws is square-cornered, the way the site's
// boxes are: a rounded corner is the soft edge of a web card, and this
// product is a terminal. panelStyle is the tab fallback frame() defers to
// and helpStyle boxes the key reference; frame()'s own corners are the
// composed spelling of panelStyle's border, so they are pinned with it.
func TestFramesAreSquareCornered(t *testing.T) {
	for _, bad := range []string{"╭", "╮", "╰", "╯"} {
		for name, style := range map[string]lipgloss.Style{
			"panelStyle": panelStyle,
			"helpStyle":  helpStyle,
		} {
			if got := style.Render("x"); strings.Contains(got, bad) {
				t.Errorf("%s draws a rounded corner %q:\n%q", name, bad, got)
			}
		}
		if got := frame("x", 1); strings.Contains(got, bad) {
			t.Errorf("frame draws a rounded corner %q:\n%q", bad, got)
		}
	}
}
