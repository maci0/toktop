package core

import (
	"testing"

	"golang.org/x/text/language"
)

// POSIX category precedence: LC_NUMERIC and LC_COLLATE each outrank
// LC_ALL and LANG for their own category only, LC_ALL=C pins a category
// that sets nothing smaller, and an unset environment is the root.
func TestDisplayTagCategories(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		category string
		want     string
	}{
		{"numeric wins over LANG", map[string]string{"LC_NUMERIC": "de_DE.UTF-8", "LANG": "en_US.UTF-8"}, "LC_NUMERIC", "de-DE"},
		{"collate wins over LANG", map[string]string{"LC_COLLATE": "tr_TR.UTF-8", "LANG": "en_US.UTF-8"}, "LC_COLLATE", "tr-TR"},
		{"time wins over LANG", map[string]string{"LC_TIME": "ar_EG.UTF-8", "LANG": "en_US.UTF-8"}, "LC_TIME", "ar-EG"},
		{"time wins over LC_ALL", map[string]string{"LC_TIME": "de_DE.UTF-8", "LC_ALL": "en_US.UTF-8"}, "LC_TIME", "de-DE"},
		{"LC_ALL wins over LANG", map[string]string{"LC_ALL": "de_DE.UTF-8", "LANG": "en_US.UTF-8"}, "LC_NUMERIC", "de-DE"},
		{"category wins over LC_ALL", map[string]string{"LC_ALL": "en_US.UTF-8", "LC_NUMERIC": "de_DE.UTF-8"}, "LC_NUMERIC", "de-DE"},
		{"LC_ALL=C pins unset category", map[string]string{"LC_ALL": "C", "LANG": "de_DE.UTF-8"}, "LC_NUMERIC", "und"},
		{"category C pins over LANG", map[string]string{"LC_NUMERIC": "C.UTF-8", "LANG": "de_DE.UTF-8"}, "LC_NUMERIC", "und"},
		{"LANG fallback", map[string]string{"LANG": "de_DE.UTF-8"}, "LC_COLLATE", "de-DE"},
		{"no env is root", map[string]string{}, "LC_NUMERIC", "und"},
		{"POSIX spelling without codeset", map[string]string{"LANG": "de_DE"}, "LC_NUMERIC", "de-DE"},
		{"modifier stripped", map[string]string{"LANG": "de_DE@euro"}, "LC_NUMERIC", "de-DE"},
		{"malformed is root", map[string]string{"LANG": ".UTF-8"}, "LC_NUMERIC", "und"},
		{"malformed category falls through to LANG", map[string]string{"LC_NUMERIC": "!!!", "LANG": "de_DE.UTF-8"}, "LC_NUMERIC", "de-DE"},
		{"malformed category falls through to LC_ALL", map[string]string{"LC_TIME": "not a locale", "LC_ALL": "fr_FR.UTF-8", "LANG": "en_US.UTF-8"}, "LC_TIME", "fr-FR"},
		{"codeset-only category falls through", map[string]string{"LC_COLLATE": ".UTF-8", "LANG": "de_DE.UTF-8"}, "LC_COLLATE", "de-DE"},
		{"POSIX LC_ALL pins over LANG", map[string]string{"LC_ALL": "POSIX", "LANG": "de_DE.UTF-8"}, "LC_NUMERIC", "und"},
		{"C.UTF-8 pins category over LANG", map[string]string{"LC_NUMERIC": "C.UTF-8", "LANG": "de_DE.UTF-8"}, "LC_NUMERIC", "und"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			get := func(k string) string { return tc.env[k] }
			got := displayTagFromEnvLookup(tc.category, get)
			want, _ := language.Parse(tc.want)
			if tc.want == "und" {
				want = language.Und
			}
			if got.String() != want.String() {
				t.Fatalf("category %s env %v = %q, want %q", tc.category, tc.env, got.String(), want.String())
			}
		})
	}
}
