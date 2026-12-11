// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/maci0/toktop/internal/core"
)

// walkUpDirs calls read at each directory from path's own directory up to
// depth levels above it, nearest first, and returns what the first read that
// succeeds produced. It stops at the filesystem root. Every adapter whose
// session directory is recorded in a file somewhere above the transcript walks
// up to that file rather than assuming a fixed path; this is that walk, and
// read is where each one reads its own file or looks for its own marker, so a
// directory is read once and the walk costs one read per level it visits.
func walkUpDirs[T any](path string, depth int, read func(dir string) (T, bool)) (T, bool) {
	var zero T
	dir := filepath.Dir(path)
	for range depth {
		if v, ok := read(dir); ok {
			return v, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return zero, false
}

// readRootedCapped reads name out of dir through a root opened at dir, so a
// symlink beside the store cannot redirect the read elsewhere, and refuses
// anything longer than limit. These files are written by the agent and are
// read on every rescan: an unbounded read turns a padded file into memory
// held for the length of a poll, and a file past the limit is not one toktop
// can use in any case.
//
// The returned bytes have the UTF-8 BOM stripped. A missing file is
// fs.ErrNotExist; any other failure (unreadable, oversized) names the file,
// so a caller can tell "not there yet" from "there but unusable" instead of
// dropping the session silently for both.
func readRootedCapped(dir, name string, limit int64) ([]byte, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := r.Close(); cerr != nil {
			auditStoreLeak("store", filepath.Join(dir, name), cerr)
		}
	}()
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if cerr := f.Close(); cerr != nil && err == nil {
		// A Close on a network or FUSE mount is where a delayed read error
		// surfaces; returning the bytes anyway would present a possibly
		// truncated read as a complete one, which the callers audit and
		// retry on the next poll when it is reported instead.
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: over %d bytes", filepath.Join(dir, name), limit)
	}
	return bytes.TrimPrefix(b, utf8BOM), nil
}

// indexReadState latches present-but-unreadable attribution files (agy
// indexes, gemini .project_root, kimi state.json, kimi store listing), so a
// corrupt or permission-denied file is reported once per outage rather than
// silently dropping every session it names on every poll, and rather than
// one line per poll. Bounded like the sqlite store latch (sqlite.go): a
// churn of project directories must not grow it without limit.
var indexReadState = struct {
	sync.Mutex
	failed map[string]bool
	order  []string
}{failed: map[string]bool{}}

const maxIndexReads = 256

// auditIndexRead records a file that exists but could not be used. A missing
// file is the ordinary "agent has not written it yet" and stays silent; the
// caller clears the latch with noteIndexReadOK on a successful read, so a
// repaired file is distinguishable from one that never failed.
func auditIndexRead(path string, err error) {
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return
	}
	indexReadState.Lock()
	if indexReadState.failed[path] {
		indexReadState.Unlock()
		return
	}
	indexReadState.failed[path] = true
	indexReadState.order = append(indexReadState.order, path)
	for len(indexReadState.order) > maxIndexReads {
		delete(indexReadState.failed, indexReadState.order[0])
		indexReadState.order = slices.Delete(indexReadState.order, 0, 1)
	}
	indexReadState.Unlock()
	auditLogger().Warn("agent usage attribution file unreadable; sessions it names are not counted until it reads again",
		"path", redactStorePath(path),
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

func noteIndexReadOK(path string) {
	indexReadState.Lock()
	defer indexReadState.Unlock()
	delete(indexReadState.failed, path)
}
