// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"
	"time"
)

// Ticker is the timing source one background loop waits on. C is the channel
// the loop selects on; Stop releases whatever paces it.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Pacer produces the Ticker a background loop runs on. WallPacer is
// production time. A simulation supplies its own, so a loop's schedule is a
// function of the timeline the driver stepped rather than of wall-clock time
// and the OS scheduler: with the clock injection SetNow takes, a pacer and an
// instant are the two halves that make a whole run replayable.
type Pacer interface {
	New(d time.Duration) Ticker
}

// WallPacer paces loops on wall-clock time.
var WallPacer Pacer = wallPacer{}

type wallPacer struct{}

// New wraps time.NewTicker, whose one-slot channel is what makes a pass that
// runs long fire the next tick straight away instead of shifting the whole
// schedule by however long it took. A non-positive duration is one second,
// the substitution TickWith and every loop constructor make: time.NewTicker
// panics on it, and a direct caller (demo's Run on a literal source) reaches
// here without passing through either.
func (wallPacer) New(d time.Duration) Ticker {
	if d <= 0 {
		d = time.Second
	}
	return wallTicker{t: time.NewTicker(d)}
}

type wallTicker struct{ t *time.Ticker }

func (w wallTicker) C() <-chan time.Time { return w.t.C }
func (w wallTicker) Stop()               { w.t.Stop() }

// VirtualPacer paces loops on a simulated timeline. The tickers it hands out
// fire when the driver fires them and never on their own, so a run's schedule
// is the step sequence and nothing else. Use it with a clock injected through
// the SetNow each package already takes: a loop whose frames are stamped by
// the driver and whose passes are fired by the driver replays exactly.
type VirtualPacer struct {
	// mu guards tickers; listed first so the lock a reader looks for is
	// beside the slice it guards, before the methods below.
	mu      sync.Mutex
	tickers []*virtualTicker
}

type virtualTicker struct {
	c       chan time.Time
	mu      sync.Mutex
	p       *VirtualPacer
	stopped bool
}

// NewVirtualPacer returns a pacer whose tickers stay silent until the driver
// fires them.
func NewVirtualPacer() *VirtualPacer { return &VirtualPacer{} }

// New registers a ticker with the pacer, so a later Fire reaches it. The
// interval is the driver's to apply: Fire decides when a tick lands, so a
// ticker that kept it would only be a second source of schedule.
func (p *VirtualPacer) New(time.Duration) Ticker {
	t := &virtualTicker{p: p, c: make(chan time.Time, 1)}
	p.mu.Lock()
	p.tickers = append(p.tickers, t)
	p.mu.Unlock()
	return t
}

// Fire hands one tick, stamped at, to every live ticker. A tick whose channel
// already holds one is dropped: a wall-clock ticker coalesces the same way
// when a pass runs long, and the pending tick stands for both.
func (p *VirtualPacer) Fire(at time.Time) {
	p.mu.Lock()
	live := slices.Clone(p.tickers)
	p.mu.Unlock()
	for _, t := range live {
		t.fire(at)
	}
}

// Live reports how many tickers are registered right now. A loop that
// registers its ticker on the goroutine it starts registers late, so a tick
// fired before that is gone the way a wall-clock tick before time.NewTicker
// was. A driver waits for the count rather than sleeping past the race.
func (p *VirtualPacer) Live() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.tickers)
}

func (t *virtualTicker) C() <-chan time.Time { return t.c }

// Stop deregisters the ticker. Its channel is left open on purpose: a closed
// one would make the loop's select return at once and spin.
func (t *virtualTicker) Stop() {
	t.mu.Lock()
	t.stopped = true
	t.mu.Unlock()
	t.p.drop(t)
}

func (t *virtualTicker) fire(at time.Time) {
	t.mu.Lock()
	stopped := t.stopped
	t.mu.Unlock()
	if stopped {
		return
	}
	select {
	case t.c <- at:
	default:
	}
}

// drop unregisters a stopped ticker.
func (p *VirtualPacer) drop(t *virtualTicker) {
	p.mu.Lock()
	p.tickers = slices.DeleteFunc(p.tickers, func(x *virtualTicker) bool { return x == t })
	p.mu.Unlock()
}

// Tick runs one background loop until ctx is done, calling warm once up front
// and refresh on every tick. It returns a channel closed once the loop has
// returned, so a caller that must not outlive it can join.
//
// The first call is not deferred to the first tick. A manual probe should put
// a request on the wire when the dashboard comes up, not one interval later,
// and the host-vitals poller warms its cache before the first frame reads it.
// Where the two passes are the same function it is passed twice: the process
// table has no cache to warm, and a second helper for that case would be the
// same loop written again.
//
// The loop is paced by wall-clock time. TickWith is this loop on a caller-
// supplied pacer, for a run whose passes a driver steps.
func Tick(ctx context.Context, every time.Duration, warm, refresh func()) <-chan struct{} {
	return TickWith(ctx, WallPacer, every, warm, refresh)
}

// TickWith is Tick on a supplied pacer. The pass order, the warm call and the
// join channel are Tick's; only the timing source differs, so the same loop
// body runs in production and under a driver.
//
// A nil pacer is the wall clock and a non-positive interval is one second,
// the same substitutions every loop's own constructor makes: a zero-value
// owner whose pace was never set (or a caller that forwards one unchecked)
// must not panic inside the recovered goroutine on a nil interface call, or
// on time.NewTicker with a non-positive duration, and die before warm runs.
func TickWith(ctx context.Context, p Pacer, every time.Duration, warm, refresh func()) <-chan struct{} {
	if p == nil {
		p = WallPacer
	}
	if every <= 0 {
		every = time.Second
	}
	done := make(chan struct{})
	go func() {
		// A panic in a pass kills the loop's goroutine, and with it every
		// loop sharing this entry point (collector emit, sys/proc pollers,
		// probe cadence) — the process dies with only a runtime trace on
		// stderr under the alt screen. Recover and audit it like the ingest
		// handler does, then close done so a waiter is not parked forever.
		// ErrAbortHandler is the net/http sentinel a handler panics with to
		// abort a connection silently; re-panicking it preserves that
		// contract for any handler-driven pass.
		defer close(done)
		defer func() {
			if recov := recover(); recov != nil {
				if recov == http.ErrAbortHandler {
					panic(recov)
				}
				slog.Default().Error("toktop: background loop panic",
					"error", Snippet([]byte(RedactHome(fmt.Sprintf("panic: %v", recov)))),
					// Capped like the ingest stack: a panic line must
					// not carry the build machine's home or an
					// unbounded multiline dump into a pasted report.
					// ClampField alone keeps newlines (the ingest
					// Field fold collapses them), so the dump stays
					// readable and the slog text handler quotes the
					// attribute as one value.
					"stack", ClampField(RedactHome(string(debug.Stack())), 2048))
			}
		}()
		t := p.New(every)
		defer t.Stop()
		warm()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C():
				if ctx.Err() != nil {
					return
				}
				refresh()
			}
		}
	}()
	return done
}
