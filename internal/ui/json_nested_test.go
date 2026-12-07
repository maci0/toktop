// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import (
	"testing"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// The nested lists ride the same rule as the top-level four: an engine row
// always carries its models as an array (never null, never absent), and a
// present system sample publishes each measured list as an array even when
// sanitizing emptied it. The system object itself stays omitempty, so a
// snapshot with no sample still omits the whole section.
func TestJSONNestedListsAreArraysNeverNull(t *testing.T) {
	doc := decodeReport(t, core.Snapshot{
		At:        time.Now(),
		Providers: []core.ProviderSnapshot{{Label: "e", OK: true}},
		Sys: &core.SysSample{
			CPUModel: "EPYC",
			NPUs:     []string{"\x1b[31m"}, // sanitizes to nothing
			Temps:    []core.TempReading{},
			GPUs:     []core.GPUDevice{},
		},
	})
	engine := doc["engines"].([]any)[0].(map[string]any)
	if _, isArray := engine["models"].([]any); !isArray {
		t.Errorf("models = %#v, want an array", engine["models"])
	}
	sys := doc["system"].(map[string]any)
	for _, key := range []string{"npus", "temps", "gpus"} {
		if _, isArray := sys[key].([]any); !isArray {
			t.Errorf("%q = %#v, want an array", key, sys[key])
		}
	}
	// A present sample that measured nothing still publishes arrays: the
	// parent object is the gate, the same as the top-level lists.
	doc = decodeReport(t, core.Snapshot{At: time.Now(), Sys: &core.SysSample{CPUModel: "EPYC"}})
	sys = doc["system"].(map[string]any)
	for _, key := range []string{"npus", "temps", "gpus"} {
		if _, isArray := sys[key].([]any); !isArray {
			t.Errorf("%q = %#v, want an array", key, sys[key])
		}
	}
}
