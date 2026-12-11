// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"bufio"
	"bytes"
)

// utf8BOM is the UTF-8 byte-order mark every JSON stream here skips before
// decoding. encoding/json rejects it as an invalid leading character, so a
// Windows-hosted engine or editor that prefixes its output with a BOM would
// otherwise fail every decode. One spelling, because the three stream
// readers (provider poll, provider discovery, ingest POST) use the same
// ruling and a fourth copy would drift from the other three.
var utf8BOM = []byte{0xef, 0xbb, 0xbf}

// SkipUTF8BOM discards one leading UTF-8 BOM from br when present. A Peek
// short of three bytes (a shorter than BOM body, or an unreadable one) is
// left for the decoder to report, the same error the first Decode would
// produce from the same bytes.
func SkipUTF8BOM(br *bufio.Reader) {
	if lead, _ := br.Peek(len(utf8BOM)); bytes.Equal(lead, utf8BOM) {
		_, _ = br.Discard(len(utf8BOM))
	}
}
