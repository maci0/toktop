// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package agentusage

import (
	"fmt"
	"testing"
	"time"
)

func TestSourceBaseSeenStaysCappedOverSessionChurn(t *testing.T) {
	// The seen map is stamped for each session the store names, including
	// sessions that never get a baseline row (they started after attach, so
	// base[id] is the zero row and no rebase writes one). A store churning
	// through sessions must not retain one seen row per session forever,
	// even though the baseline map itself stays under its cap.
	w := &Watcher{
		sourceBase:     map[string]map[string]sessionCounts{"store": {}},
		sourceBaseSeen: map[string]map[string]uint64{"store": {}},
		hasSessionBase: true,
		since:          time.Now(),
	}
	for i := range sourceBaseCap + 64 {
		id := fmt.Sprintf("sess-%d", i)
		ss := churnSource{cur: map[string]map[string]sessionCounts{"store": {id: {output: 10}}}}
		if _, ok := w.readSessionSource(ss, false); !ok {
			t.Fatal("poll failed")
		}
		if len(w.sourceBaseSeen["store"]) > sourceBaseCap {
			t.Fatalf("seen held %d sessions, over the %d cap", len(w.sourceBaseSeen["store"]), sourceBaseCap)
		}
	}
	if len(w.sourceBaseSeen["store"]) == 0 {
		t.Fatal("seen released every session, want the most recently named ones retained")
	}
}
