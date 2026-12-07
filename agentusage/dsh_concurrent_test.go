// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"bytes"
	"sync"
	"testing"
)

// decodeZstdPrefix runs on every dsh watcher's poll goroutine and shares one
// package decoder. Concurrent DecodeAll on that decoder corrupts output, so
// concurrent callers must each get exactly the frame they passed in.
func TestDecodeZstdPrefixConcurrent(t *testing.T) {
	plain := []byte(`{"type":"assistant/chunk","data":{}}` + "\n")
	src := zstdFrame(t, string(plain))

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 50 {
				got, n, err := decodeZstdPrefix(src)
				if err != nil {
					t.Errorf("decodeZstdPrefix: %v", err)
					return
				}
				if n != len(src) || !bytes.Equal(got, plain) {
					t.Errorf("decoded %q (%d bytes), want %q (%d bytes)", got, n, plain, len(src))
					return
				}
			}
		})
	}
	wg.Wait()
}
