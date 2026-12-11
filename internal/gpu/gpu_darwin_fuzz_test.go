// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build darwin

package gpu

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/maci0/toktop/internal/core"
	"github.com/rivo/uniseg"
)

// FuzzParseIOAccelerator drives the ioreg text parser that backs the live
// Apple GPU overlay. The text is local tool output on a Mac, and the same
// shape rides a remote host's vitals sweep: a hostile or broken tool must
// not wrap the summed memory count, push utilization past 100, or make the
// sum depend on anything but the lines it read. The memory sum is the
// trust-boundary pair: the same lines re-fed must land on the same count.
func FuzzParseIOAccelerator(f *testing.F) {
	for _, seed := range []string{
		`"In use GPU memory" = 4123456789
"Device Utilization %" = 37
"In use GPU memory" = 876543211
"GPU Device Utilization %" = 90`,
		`"In use GPU memory" = 18446744073709551615
"In use GPU memory" = 18446744073709551615
"Device Utilization %" = 18446744073709551615`,
		`"In use GPU memory" = -1
"Device Utilization %" = -5
"gpumem_inuse" = 99999999999999999999999`,
		`"In use GPU memory" = 1e300
"Device Utilization %" = nan
"Device Utilization %" = 1e308`,
		`"In use GPU memory" = "42"
"Device Utilization %" = "100"
"In use GPU memory"=42`,
		`"In use GPU memory" = 42 = 99
other = 5
"in use gpu memory" = 7`,
		"",
		"\x00\xff\xfe no equals at all",
		strings.Repeat(`"In use GPU memory" = 18446744073709551615`+"\n", 8),
		`"In use GPU memory" = 0x10
"Device Utilization %" = 12.5`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		memUsed, utilPct := parseIOAccelerator(text)
		if utilPct < 0 || utilPct > 100 || math.IsNaN(utilPct) || math.IsInf(utilPct, 0) {
			t.Fatalf("parseIOAccelerator(%q) util = %v, want finite in 0..100", text, utilPct)
		}
		// Determinism, and the pair across the trust boundary: a second
		// parse of the same captured lines must land on the same numbers
		// the first parse stored, or the overlay would show one count
		// while the identity cache holds another.
		if mem2, util2 := parseIOAccelerator(text); mem2 != memUsed || util2 != utilPct {
			t.Fatalf("parseIOAccelerator(%q) not deterministic: %d/%v then %d/%v", text, memUsed, utilPct, mem2, util2)
		}
		// Every line the parser accepted contributes a non-negative count
		// through saturating addition, so an independently summed oracle
		// over the same lines can only meet or exceed a single line's
		// reading -- and a wrapped sum would fall below it.
		for line := range strings.SplitSeq(text, "\n") {
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			switch strings.TrimSpace(k) {
			case `"In use GPU memory"`, `"gpumem_inuse"`:
				if one, _ := parseIOAccelerator(line); memUsed < one {
					t.Fatalf("parseIOAccelerator(%q) = %d < single-line %d: sum wrapped", text, memUsed, one)
				}
				_ = v
			}
		}
	})
}

// FuzzAppleGPUFromDisplay drives the system_profiler JSON decode: one
// SPDisplaysDataType entry arrives as an untyped map from whatever the
// tool (local, or a remote Mac's vitals dump) printed. The decoded device
// rides the process-lifetime identity cache, so a hostile entry must not
// plant an unsanitized or over-cap name, a wrapped VRAM total, or a
// vendor other than apple -- and the same entry decoded twice must agree,
// because two map ranges deciding VRAM differently was the bug vramField's
// sorted walk exists to prevent.
func FuzzAppleGPUFromDisplay(f *testing.F) {
	for _, seed := range []string{
		`{"_name":"Apple M3 Max","vram":"18 GB","spdisplays_vram":"36 GB"}`,
		`{"_name":"Apple M3 Max","vram":"18 GB"}`,
		`{"_name":"x","VRAM":"8 GB","vram":"36 GB"}`,
		`{"_name":"x","VRAM":8,"Vram":"18 GB"}`,
		`{"_name":"","sppci_model":"Fallback GPU","VRAM total":"1e300 GB"}`,
		`{"_name":"x","vram":"-1 GB","sppci_bus":"y"}`,
		`{"vram":"18 GB"}`,
		`{"_name":42,"vram":true}`,
		`{}`,
		`{"_name":"` + strings.Repeat("n", 600) + `","vram":"nan GB"}`,
		`{"_name":"a\nb\tc","vram":"99999999999999999999 TB"}`,
		`{"_name":"x\u0000y","vram":"1.5 GB"}`,
		`not json at all`,
		``,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var d map[string]any
		if err := json.Unmarshal(data, &d); err != nil {
			// Undecodable bytes never reach the decoder in production
			// (the caller refuses the whole dump), so there is nothing
			// to assert beyond not panicking on a nil map.
			if dev, ok := appleGPUFromDisplay(d); ok || dev.Name != "" || dev.MemTotal != 0 {
				t.Fatalf("appleGPUFromDisplay(nil) = %+v, %v, want rejected with no name or total", dev, ok)
			}
			return
		}
		dev, ok := appleGPUFromDisplay(d)
		dev2, ok2 := appleGPUFromDisplay(d)
		if ok != ok2 || dev != dev2 {
			t.Fatalf("appleGPUFromDisplay(%q) not deterministic: %+v,%v then %+v,%v", data, dev, ok, dev2, ok2)
		}
		if !ok {
			if dev.Name != "" {
				t.Fatalf("rejected display %q still named %q", data, dev.Name)
			}
			return
		}
		if dev.Vendor != core.VendorApple {
			t.Fatalf("vendor = %q, want apple", dev.Vendor)
		}
		if dev.Name == "" || !utf8.ValidString(dev.Name) || strings.ContainsAny(dev.Name, "\n\r\t\x00") {
			t.Fatalf("name = %q, want non-empty single-line valid UTF-8", dev.Name)
		}
		if n := uniseg.GraphemeClusterCount(dev.Name); n > core.ModelNameMax {
			t.Fatalf("name = %d clusters, over the ModelNameMax cap %d", n, core.ModelNameMax)
		}
		// Pair across the boundary: the stored total is exactly what
		// parseSizeString of the winning VRAM spelling computes, so a
		// second parse of the same tool output (the identity cache key)
		// cannot drift from the first.
		if s, vok := vramField(d, "vram"); vok {
			if want := parseSizeString(s); dev.MemTotal != 0 && want != 0 && dev.MemTotal != want {
				// A substring candidate may have won when the exact
				// spelling parsed to zero; only the zero-or-exact
				// pair is an invariant here.
				if parseSizeString(s) != 0 {
					t.Fatalf("MemTotal = %d, vramField spelling parses to %d", dev.MemTotal, want)
				}
			}
		}
	})
}

// FuzzParseSizeString drives the vendor-size decoder directly: its result
// sits in the identity cache for the life of the process, so a junk or
// absurd magnitude must saturate or vanish, never wrap to a plausible
// small size, and never depend on run order.
func FuzzParseSizeString(f *testing.F) {
	for _, seed := range []string{
		"128 GB", "8192 MB", "64 KB", "1e300 GB", "-1 GB", "nan GB",
		"+Inf GB", "0 GB", "1.5 gb", "99999999999999999999 KB", "1e-300 MB",
		"junk", "", "12", "12 XB", "12 GB extra", "12\tGB",
		"\x0012 GB", "12\x00GB", "１２ GB",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := parseSizeString(s)
		if again := parseSizeString(s); again != got {
			t.Fatalf("parseSizeString(%q) not deterministic: %d then %d", s, got, again)
		}
		fields := strings.Fields(s)
		// A size with no unit, or an unknown one, is not a size: it must
		// contribute zero rather than a guessed byte count.
		if len(fields) < 2 {
			if got != 0 {
				t.Fatalf("parseSizeString(%q) = %d, want 0 without a unit", s, got)
			}
			return
		}
		switch core.FoldASCII(strings.TrimSuffix(fields[1], "B")) {
		case "k", "m", "g":
			// Admitted spellings: any result (saturated or exact) is
			// acceptable, non-determinism already ruled out.
		default:
			if got != 0 {
				t.Fatalf("parseSizeString(%q) = %d, want 0 for an unknown unit", s, got)
			}
		}
	})
}
