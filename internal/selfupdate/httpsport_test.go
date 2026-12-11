// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package selfupdate

import "testing"

// httpsPort asks whether a URL's port is the one https is served on.
// A leading-zero spelling of that port (":0443") is the same port, so
// a GitHub release URL spelled that way is trusted exactly as ":443"
// is; refusing it held a valid, trusted URL to a spelling nobody sends.
func TestTrustedReleaseURLAcceptsLeadingZeroDefaultPort(t *testing.T) {
	for _, ok := range []string{
		"https://github.com:0443/maci0/toktop/releases/tag/v1",
		"https://github.com:443/maci0/toktop/releases/tag/v1",
	} {
		if !TrustedReleaseURL(ok) {
			t.Errorf("TrustedReleaseURL(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{
		"https://github.com:08443/maci0/toktop/releases/tag/v1",
		"https://github.com:0444/maci0/toktop/releases/tag/v1",
	} {
		if TrustedReleaseURL(bad) {
			t.Errorf("TrustedReleaseURL(%q) = true, want false", bad)
		}
	}
}
