// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build linux

package agentusage

import (
	"bytes"
	"encoding/hex"
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

// FuzzParseHexAddrPort drives the kernel's "0100007F:1F90" address spelling
// with arbitrary bytes. That table is kernel-owned, but its shape is only a
// convention, and the decoded address is what decides which engine a running
// process is judged to be talking to, so a wrong answer here mislabels a
// process rather than merely failing to read. What must hold: no panic, a
// rejected spelling reports failure instead of a zero endpoint, an accepted
// one is a real address with the exact port the hex named, and the decode is
// deterministic.
func FuzzParseHexAddrPort(f *testing.F) {
	for _, seed := range []string{
		"0100007F:1F90", // 127.0.0.1:8080
		"00000000:0000", // wildcard, filtered by the caller
		"FFFFFFFF:FFFF",
		"0100007F:1f90",
		"00000000000000000000000001000000:1F90", // ::1
		"00000000000000000000000000000000:0001",
		"0100007F:",
		":1F90",
		"",
		":",
		"::",
		"1:2:3",
		"0100007F:10000", // port past 16 bits
		"0100007F:FFFFF", // largest 16-bit port
		"0100007F:GGGG",  // not hex
		"0100007F: 1F90", // embedded space
		"0100007F:1F90 ", // trailing space
		"0100000G:1F90",  // not hex in the address
		"0100:1F90",      // 2 byte address
		"010000:1F90",    // 3 byte address
		"01000000:1F90",  // 5 byte address
		"0000000000000000000000000000000000:1F90", // 17 byte address
		"0100007F1F90",
		"\x00\x01\x7F:1F90",
		"0100007F:1f9",
		"-1:1F90",
		"+1:1F90",
		"0x10:1F90",
		"0100007F:ffff\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got, ok := parseHexAddrPort(s)
		again, againOK := parseHexAddrPort(s)
		if ok != againOK || got != again {
			t.Fatalf("decode is not deterministic: (%v,%v) then (%v,%v)",
				got, ok, again, againOK)
		}
		if !ok {
			// A rejected spelling must not leak a usable endpoint, or a
			// caller that only checks the boolean gets a wrong peer.
			if got != (netip.AddrPort{}) {
				t.Fatalf("rejected %q but returned %v", s, got)
			}
			return
		}
		if !got.Addr().IsValid() {
			t.Fatalf("accepted %q but the address is not valid: %v", s, got)
		}
		if got == (netip.AddrPort{}) {
			t.Fatalf("accepted %q but returned the zero endpoint", s)
		}
	})
}

// FuzzParseHexAddrPortRoundTrip encodes known endpoints into the kernel's
// byte-swapped hex spelling and checks they decode back to the same address
// and port. This is the pair assertion the raw-byte target cannot make: it
// proves the word swap is the right direction for every address width, not
// merely that nothing panics.
func FuzzParseHexAddrPortRoundTrip(f *testing.F) {
	for _, seed := range []string{"127.0.0.1:8080", "0.0.0.0:0", "255.255.255.255:65535", "[::1]:11434", "[fe80::1]:443"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ap, err := netip.ParseAddrPort(s)
		if err != nil {
			return
		}
		raw := ap.Addr().As16()
		word := raw[:]
		if ap.Addr().Is4() {
			word = raw[12:]
		}
		// Kernel spelling: each 32-bit word reversed, port in hex.
		enc := ""
		for i := 0; i+4 <= len(word); i += 4 {
			enc += hex.EncodeToString([]byte{word[i+3], word[i+2], word[i+1], word[i]})
		}
		enc += ":" + hex.EncodeToString([]byte{byte(ap.Port() >> 8), byte(ap.Port())})
		got, ok := parseHexAddrPort(enc)
		if !ok {
			t.Fatalf("rejected the kernel spelling of %q (%q)", s, enc)
		}
		want := netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		if got != want {
			t.Fatalf("%q encoded as %q decoded to %v, want %v", s, enc, got, want)
		}
	})
}

// FuzzParseLsofPeers drives the `lsof -FnP -n` reader with arbitrary output.
// The peer list decides whether a process counts as a connected agent, so a
// line that parses to a bogus endpoint relabels a running process. What must
// hold: no panic, every returned endpoint is valid and non-zero, the result
// is duplicate-free, and a second parse of the same bytes agrees.
func FuzzParseLsofPeers(f *testing.F) {
	for _, seed := range []string{
		"n127.0.0.1:52154->127.0.0.1:11434\n",
		"n127.0.0.1:52154->127.0.0.1:11434\nn127.0.0.1:52155->127.0.0.1:11434\n",
		"p1234\nn*:11434\nn127.0.0.1:52154->127.0.0.1:11434\n",
		"n[::1]:52154->[::1]:11434\n",
		"n127.0.0.1:52154->\n",
		"n->127.0.0.1:11434\n",
		"n->\n",
		"n",
		"nn->\n",
		"n127.0.0.1:99999->127.0.0.1:11434\n",
		"n127.0.0.1:0->127.0.0.1:11434\n",
		"n127.0.0.1:1->[::1]:11434\n",
		"nfoo->bar\n",
		"n\x00\xff->\x00",
		"n[::ffff:127.0.0.1]:1->127.0.0.1:2\n",
		"n 127.0.0.1:1->127.0.0.1:2\n",
		"",
		"\n\n\n",
		strings30Lines(),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, out string) {
		peers := parseLsofPeers(out)
		again := parseLsofPeers(out)
		if len(peers) != len(again) {
			t.Fatalf("parse is not deterministic: %d peers then %d", len(peers), len(again))
		}
		seen := map[netip.AddrPort]bool{}
		for i, ap := range peers {
			if !ap.Addr().IsValid() {
				t.Fatalf("peer %d of %q has an invalid address: %v", i, out, ap)
			}
			if ap == (netip.AddrPort{}) {
				t.Fatalf("peer %d of %q is the zero endpoint", i, out)
			}
			if seen[ap] {
				t.Fatalf("peer %d of %q repeats %v", i, out, ap)
			}
			seen[ap] = true
			if again[i] != ap {
				t.Fatalf("parse is not deterministic at %d: %v then %v", i, ap, again[i])
			}
		}
	})
}

// strings30Lines is a long, mostly-valid lsof body: enough repeated
// connections that a quadratic dedup would show up as a slow run.
func strings30Lines() string {
	s := ""
	for i := 0; i < 30; i++ {
		s += "p" + string(rune('a'+i)) + "\nn127.0.0.1:5000" + string(rune('0'+i%10)) + "->127.0.0.1:11434\n"
	}
	return s
}

// FuzzTCPTableFields drives tcpField and tcpInode, the two halves of the
// /proc/net/tcp[6] line reader readTCPTable feeds parseHexAddrPort. The
// table shape is a kernel convention, so a line that does not match it
// (a future column, a wrapped or truncated row) must degrade to "no such
// field / no such inode" rather than misaligning the inode column onto
// the remote address or a neighbouring field, which would attribute a
// peer to the wrong process. What must hold: tcpField returns exactly
// the n-th space/tab-delimited token (or nil past the end), tcpInode
// accepts only a plain decimal that fits a uint64 (an overflowing field
// must not wrap onto a wanted inode), and both are deterministic.
func FuzzTCPTableFields(f *testing.F) {
	for _, seed := range []string{
		"  17: 00000000000000000000000001000000:1F90 0000000000000000FFFF00000100007F:C1B4 01 00000000:00000000 00:00000000 00000000  1000        0 4823917 4 000000 100 0 0 10 0",
		"0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 12345 1 x",
		"",
		"   ",
		"\t\t",
		"single",
		"a b",
		"  sl  local_address rem_address   st tx_queue rx_queue",
		"9999999999999999999999999999999999 18446744073709551616 18446744073709551615",
		"1\x00\xff 2\xfe 3",
		strings.Repeat("x ", 64),
		strings.Repeat(" ", 100) + "field",
		"a\tb\tc\td\te\tf\tg\th\ti\tj",
		strings.Repeat("9", 10000),
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		if len(line) > 1<<20 {
			t.Skip()
		}
		var tokens [][]byte
		for i := 0; i < len(line); {
			for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
				i++
			}
			if i >= len(line) {
				break
			}
			start := i
			for i < len(line) && line[i] != ' ' && line[i] != '\t' {
				i++
			}
			tokens = append(tokens, line[start:i])
		}
		for _, n := range []int{0, 1, 2, 9, 10, 12, 32} {
			got := tcpField(line, n)
			if again := tcpField(line, n); !bytes.Equal(got, again) {
				t.Fatalf("tcpField(line, %d) is not deterministic: %q then %q", n, got, again)
			}
			if n >= len(tokens) {
				if got != nil {
					t.Fatalf("tcpField(line, %d) = %q, want nil past the last of %d tokens", n, got, len(tokens))
				}
				continue
			}
			if !bytes.Equal(got, tokens[n]) {
				t.Fatalf("tcpField(line, %d) = %q, want token %d %q", n, got, n, tokens[n])
			}
			v, ok := tcpInode(got)
			if ok {
				parsed, err := strconv.ParseUint(string(got), 10, 64)
				if err != nil || parsed != v {
					t.Fatalf("tcpInode(%q) = %d,true but ParseUint = %d,%v", got, v, parsed, err)
				}
				for _, c := range got {
					if c < '0' || c > '9' {
						t.Fatalf("tcpInode accepted non-decimal %q", got)
					}
				}
			} else if v != 0 {
				t.Fatalf("tcpInode(%q) refused but returned %d", got, v)
			}
			if v2, ok2 := tcpInode(got); v2 != v || ok2 != ok {
				t.Fatalf("tcpInode(%q) is not deterministic", got)
			}
		}
		v, ok := tcpInode(line)
		if ok {
			parsed, err := strconv.ParseUint(string(line), 10, 64)
			if err != nil || parsed != v {
				t.Fatalf("tcpInode(%q) = %d,true but ParseUint = %d,%v", line, v, parsed, err)
			}
		} else if v != 0 {
			t.Fatalf("tcpInode refused but returned %d", v)
		}
	})
}
