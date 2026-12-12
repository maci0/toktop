// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSnapshotTranscriptCountsRewritesAndRejects pins the snapshot
// (parseFile) transcript path: a document rewritten in place rather than
// appended to is re-read from the start on each change, a rewrite naming
// another directory counts nothing, and a document past maxLineBytes is
// refused whole instead of truncated into a plausible reading. No adapter
// in the tree sets parseFile today, so without this test a regression in
// snapshotValue/readSnapshot -- the rewrite, the oversize refusal, the
// foreign-cwd refusal -- passes the suite while an agent adopting a
// snapshot store silently reports zero or another project's tokens. The
// readNew stamp is (mtime, size) and a same-length rewrite inside one
// filesystem timestamp tick is indistinguishable from untouched, so each
// write stamps a strictly later mtime explicitly.
func TestSnapshotTranscriptCountsRewritesAndRejects(t *testing.T) {
	store := withStore(t, "claude")
	work := t.TempDir()
	restore := installAdapter(t, "claude", func(ad *adapter) {
		ad.kind = perMessage
		ad.parse = parseGeneric
		ad.parseFile = parseGeneric
		ad.snapshot = true
		ad.sessionCwd = nil
	})
	defer restore()

	path := filepath.Join(store, "session.jsonl")
	mtime := time.Now()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		mtime = mtime.Add(time.Second)
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	doc := func(cwd string, out int) string {
		return fmt.Sprintf(`{"cwd":%s,"output_tokens":%d,"input_tokens":2,"thinking_tokens":1,"total_tokens":40}`, jsonPath(cwd), out)
	}

	w := Watch("claude", work, time.Now())
	if w == nil {
		t.Fatal("claude should be supported")
	}
	write(doc(work, 10))
	if s := w.Poll(); s.Output != 10 || s.Input != 2 || s.Thinking != 1 || s.Total != 40 {
		t.Fatalf("first snapshot = %+v, want output 10 input 2 thinking 1 total 40", s)
	}
	// A same-length rewrite is not an append: the new counters replace the
	// old reading rather than adding to it, so output 12, not 22.
	write(doc(work, 12))
	if s := w.Poll(); s.Output != 12 {
		t.Fatalf("same-length rewrite = %+v, want output 12 (replaced, not summed)", s)
	}
	// A document naming another directory belongs to another project.
	write(doc(t.TempDir(), 999))
	if s := w.Poll(); s.Output != 12 {
		t.Fatalf("foreign-cwd snapshot = %+v, want output still 12", s)
	}
	// One byte past the cap refuses the whole document: reading the first
	// maxLineBytes would credit a truncated prefix as a complete reading.
	write(strings.Repeat(" ", maxLineBytes+1) + doc(work, 77))
	if s := w.Poll(); s.Output != 12 {
		t.Fatalf("oversize snapshot = %+v, want output still 12 (refused whole)", s)
	}
	// The refusal leaves no stamp, so a valid rewrite afterwards is read.
	write(doc(work, 30))
	if s := w.Poll(); s.Output != 30 {
		t.Fatalf("snapshot after refusal = %+v, want output 30", s)
	}
}

// installAdapter swaps one registered adapter for the test and restores it
// in cleanup, so a test that needs a shape no shipped agent has (a snapshot
// transcript) does not leak its mutation into readers running after it.
func installAdapter(t *testing.T, name string, mutate func(*adapter)) func() {
	t.Helper()
	adaptersMu.Lock()
	orig, ok := adapters[name]
	if !ok {
		adaptersMu.Unlock()
		t.Fatalf("%s is not a registered agent", name)
	}
	ad := orig
	mutate(&ad)
	adapters[name] = ad
	adaptersMu.Unlock()
	return func() {
		adaptersMu.Lock()
		adapters[name] = orig
		adaptersMu.Unlock()
	}
}
