// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"sync"

	"github.com/maci0/toktop/internal/core"
)

// auditStoreLeak records a store handle the kernel did not take back. It is a
// separate latch from the read outage because it is a different failure with a
// different blast radius: nothing is unreadable, and the cost is one descriptor
// per poll for as long as the process runs. The store is named for the same
// reason a read failure names it, since nothing else does.
func auditStoreLeak(agent, path string, err error) {
	if !markStoreFailed("leak\x00" + storeReadKey(agent, path)) {
		return
	}
	auditLogger().Warn("agent usage store handle not closed",
		"agent", agent,
		"path", redactStorePath(path),
		"error", redactStorePath(core.Snippet([]byte(err.Error()))))
}

// markStoreFailed latches one store's failure and reports whether this call
// opened the outage, so the caller logs a line once per outage. The lookup, the
// write and the eviction sweep run under one lock: a caller that released the
// lock between finding the latch and writing it could be holding an entry the
// sweep has since evicted, and the next failure of that store would then find
// a fresh latch and log the same outage again.
func markStoreFailed(key string) (first bool) {
	storeReadState.Lock()
	defer storeReadState.Unlock()
	r := storeReadForLocked(key)
	first = !r.failed
	r.failed = true
	return first
}

// storeReadState records which stores are currently failing, so a store that
// does exist and will not read is reported once per outage rather than once
// per poll. The read runs several times a second, and a corrupt page or a
// database under continuous write fails every time, so an unlatched line is
// terminal spam for as long as the dashboard runs and unbounded growth for a
// host that redirects its log.
//
// The table is capped, not merely reasoned about. A project-local store is
// found by walking up from the agent's working directory, so the key set is
// every project an agent has ever run in, not every project on disk: a
// dashboard left running across a churn of worktrees, containers and scratch
// checkouts accumulates a row for a directory that is long gone, and nothing
// read ever names it again. The count cap is the same trade the collector's id
// ledger makes, in the same shape: an evicted store is a store that has failed
// once and stayed quiet since, and its next failure is a new outage to report
// anyway.
var storeReadState = struct {
	sync.Mutex
	states map[string]*storeRead
	order  []string // the same keys in insertion order, oldest first
}{states: map[string]*storeRead{}}

// maxStoreReads bounds the latch table. Real usage is a handful of agents in
// a handful of projects; the cap only bites on a host churning project
// directories faster than any of them recovers.
const maxStoreReads = 256

type storeRead struct {
	failed bool
}

func storeReadKey(agent, path string) string { return agent + "\x00" + path }

// storeReadForLocked returns the latch for one store, recording its first
// sighting so the order carries every live key. An eviction drops the oldest
// key that is not currently failing rather than the entry the caller is about
// to touch, so a store at the cap keeps its own latch. Caller holds
// storeReadState.
func storeReadForLocked(key string) *storeRead {
	if r, ok := storeReadState.states[key]; ok {
		return r
	}
	r := &storeRead{}
	storeReadState.states[key] = r
	storeReadState.order = append(storeReadState.order, key)
	// The index the key just appended sits at, so the sweep below cannot pick
	// it. Its latch is the one being handed out: evicting it would return a
	// *storeRead no longer in the table, and every later failure of the same
	// store would miss the latch, read as a new outage, and log the same line
	// again for as long as the store stays broken.
	held := len(storeReadState.order) - 1
	for len(storeReadState.order) > maxStoreReads {
		held = evictStoreReadLocked(held)
	}
	return r
}

// evictStoreReadLocked drops one key from the latch table, the oldest one
// whose latch is not set. A store that has failed once and stayed quiet since
// is the entry the cap exists to reclaim, and it is the only one whose loss
// costs nothing: its next failure is a new outage to report anyway.
//
// A store that is still failing is the entry that must survive, because the
// whole point of the latch is to hold it for the length of the outage. The
// oldest key alone is not safe to drop when the table is churning: a host
// running many agent projects accumulates keys for directories that are long
// gone, and one sweep through them evicts the latch of the store that is
// failing right now, whose next poll then reads as a new outage and logs the
// same line again. Every other key in the table is either failing too or has
// nothing to lose, so the oldest is the fallback when there is no quiet one.
//
// held is the index of the caller's own key, appended before this runs and
// never a candidate. A table where every other key is still failing has no
// quiet one to drop, and the entry that must not be lost is the one the caller
// is holding, so the oldest of the rest is taken: without the exclusion a full
// table of failing stores evicted the caller's key instead, leaving a latch
// that is in no table and a cap the sweep can no longer bring back under.
//
// The index the caller passed back is the one the drop left its key at, so a
// second sweep in the same call still excludes the caller's key: a drop above
// it shifts the key down one place, and a sweep that reuses the old index
// excludes whatever moved into it.
func evictStoreReadLocked(held int) int {
	drop := -1
	for i, key := range storeReadState.order {
		if i != held && !storeReadState.states[key].failed {
			drop = i
			break
		}
	}
	if drop < 0 {
		for i := range storeReadState.order {
			if i != held {
				drop = i
				break
			}
		}
	}
	key := storeReadState.order[drop]
	delete(storeReadState.states, key)
	storeReadState.order = append(storeReadState.order[:drop], storeReadState.order[drop+1:]...)
	// The caller's key shifted down with everything above the drop.
	if drop < held {
		held--
	}
	return held
}
