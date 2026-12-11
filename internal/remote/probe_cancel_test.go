package remote

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A cancelled sweep must not park on the probe semaphore: with more
// candidates than slots, a bare send would wait out the in-flight dials
// even though the caller has already given up (and, behind a wedged dial,
// forever — the reconnect loop and the ssh connection behind it would
// never be released). The ctx branch abandons the unspawned candidates,
// joins only what is running, and reports the cancellation.
func TestProbeListeningECancelUnblocksSemaphoreWait(t *testing.T) {
	withKnownHosts(t)
	srv := newTestSSHServer(t, "", 0)
	defer srv.Close()

	cli, err := Connect(t.Context(), testTarget(t, srv.Port()))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cli.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ports := make([]int, probeConcurrency+8)
	for i := range ports {
		ports[i] = 20000 + i
	}
	type outcome struct {
		got []int
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		got, err := cli.probeListeningE(ctx, ports)
		done <- outcome{got, err}
	}()
	select {
	case o := <-done:
		if !errors.Is(o.err, context.Canceled) {
			t.Errorf("probeListeningE(cancelled) err = %v, want context.Canceled", o.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("probeListeningE stayed parked on the semaphore after cancellation")
	}
}
