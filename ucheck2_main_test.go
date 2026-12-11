package main_test

import (
	"fmt"
	"testing"

	"github.com/maci0/toktop/internal/collector"
	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/provider"
	"github.com/maci0/toktop/internal/remote"
)

func TestUCheck(t *testing.T) {
	// ParseTargets dedup with pct-encoded vs raw user/host
	got, dupes, err := remote.ParseTargets([]string{
		"ssh://user@box:2222",
		"ssh://user@box:2222",
	})
	fmt.Printf("pct same: targets=%d dupes=%d err=%v\n", len(got), len(dupes), err)
	_ = core.Snapshot{}
	_ = collector.Collector{}
	_ = provider.Provider{}
}
