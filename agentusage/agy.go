// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// agy (Antigravity CLI) appends one step per line to transcript.jsonl at
// ~/.gemini/antigravity-cli/brain/<conversation-id>/.system_generated/logs/.
// A step carries step_index, source, type and content. It does not name the
// working directory or, usually, any tokens. A step that carries a tokens
// object or usageMetadata is counted; every other step contributes nothing.
//
// The workspace is recorded in two indexes at the store root, never on the
// step. history.jsonl is one line per event, with conversationId and
// workspace, and the last line for an id wins. cache/last_conversations.json
// maps a workspace to its current conversation id, including conversations
// the history log never names. The brain/<id> directory is looked up in
// history first, then in last_conversations. A conversation neither index
// has mentioned yet is left undecided and retried: refusing it would drop a
// usage step that arrives after the index.

const (
	agyHistoryFile = "history.jsonl"
	agyLastDir     = "cache"
	agyLastFile    = "last_conversations.json"
)

// agyHistoryDepth is how far above a transcript the store root can sit.
// brain/<id>/.system_generated/logs is four levels.
const agyHistoryDepth = 8

// agySessionCwd is the workspace either index records for the conversation
// whose transcript this path is. ok is false when neither index names this
// conversation yet.
func agySessionCwd(path string) (string, bool) {
	id := agyConversationID(path)
	if id == "" {
		return "", false
	}
	root := agyStoreRoot(path)
	if root == "" {
		return "", false
	}
	ids, ok := agyIndex(root)
	if !ok {
		return "", false
	}
	ws := ids[id]
	if ws == "" {
		return "", false
	}
	return ws, true
}

// agyConversationID is the brain/<id> directory a transcript lives under.
func agyConversationID(path string) string {
	dir, ok := walkUpDirs(path, agyHistoryDepth, func(dir string) (string, bool) {
		return dir, filepath.Base(filepath.Dir(dir)) == "brain"
	})
	if !ok {
		return ""
	}
	id := filepath.Base(dir)
	if id == "" || id == "." || id == string(filepath.Separator) {
		return ""
	}
	return id
}

// agyStoreRoot is the directory that holds history.jsonl or
// cache/last_conversations.json above this transcript.
func agyStoreRoot(path string) string {
	root, _ := walkUpDirs(path, agyHistoryDepth, func(dir string) (string, bool) {
		return dir, agyHasIndex(dir)
	})
	return root
}

func agyHasIndex(dir string) bool {
	if st, err := os.Stat(filepath.Join(dir, agyHistoryFile)); err == nil && !st.IsDir() {
		return true
	}
	st, err := os.Stat(filepath.Join(dir, agyLastDir, agyLastFile))
	return err == nil && !st.IsDir()
}

type agyStamp struct {
	size  int64
	mtime int64
	ok    bool
}

type agyHist struct {
	root string
	hist agyStamp
	last agyStamp
	ids  map[string]string
}

var (
	agyHistMu    sync.Mutex
	agyHistCache agyHist
)

func agyFileStamp(path string) agyStamp {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return agyStamp{}
	}
	return agyStamp{size: st.Size(), mtime: st.ModTime().UnixNano(), ok: true}
}

// agyIndex maps a conversation id to the workspace that owns it. A line in
// history.jsonl wins when last_conversations.json names the same id. A file
// that is present but cannot be read is left out of the cache, so the next
// poll tries it again. ok is false when neither index could be read.
func agyIndex(root string) (map[string]string, bool) {
	histPath := filepath.Join(root, agyHistoryFile)
	lastPath := filepath.Join(root, agyLastDir, agyLastFile)
	hs, ls := agyFileStamp(histPath), agyFileStamp(lastPath)
	agyHistMu.Lock()
	c := agyHistCache
	agyHistMu.Unlock()
	if SameDir(c.root, root) && c.hist == hs && c.last == ls && c.ids != nil {
		return c.ids, true
	}
	// The two loads below read up to agyIndexCap each and can block in the kernel
	// on a stalled mount. They run with agyHistMu released, so one slow store
	// cannot stall attribution for every other agy agent in the process. A
	// concurrent miss on the same root re-reads rather than waits: the cache is
	// single-entry, and a stamp that changed under us must not be served from a
	// half-built map.
	ids := map[string]string{}
	failed := false
	if hs.ok {
		loaded, ok := loadAgyHistory(histPath)
		if !ok {
			failed = true
		} else {
			for id, ws := range loaded {
				ids[id] = ws
			}
		}
	}
	if ls.ok {
		loaded, ok := loadAgyLast(lastPath)
		if !ok {
			failed = true
		} else {
			for id, ws := range loaded {
				if _, seen := ids[id]; !seen {
					ids[id] = ws
				}
			}
		}
	}
	if !hs.ok && !ls.ok {
		return nil, false
	}
	if !failed {
		// ids is published whole and never mutated after this point, so a reader
		// that takes it under the lock holds the same map forever.
		agyHistMu.Lock()
		agyHistCache = agyHist{root: root, hist: hs, last: ls, ids: ids}
		agyHistMu.Unlock()
	}
	return ids, true
}

// agyIndexCap bounds an index read. The history file is one line per prompt,
// and past this it is no longer a history this package will scan on a poll.
const agyIndexCap = 32 << 20

// agyHistoryLineMax bounds one conversation record. bufio.Scanner aborts on
// ErrTooLong rather than skipping the line, so a single oversized record ends
// the index read and reports the whole file unreadable.
const agyHistoryLineMax = 1 << 20

// openAgyFile opens path through a root at its own directory, so a symlink
// beside the store cannot redirect the read somewhere else. The root is
// returned for the caller to close alongside the file. The error is kept:
// a missing index is ordinary, a present-but-unreadable one is reported by
// the caller (auditIndexRead) instead of reading as an idle agent.
func openAgyFile(path string) (*os.Root, *os.File, error) {
	r, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, nil, err
	}
	f, err := r.Open(filepath.Base(path))
	if err != nil {
		r.Close()
		return nil, nil, err
	}
	return r, f, nil
}

func loadAgyHistory(path string) (map[string]string, bool) {
	r, f, err := openAgyFile(path)
	if err != nil {
		auditIndexRead(path, err)
		return nil, false
	}
	sc := bufio.NewScanner(io.LimitReader(f, agyIndexCap))
	sc.Buffer(make([]byte, 0, appendReaderBytes), agyHistoryLineMax)
	ids := map[string]string{}
	for sc.Scan() {
		line := bytes.TrimSpace(bytes.TrimPrefix(sc.Bytes(), utf8BOM))
		if len(line) == 0 {
			continue
		}
		var rec struct {
			ConversationID string `json:"conversationId"`
			Workspace      string `json:"workspace"`
		}
		if err := json.Unmarshal(line, &rec); err != nil || rec.ConversationID == "" || rec.Workspace == "" {
			continue
		}
		ids[rec.ConversationID] = rec.Workspace
	}
	if err := sc.Err(); err != nil {
		auditIndexRead(path, err)
		f.Close()
		r.Close()
		return nil, false
	}
	// A Close on a network or FUSE mount is where a delayed read error
	// surfaces; an index read short by that error would drop the ids at
	// the end and attribute the rest as if whole, so a close failure is
	// an unreadable index, audited like a scan failure. Both closes run:
	// skipping the root's on a file failure would leak it on this path.
	if cerr := f.Close(); cerr != nil {
		auditIndexRead(path, cerr)
		r.Close()
		return nil, false
	}
	if cerr := r.Close(); cerr != nil {
		auditIndexRead(path, cerr)
		return nil, false
	}
	noteIndexReadOK(path)
	return ids, true
}

// loadAgyLast inverts cache/last_conversations.json, workspace path to
// conversation id, into conversation id to workspace. Past agyIndexCap the
// JSON object is not parsed: a truncated object would drop the ids at the end,
// which are the ones this file is read for.
func loadAgyLast(path string) (map[string]string, bool) {
	r, f, err := openAgyFile(path)
	if err != nil {
		auditIndexRead(path, err)
		return nil, false
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(f, agyIndexCap+1))
	// A Close on a network or FUSE mount is where a delayed read error
	// surfaces; returning possibly truncated bytes would present a
	// partial index as a whole one, so a close failure is unreadable,
	// audited like a read failure (rooted.go's readRootedCapped rule).
	if cerr := f.Close(); cerr != nil && err == nil {
		err = cerr
	}
	if err != nil {
		auditIndexRead(path, err)
		return nil, false
	}
	if len(b) > agyIndexCap {
		auditIndexRead(path, fmt.Errorf("%s: over %d bytes", path, agyIndexCap))
		return nil, false
	}
	var raw map[string]string
	if err := json.Unmarshal(bytes.TrimPrefix(b, utf8BOM), &raw); err != nil {
		auditIndexRead(path, err)
		return nil, false
	}
	noteIndexReadOK(path)
	ids := make(map[string]string, len(raw))
	// Two workspaces can name the same conversation id, and only one of them
	// is recorded. Go randomizes map iteration, so ranging over raw would pick
	// that one at random and re-read the same file would attribute the
	// conversation to a different directory. The smallest workspace wins, the
	// same rule the JSONL walker applies to the competing keys of one record.
	workspaces := make([]string, 0, len(raw))
	for ws := range raw {
		workspaces = append(workspaces, ws)
	}
	slices.Sort(workspaces)
	for _, ws := range workspaces {
		id := raw[ws]
		if ws == "" || id == "" {
			continue
		}
		if _, seen := ids[id]; seen {
			continue
		}
		ids[id] = ws
	}
	return ids, true
}
