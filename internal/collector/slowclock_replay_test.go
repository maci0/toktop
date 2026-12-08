package collector

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/provider"
)

// The slow-poll latch measures took on the collector clock, so a replay
// whose driver advances the clock inside Poll trips it by the timeline's
// own amount, not by how long the process happened to take. The provider
// here steps the clock by a fixed span before answering: two runs must
// latch identically, and a run whose clock never moves inside Poll must
// never latch, however long the wall clock took.
func TestSlowLatchFollowsInjectedClock(t *testing.T) {
	shrinkSlowPoll(t, 5*time.Millisecond)
	for _, step := range []time.Duration{0, 40 * time.Millisecond} {
		origin := time.Unix(1_700_000_000, 0).UTC()
		cur := &atomic.Pointer[time.Time]{}
		cur.Store(&origin)
		fp := &fakeProvider{label: "engine", m: &provider.Metrics{OutTotal: 10}}
		base := fp.asProvider()
		eng := provider.Provider{
			Label: base.Label, Addr: base.Addr, Kind: base.Kind,
			Poll: func(ctx context.Context) (*provider.Metrics, error) {
				next := cur.Load().Add(step)
				cur.Store(&next)
				return base.Poll(ctx)
			},
		}
		c := New([]provider.Provider{eng}, time.Second)
		c.SetNow(func() time.Time { return *cur.Load() })
		c.procFn = nil
		logs := captureAudit(t)
		ch := make(chan core.Snapshot, 1)
		for range 3 {
			c.emit(context.Background(), ch)
			<-ch
		}
		want := 0
		if step > 0 {
			want = 1
		}
		if got := countLines(logs, "engine poll slow"); got != want {
			t.Fatalf("step %s: slow lines = %d, want %d:\n%s", step, got, want, logs.String())
		}
		if step > 0 && !strings.Contains(logs.String(), "duration=40ms") {
			t.Fatalf("slow line does not carry the timeline duration:\n%s", logs.String())
		}
		c.SetNow(nil)
	}
}
