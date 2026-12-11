//go:build sqlite

package agentusage

import (
	"os"
	"path/filepath"
	"testing"
)

// crushDBPath is walked on the poll path for every watched directory, up to
// crushMaxWalkUp levels each, and the answer on a machine that never ran
// crush is "no store". This pins that answer's cost so the Lstat prefilter
// that answers it without opening descriptors cannot be undone silently.
//
// The absent proof is negative — the loop fails only if a store is found —
// so on its own it would also pass a walk that had stopped walking and
// answered "" at once. BenchmarkCrushDBPathPresent is the other half: it
// asserts the exact store path a present .crush/crush.db produces, so a
// walk that found nothing anywhere fails there instead of reading as a
// speed-up here. The absent tree is planted crushMaxWalkUp+4 levels deep
// so the bounded walk never leaves the tree: a stray store in an ancestor
// of the temporary directory (the /tmp/.crush a previous run left behind)
// cannot turn this figure into a fatal, or into a walk that ends early at
// a store the benchmark did not plant.
func BenchmarkCrushDBPathAbsent(b *testing.B) {
	dir := b.TempDir()
	deep := dir
	for range crushMaxWalkUp + 4 {
		deep = filepath.Join(deep, "sub")
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	var sink int
	for b.Loop() {
		p := crushDBPath(deep)
		if p != "" {
			b.Fatalf("a store appeared above a temporary tree: %s", p)
		}
		sink += len(p)
	}
	_ = sink
}

// BenchmarkCrushDBPathPresent is the positive half of
// BenchmarkCrushDBPathAbsent: one planted store, found from three levels
// down, must come back as exactly its own path on every iteration. The
// expected path resolves the project root's symlinks the way crushDBIn
// does, so the assertion is about which store was found, not about how
// this host spells its temporary directory.
func BenchmarkCrushDBPathPresent(b *testing.B) {
	dir := b.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".crush"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(crushDBRel)), nil, 0o644); err != nil {
		b.Fatal(err)
	}
	deep := filepath.Join(dir, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		b.Fatal(err)
	}
	want := dir
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		want = resolved
	}
	want = filepath.Join(want, filepath.FromSlash(crushDBRel))
	b.ReportAllocs()
	var sink int
	for b.Loop() {
		p := crushDBPath(deep)
		if p != want {
			b.Fatalf("crushDBPath below a planted store = %q, want %q: the walk did not find the store it was timed on", p, want)
		}
		sink += len(p)
	}
	_ = sink
}
