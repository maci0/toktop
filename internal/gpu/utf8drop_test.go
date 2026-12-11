package gpu

import (
	"bytes"
	"testing"
	"unicode/utf8"
)

// utf8DropWriter drops ill-formed bytes (a Windows vendor CLI's stderr
// inherits the console code page, so an OEM accent arrives as a raw byte
// such as 0xE9) instead of forwarding them to the audit line, and holds a
// multi-byte sequence split across two writes until it completes rather
// than dropping its first half.
func TestUTF8DropWriter(t *testing.T) {
	var buf bytes.Buffer
	w := &utf8DropWriter{w: &buf}
	// "café" with the é in raw OEM bytes, then a valid split sequence.
	if _, err := w.Write([]byte("caf\xe9 failed")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("caf\xc3")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("\xa9 ok")); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if !utf8.ValidString(got) {
		t.Errorf("forwarded %q is not valid UTF-8", got)
	}
	if want := "caf failedcafé ok"; got != want {
		t.Errorf("forwarded %q, want %q", got, want)
	}
}

func TestTrailingUTF8Prefix(t *testing.T) {
	cases := []struct {
		in   []byte
		want int
	}{
		{[]byte("abc"), 0},
		{[]byte("caf\xc3"), 1},
		{[]byte("caf\xc3\xa9"), 0},
		{[]byte("x\xe2\x82"), 2},
		{[]byte("x\xf0\x9f\x98"), 3},
		{[]byte("x\xf0\x9f\x98\x80"), 0},
		{[]byte("x\xe9"), 1},      // lead byte at end: may complete next write, hold it
		{[]byte("caf\xe9 "), 0},   // OEM byte before ASCII: ill-formed, drop it
		{[]byte("x\x80\x80"), 0},  // stray continuations
		{[]byte("x\xc3("), 0},     // lead + ASCII: ill-formed
		{[]byte("x\xe2\x82("), 0}, // lead + continuation + ASCII: ill-formed
	}
	for _, c := range cases {
		if got := trailingUTF8Prefix(c.in); got != c.want {
			t.Errorf("trailingUTF8Prefix(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}
