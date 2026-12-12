// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

//go:build sqlite

package agentusage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/core"

	_ "modernc.org/sqlite" // pure Go driver: no cgo, so cross-compilation still works
)

// registerSource makes an agent readable through a source instead of files.
// A zero tokenSource removes it, which is how the runtime switch turns one off.
func registerSource(tool string, s tokenSource) {
	sourcesMu.Lock()
	defer sourcesMu.Unlock()
	if !s.present() {
		delete(sources, tool)
		return
	}
	sources[tool] = s
}

const (
	// dbQueryTimeout bounds a single read against an agent database. The
	// dashboard polls several times a second; a hung or recovering store
	// must not freeze it. A timed-out read keeps the last sample.
	dbQueryTimeout = time.Second
	// dbBusyTimeout is how long a reader waits for a writer. Failing the
	// read keeps the last sample rather than inventing a zero.
	dbBusyTimeout = 250 * time.Millisecond
)

// readOnlyDSN builds the read-only URI DSN for a session database. SQLite
// parses file: URIs itself, so the three characters that carry URI syntax must
// travel percent-encoded inside the path, as its own documentation requires;
// anything else, Windows drive letters and separators included, passes through
// untouched. A raw % would fail the parse outright, and ? or # would end the
// filename early, either way reading nothing.
//
// The query parameters pin the connection so a live store cannot be written:
// mode=ro is the file-open flag, _query_only rejects write statements, and
// _defensive turns off the SQL-level knobs that can rewrite the file.
// _dqs=0 and trusted_schema=OFF disable double-quoted string literals and
// application functions in views and triggers, which _defensive does not.
// A short busy timeout waits out a writer instead of failing on the first lock.
func readOnlyDSN(path string) string {
	var b strings.Builder
	b.WriteString("file:")
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '%':
			b.WriteString("%25")
		case '?':
			b.WriteString("%3F")
		case '#':
			b.WriteString("%23")
		default:
			b.WriteByte(path[i])
		}
	}
	fmt.Fprintf(&b, "?mode=ro&_query_only=1&_busy_timeout=%d&_defensive=1&_dqs=0&_pragma=trusted_schema=OFF",
		dbBusyTimeout.Milliseconds())
	return b.String()
}

// storeConnMaxLifetime bounds how long a cached connection may serve reads
// against a foreign store before database/sql retires it and the next read
// opens a fresh one. The handle cache already validates the file identity on
// every claim, so this is not a correctness fence for a replaced store: it is
// the idle-connection cleanup for a store that stays at one path for the life
// of a dashboard left running for weeks. A connection retired here costs one
// reopen on the next poll (the openReady ping revalidates the new one); a
// connection never retired holds its page cache and its file descriptor
// against a store whose writer has long since checkpointed and closed.
const storeConnMaxLifetime = 30 * time.Minute

// openReadOnly opens a session database for a single short read. The pool is
// one connection: SQLite serializes writers, and this process never writes.
func openReadOnly(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if runtime.GOOS == "windows" {
		// SQLite's open handles deny deletion. Release them between reads
		// so the agent can replace or delete its database.
		db.SetMaxIdleConns(0)
	} else {
		db.SetMaxIdleConns(1)
	}
	db.SetConnMaxLifetime(storeConnMaxLifetime)
	return db, nil
}

// maxOpenStores bounds the open-handle table. The key set is the set of agent
// stores the running watchers read, which is one per project an agent has been
// started in, and a dashboard left running across a churn of worktrees grows it
// the way storeReadState does. The cap is the same trade for the same reason:
// an evicted handle is a store no watcher read recently, and its next read
// opens one.
const maxOpenStores = 32

// storeHandle is one open store and the file it was opened on. The identity
// rides along because the handle is now kept open across polls: a store the
// agent replaces (a fresh crush.db after a reinstall, a database rebuilt by a
// test) leaves the old handle reading an unlinked inode, and the dashboard
// would report the deleted store's numbers for as long as the process ran.
type storeHandle struct {
	db   *sql.DB
	path string
	fi   os.FileInfo
	// refs counts the reads currently holding this handle, and gone says the
	// table has dropped it. A dropped handle is closed by the release that
	// takes refs to zero, never by the drop itself: the handle is shared, and
	// closing it while a reader is between openStore and its query makes that
	// reader's query fail with "database is closed" for a reason the store
	// never had. Two drops reach the same handle while a read is on it: the
	// cache eviction that made room for a newer store, and closeStore after
	// the reader that lost the file replaced it.
	refs int
	gone bool
}

// openStores holds one read-only handle per store, so a poll that runs several
// times a second can reuse a connection. On Windows the pool stays cached
// but closes idle connections so the store can be replaced. Opening one is not
// cheap: SQLite parses the DSN, applies six connection parameters and prepares
// the statement, and a store holding a handful of sessions measures 132µs to
// open, query and close against 42µs to query on a handle already open, so
// re-opening costs three times the read it replaces, on a poll that runs every
// 250ms by default.
var openStores = struct {
	sync.Mutex
	byPath map[string]*storeHandle
	order  []string // the same keys, least-recently-claimed first
}{byPath: map[string]*storeHandle{}}

// openStore returns a read-only handle on the database at path, reusing the one
// already open on that exact file. The stat is what decides reuse: a path whose
// file is no longer the one the handle was opened on (same inode, same device)
// is a replaced store, and the old handle is dropped rather than served. A read
// that failed drops its handle through closeStore, so a corrupt page or a
// database left mid-recovery costs one poll rather than every poll after it.
// A store whose connection does not answer is reported here rather than
// cached, so the table holds only handles a query can run on.
//
// The returned handle is held for the caller: releaseStore hands it back, and
// until then it is not closed even if the table drops it. Caller must not hold
// openStores' lock, and must not close the *sql.DB itself.
func openStore(path string) (*storeHandle, error) {
	if h := claimCachedStore(path); h != nil {
		return h, nil
	}
	// The connection is established without the table's lock, because
	// establishing it is I/O: a store a writer holds waits out the busy
	// timeout, and every other watcher's open and release queues behind that
	// wait to reuse a handle it could have had for nothing.
	fi := statFile(path)
	db, err := openReady(path)
	if err != nil {
		return nil, err
	}
	openStores.Lock()
	defer openStores.Unlock()
	// A peer opened the same store while this one was connecting, or replaced
	// it, so the table is read again rather than trusted: two handles on one
	// path would keep two connections to it and evict each other.
	if h := claimCachedStoreLocked(path); h != nil {
		if cerr := db.Close(); cerr != nil {
			auditStoreLeak("store", path, cerr)
		}
		return h, nil
	}
	h := &storeHandle{db: db, path: path, fi: fi, refs: 1}
	key := DirKey(path)
	openStores.byPath[key] = h
	openStores.order = append(openStores.order, key)
	for len(openStores.order) > maxOpenStores {
		victim := openStores.order[0]
		openStores.order = slices.Delete(openStores.order, 0, 1)
		if h, ok := openStores.byPath[victim]; ok {
			delete(openStores.byPath, victim)
			dropStoreLocked(h)
		}
	}
	return h, nil
}

// claimCachedStore takes a reference on the handle open on the file now at
// path, reporting nil when the table holds none or holds one on a file the
// path has been replaced by. The dropped handle is closed by whoever released
// it, not here.
func claimCachedStore(path string) *storeHandle {
	openStores.Lock()
	defer openStores.Unlock()
	return claimCachedStoreLocked(path)
}

// claimCachedStoreLocked is claimCachedStore with the table's lock already
// held.
func claimCachedStoreLocked(path string) *storeHandle {
	key := DirKey(path)
	h, ok := openStores.byPath[key]
	if !ok {
		return nil
	}
	if sameFile(h.fi, statFile(path)) {
		h.refs++
		// A claim is a read: move the key to the newest end so the
		// eviction above drops the store no watcher read recently,
		// not the first store ever opened. Without the touch the
		// order is insertion order and a hot watcher loses its
		// handle to stores opened later and never read again,
		// paying a reopen on every poll after that.
		openStores.order = slices.DeleteFunc(openStores.order, func(k string) bool { return k == key })
		openStores.order = append(openStores.order, key)
		return h
	}
	delete(openStores.byPath, key)
	openStores.order = slices.DeleteFunc(openStores.order, func(k string) bool { return k == key })
	dropStoreLocked(h)
	return nil
}

// openReady opens a connection to the store at path and confirms it reads,
// which sql.Open on its own does not: it is lazy, so a path that is not there
// and a file that is not a database both open without an error and fail on the
// first query. Caching either one is a handle nothing can read, and the stat
// it carries is nil, so the read that fails drops it and the next poll builds
// another: an agent with no store at all (the common case for opencode) pays
// a failed open on every poll for the life of the dashboard. One ping settles
// it here, once per handle rather than once per poll.
func openReady(path string) (*sql.DB, error) {
	db, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), dbQueryTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		if cerr := db.Close(); cerr != nil {
			auditStoreLeak("store", path, cerr)
		}
		return nil, err
	}
	return db, nil
}

// dropStoreLocked takes a handle out of the table for good and closes it once
// the reads holding it are done. Caller holds openStores.
func dropStoreLocked(h *storeHandle) {
	h.gone = true
	if h.refs == 0 {
		closeStoreDB(h)
	}
}

// closeStoreDB closes a dropped handle's database, auditing a failure the way
// the root and file closes in crushDBIn are audited: the handle is gone from
// the table either way, so a close the kernel refused would otherwise leak
// one descriptor per poll with no line naming it. Caller holds openStores
// (via dropStoreLocked or releaseStore), so the audit must not take that lock
// itself; auditStoreLeak takes only storeReadState.
func closeStoreDB(h *storeHandle) {
	if h == nil || h.db == nil {
		return
	}
	if err := h.db.Close(); err != nil {
		auditStoreLeak("store", h.path, err)
	}
}

// releaseStore hands back the handle openStore returned. A handle still in the
// table stays cached for the next poll; one the table dropped is closed here,
// by the last read that was holding it.
func releaseStore(h *storeHandle) {
	if h == nil {
		return
	}
	openStores.Lock()
	defer openStores.Unlock()
	h.refs--
	if h.refs <= 0 && h.gone {
		h.refs = 0
		closeStoreDB(h)
	}
}

// closeStore drops the cached handle for path, and is what a caller calls after
// a read that failed: the handle is not the thing to keep alive once a read
// through it has gone wrong. A path with no cached handle is a no-op, since a
// read that never opened one has nothing to drop. A read still on that handle
// keeps it open until it releases it; the drop is what makes the close
// happen, not what performs it.
func closeStore(path string) {
	openStores.Lock()
	defer openStores.Unlock()
	key := DirKey(path)
	if h, ok := openStores.byPath[key]; ok {
		delete(openStores.byPath, key)
		openStores.order = slices.DeleteFunc(openStores.order, func(k string) bool { return k == key })
		dropStoreLocked(h)
	}
}

// statFile stats path, reporting a nil FileInfo for a failure. A store that is
// not there is a case the callers already handle, and a nil here fails
// sameFile, so the handle is replaced and the open that follows reports the
// absence with its own error.
func statFile(path string) os.FileInfo {
	if runtime.GOOS == "windows" {
		// os.Stat defers resolving the file ID until os.SameFile. Capture
		// it now so a later replacement cannot supply the cached ID.
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		fi, _ := f.Stat()
		return fi
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return fi
}

// sameFile reports whether two stats name the same file, with a missing stat
// on either side meaning they do not.
func sameFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b)
}

// storeAbsent reports whether a store that failed to read is simply not there.
// A machine without the agent installed has no database, and that is an answer
// rather than a fault worth a log line. Any other cause is not: a store that
// exists and cannot be read reports no usage forever, which reads on the
// dashboard exactly like an idle agent.
func storeAbsent(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// auditStoreRead records a read failure against a store that does exist. It
// names the agent and the store so the operator can tell a corrupt or
// permission-denied database from an idle agent, and keeps the driver's message
// as the cause rather than restating the failure without it. A store already
// recorded as failing adds nothing: the line naming the start of the outage
// said the reason, and every later poll would only repeat it.
func auditStoreRead(agent, path string, err error) {
	if !markStoreFailed(storeReadKey(agent, path)) {
		return
	}
	auditLogger().Warn("agent usage store read failed",
		"agent", agent,
		"path", redactStorePath(path),
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

// noteStoreReadOK clears a recorded outage, so a store that reads again is
// distinguishable on the log from one that never did, and a failure after it
// is reported as the new thing it is.
func noteStoreReadOK(agent, path string) {
	storeReadState.Lock()
	defer storeReadState.Unlock()
	if r, ok := storeReadState.states[storeReadKey(agent, path)]; ok {
		r.failed = false
	}
}
