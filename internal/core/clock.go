package core

import (
	"sync"
	"time"
)

// Clock is a swappable instant source: the wall clock in production, a
// seeded clock in a replay. Nil restores time.Now. Reads copy the func
// under the lock and call it outside, so a caller-supplied clock may
// re-enter the package that holds it.
type Clock struct {
	mu sync.RWMutex
	fn func() time.Time
}

// NewClock returns a Clock on the wall clock.
func NewClock() *Clock { return &Clock{fn: time.Now} }

// Set replaces the clock's instant source; nil restores the wall clock.
func (c *Clock) Set(fn func() time.Time) {
	if fn == nil {
		fn = time.Now
	}
	c.mu.Lock()
	c.fn = fn
	c.mu.Unlock()
}

// Now calls the installed instant source outside the lock.
func (c *Clock) Now() time.Time {
	c.mu.RLock()
	fn := c.fn
	c.mu.RUnlock()
	return fn()
}
