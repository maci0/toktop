// The agent event id ledger: which event ids a recorder has already stored,
// and for how long.
//
// It lives here because the two recorders of the same feed (the live
// collector and the demo source) have to answer a replayed POST identically,
// and the tier rule puts them on either side of a boundary neither may
// import across. Every core.AgentRecorder implementation holds one.

package core

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The dedup window for event ids, and its bounds.
//
// AgentHistoryLen caps what the feed displays, which is a poor stand-in for
// how long a replay has to stay recognizable: the ring holds roughly half a
// minute of a busy fleet's events, so a sender whose POST is retried after a
// lost response and a client-side backoff of a minute finds its ids already
// evicted and every line of the replay counted a second time. The horizon
// below is the retry window a sender may reasonably hold to.
//
// The count cap is what keeps the ledger bounded, and it is sized from the
// horizon rather than from the feed: it holds exactly the ids a fleet
// arriving at agentIDPeakRate events a second produces across the whole
// horizon. That is what makes the horizon the guarantee. A cap derived from
// the feed instead reaches first under load (a fleet averaging four events a
// second exhausted the old cap in thirteen of its fifteen minutes), and a
// replay inside the horizon was then stored a second time and counted twice.
// Past agentIDPeakRate the cap does bite before the horizon does, so the
// guarantee holds to the rate a dashboard actually sees, not to a rate no
// fleet reaches.
const (
	AgentIDHorizon   = 15 * time.Minute
	AgentIDLedgerMax = agentIDPeakRate * int(AgentIDHorizon/time.Second)

	// agentIDPeakRate is the busiest arrival the cap is sized for, in events
	// a second: a fleet of agents each finishing a turn every few seconds.
	agentIDPeakRate = 8
)

// agentIDEntry is one id and the instant it was recorded at, held in
// insertion order so the oldest is the one that falls out of the window.
type agentIDEntry struct {
	id string
	at time.Time
}

// AgentIDLedger remembers the event ids already stored, so a retried POST
// counts once for as long as the id is held: AgentIDHorizon after the first
// send, and no longer once the count cap has retired it under a fleet arriving
// faster than agentIDPeakRate. A sender that retries past the horizon, or a
// request re-sent to a recorder that has since restarted, is stored again. It
// is keyed on the instant the event was recorded, not on the event's own
// timestamp: a replay carries the sender's clock, and a forged or stale stamp
// must not decide how long its own duplicate is ignored.
//
// The zero value is ready to use. It is not safe for concurrent use; the
// recorder holding it owns the lock its other fields are under.
type AgentIDLedger struct {
	ids   map[string]time.Time
	order []agentIDEntry
}

// ledgerKey brings an event id to the one form the ledger keys on: NFC,
// ill-formed bytes dropped. Callers already store NFC ids (wireEventID and
// both recorders), but the ledger is the identity boundary: an id a future
// caller hands it decomposed must not split from the composed spelling the
// feed stored. Empty stays empty, so an id-less event derives before Add.
func ledgerKey(id string) string {
	if id == "" || !utf8.ValidString(id) {
		if id == "" {
			return ""
		}
		return norm.NFC.String(dropIllFormed(id))
	}
	if norm.NFC.IsNormalString(id) {
		return id
	}
	return norm.NFC.String(id)
}

// Seen reports whether id is still in the ledger, dropping first whatever the
// window has moved past. An id the horizon has retired is not a duplicate.
func (l *AgentIDLedger) Seen(id string, now time.Time) bool {
	l.forget(now.Add(-AgentIDHorizon))
	_, dup := l.ids[ledgerKey(id)]
	return dup
}

// Add records id as stored at now.
func (l *AgentIDLedger) Add(id string, now time.Time) {
	key := ledgerKey(id)
	if l.ids == nil {
		l.ids = make(map[string]time.Time)
	}
	l.ids[key] = now
	l.order = append(l.order, agentIDEntry{id: key, at: now})
	l.forget(now.Add(-AgentIDHorizon))
}

// Len is how many distinct ids the ledger holds.
func (l *AgentIDLedger) Len() int { return len(l.ids) }

// Tracked is how many entries the eviction order carries. Every Add runs the
// sweep, which retires an id's older record the moment the newer one lands, so
// the order holds one entry per held id: Tracked equals Len, and both are
// bounded by AgentIDLedgerMax.
func (l *AgentIDLedger) Tracked() int { return len(l.order) }

// Held reports whether id is in the ledger right now, without ageing anything
// out. It is for reading the ledger back, not for the dedup decision, which
// goes through Seen so a stale id is not read as a duplicate.
func (l *AgentIDLedger) Held(id string) bool {
	_, ok := l.ids[ledgerKey(id)]
	return ok
}

// forget drops the entries the window has moved past, then, if the count cap
// is still exceeded, the oldest ones. An entry is removed from the index only
// when it is still the occurrence that reached the front: a record superseded
// by a newer one of the same id no longer stands for it, and dropping it from
// the index would retire the record that replaced it.
func (l *AgentIDLedger) forget(cutoff time.Time) {
	for len(l.order) > 0 {
		front := l.order[0]
		// Sub, not After: the ledger stamps and the cutoff come off the
		// same clock, which in production carries a monotonic reading,
		// and After compares wall readings only. A forward clock step
		// would hold ids past the horizon (a replay counted as fresh),
		// and a backward step would retire them early (a replay counted
		// twice); Sub is the elapsed distance on either clock.
		if len(l.order) <= AgentIDLedgerMax && l.ids[front.id].Equal(front.at) && front.at.Sub(cutoff) > 0 {
			return
		}
		l.order = slices.Delete(l.order, 0, 1)
		if at, ok := l.ids[front.id]; ok && at.Equal(front.at) {
			delete(l.ids, front.id)
		}
	}
}

// DerivedAgentID is the dedup key for an event that carried no id of its
// own: a hash of everything the sender put in the event, so resending the
// same send lands on the same key and the ledger above answers it as the
// duplicate it is. It lives beside the ledger because both recorders of
// the feed must derive it identically, or a replay answered by the demo
// source would not match the live collector's key.
//
// Each text field is first brought to the stored form its producer writes
// (SingleLine, then ClampField to that field's cap, exactly as
// eventFromWire and AgentNameField do), and the hash writes a length
// prefix before every field. Both matter: a retry re-spelled NFD by the
// sender's platform ("cafe" + U+0301 for "café") is the same send the feed
// stored NFC, so hashing the raw spelling derived two keys for one event
// and the replay counted twice; and a NUL separator alone lets an agent
// "a\x00b" with model "c" collide with agent "a" and model "b\x00c", so a
// distinct turn was dropped as a duplicate. A length prefix cannot
// collide that way, whatever bytes a field holds.
//
// The event's own timestamp is part of the hash, and the arrival stamp is
// not: a retry after a lost response carries the sender's clock on both
// sends, while the instant this process stamps an unstamped event differs
// per attempt, so callers derive before any arrival stamp replaces a
// zero one. Two distinct turns with identical counts at the same sender
// instant — or with no sender stamp at all — collide here and the second
// is dropped; turns are orders of magnitude longer than that instant's
// resolution, and a sender that needs them distinguished can carry an id
// or an Idempotency-Key, both of which bypass this derivation. Retention
// is the ledger's: the horizon and count cap above, so the key set stays
// bounded.
func DerivedAgentID(ev AgentEvent) string {
	h := sha256.New()
	var lenBuf [binary.MaxVarintLen64]byte
	field := func(s string) {
		n := binary.PutUvarint(lenBuf[:], uint64(len(s)))
		h.Write(lenBuf[:n])
		h.Write([]byte(s))
	}
	num := func(n int64) { field(strconv.FormatInt(n, 10)) }
	// Agent through AgentNameField so the anonymous collapse and the
	// mixed-script fold agree with the stored name; the rest through the
	// same SingleLine+ClampField caps eventFromWire applies.
	field(AgentNameField(ev.Agent))
	field(ClampField(SingleLine(ev.Model), AgentModelMax))
	field(ClampField(SingleLine(ev.Kind), AgentKindMax))
	num(ev.PromptTokens)
	num(ev.OutputTokens)
	num(ev.ThinkingTokens)
	num(ev.Span.Nanoseconds())
	field(ClampField(SingleLine(ev.ViaEngine), AgentViaMax))
	field(ClampField(SingleLine(ev.Note), AgentNoteMax))
	field(strconv.FormatInt(ev.At.UnixNano(), 10))
	sum := h.Sum(nil)
	return "auto:" + hex.EncodeToString(sum[:16])
}
