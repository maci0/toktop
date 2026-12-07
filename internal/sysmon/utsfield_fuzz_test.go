//go:build linux || darwin

package sysmon

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzKernelTextUtsField throws arbitrary bytes at the kernel/firmware text
// boundary. utsField reads a Utsname char array and kernelText the
// device-tree model, /proc/cpuinfo values and module versions: none is
// required to hold valid UTF-8, and every result reaches the system panel,
// which measures it as text. What must hold for every input: the result is
// well-formed text, a field stops at its NUL padding, valid input survives
// byte for byte, and reading the result again changes nothing, so the same
// bytes cannot render differently from one poll to the next.
func FuzzKernelTextUtsField(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(""),
		[]byte("6.1.0-18-amd64\x00\x00\x00padding"),
		[]byte("6.10.11-arch1-1"),
		[]byte("\x00"),
		[]byte("\x00after nul"),
		[]byte("unterminated has no nul"),
		[]byte("caf\xe9\x00"),
		[]byte("caf\xc3"),
		[]byte("\xff\xfe\x00tail"),
		[]byte("\x80\x80\x80"),
		[]byte("a\x80\x80b\x00"),
		[]byte("Raspberry Pi 4 Model B\x00\x00"),
		[]byte("\xed\xa0\x80"),
		[]byte("\xc0\x80overlong\x00"),
		[]byte("日本語のモデル\x00裏"),
		[]byte("\xf0\x9f\x98\x80\x00"),
		[]byte("\xf0\x9f\x98"),
		[]byte(strings.Repeat("a", 65)),
		[]byte(strings.Repeat("\x00", 65)),
		[]byte("a\x00b\x00c"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		got := kernelText(data)
		if !utf8.ValidString(got) {
			t.Fatalf("kernelText(%q) = %q, want valid UTF-8", data, got)
		}
		if again := kernelText([]byte(got)); again != got {
			t.Fatalf("kernelText is not idempotent: %q -> %q -> %q", data, got, again)
		}
		if again := kernelText(data); again != got {
			t.Fatalf("kernelText(%q) is not deterministic", data)
		}
		if utf8.Valid(data) && got != string(data) {
			t.Fatalf("kernelText(%q) = %q, valid input must survive byte for byte", data, got)
		}

		field := utsField(data)
		if !utf8.ValidString(field) {
			t.Fatalf("utsField(%q) = %q, want valid UTF-8", data, field)
		}
		if strings.ContainsRune(field, 0) {
			t.Fatalf("utsField(%q) = %q, NUL padding survived", data, field)
		}
		if again := utsField([]byte(field)); again != field {
			t.Fatalf("utsField is not idempotent: %q -> %q -> %q", data, field, again)
		}
		if again := utsField(data); again != field {
			t.Fatalf("utsField(%q) is not deterministic", data)
		}
		// With no NUL the field is the whole array, so the two readers
		// must agree; for valid input the field is exactly the bytes
		// before the first NUL, padding and all discarded.
		if !bytes.ContainsRune(data, 0) && field != got {
			t.Fatalf("utsField(%q) = %q, kernelText = %q, want agreement", data, field, got)
		}
		if utf8.Valid(data) {
			want := data
			if at := bytes.IndexByte(data, 0); at >= 0 {
				want = data[:at]
			}
			if field != string(want) {
				t.Fatalf("utsField(%q) = %q, want the pre-NUL prefix %q", data, field, want)
			}
		}
	})
}
