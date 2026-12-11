// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/maci0/toktop/internal/core"
)

// perfSnap is a full-scale dashboard: history at its retention cap, the agent
// feed at its cap, and the probe ring at its cap. A frame that renders this
// without allocating is the budget TestStaticFrameAllocBudget asserts.
func perfSnap() core.Snapshot {
	now := time.Unix(1789581724, 0)
	out := make([]float64, core.HistoryLen)
	in := make([]float64, core.HistoryLen)
	for i := range out {
		out[i] = 20 + float64(i%37)*3.5
		in[i] = 400 + float64(i%53)*11
	}
	provs := make([]core.ProviderSnapshot, 3)
	for i := range provs {
		provs[i] = core.ProviderSnapshot{
			Label: fmt.Sprintf("engine-%d", i), Kind: core.KindVLLM, OK: i != 2,
			Err:      map[bool]string{true: "", false: "connection refused"}[i != 2],
			Version:  "0.12.1",
			Addr:     fmt.Sprintf("http://127.0.0.1:%d", 8000+i),
			Models:   []core.ModelInfo{{Name: "llama3:8b-instruct-q5_K_M"}, {Name: "qwen2.5:32b"}},
			OutTokPS: 42.7 + float64(i), InTokPS: 1200.5, KVPct: 55, HasKV: true, Running: 2, Waiting: 1,
			OutHist: out, InHist: in, OutStamps: stamps(now, len(out), time.Second), InStamps: stamps(now, len(in), time.Second),
		}
	}
	agents := make([]core.AgentEvent, core.AgentHistoryLen)
	for i := range agents {
		agents[i] = core.AgentEvent{
			At: now.Add(time.Duration(i) * time.Second), ID: fmt.Sprint(i),
			Agent: []string{"claude", "codex", "dsh"}[i%3], Model: "deepseek-flash",
			Kind:         []string{core.AgentKindTurn, core.AgentKindTool, core.AgentKindNote}[i%3],
			Note:         "edit internal/ui/ui.go",
			PromptTokens: int64(100 + i), OutputTokens: int64(20 + i%97),
		}
	}
	probes := make([]core.ProbeSample, core.ProbeHistoryLen)
	for i := range probes {
		probes[i] = core.ProbeSample{At: now.Add(time.Duration(i) * time.Second), Addr: "http://127.0.0.1:8000",
			Model: "llama3:8b", OK: i%5 != 0, Err: "context deadline exceeded", TTFTms: 120.5, TokPS: 31.2}
	}
	// The snapshot is taken at the end of the feed it carries, not at its
	// start: the stamps run now..now+511s, and a frame stamped at now
	// would read most of its own feed as future-dated.
	return core.Snapshot{
		At: now.Add(time.Duration(len(agents)-1) * time.Second), Uptime: 3 * time.Hour,
		Providers: provs,
		Probes:    probes,
		Agents:    agents,
		Sys: &core.SysSample{
			MemTotal: 64 << 30, MemUsed: 31 << 30, SwapTotal: 8 << 30, SwapUsed: 1 << 30,
			CPUModel: "AMD Ryzen 9 7950X", OsName: "Fedora Linux", Kernel: "6.11.0",
			Load1: 3.2, Load5: 2.8, Load15: 2.1, HostUptime: 3 * time.Hour,
			Drivers: map[string]string{"nvidia": "550.1", "amdgpu": "6.11"},
			Temps:   []core.TempReading{{Label: "Tctl", MilliC: 64000}, {Label: "edge", MilliC: 58000}},
			GPUs: []core.GPUDevice{
				{Vendor: "nvidia", Index: 0, Name: "RTX 4090", MilliC: 70000, UtilPct: 88, MemUsed: 20 << 30, MemTotal: 24 << 30},
				{Vendor: "amd", Index: 1, Name: "RX 7900", MilliC: 61000, UtilPct: 40, MemUsed: 12 << 30, MemTotal: 24 << 30},
			},
			RemoteHost: "box",
		},
	}
}

var perfFrameSizes = [][2]int{{120, 40}, {200, 50}}

// allocBudget is the garbage one full frame at perfSnap's scale may create.
// Measured at 1317 (120x40) and 1328 (200x50) once the gauge bars, the sys
// strip and the rate labels stopped handing a foreground color to
// lipgloss.Style.Render per call (Style.Render resolves the color against the
// active termenv profile every time, which allocated on every frame),
// compressSeries kept its per-engine bucket tables flat instead of
// materializing a row per occupied bucket, and the frame's own width
// measurements went through widthOf rather than lipgloss directly; the budget
// leaves ~8% headroom so a benign allocation shift does not fail the gate but
// a regression that reinstates per-cell, per-bucket or per-render churn does.
var allocBudget = map[[2]int]float64{
	{120, 40}: 1420,
	{200, 50}: 1440,
}

// TestStaticFrameAllocBudget is the deterministic gate for the render path.
// Allocation counts do not move with frequency scaling or noisy neighbours
// the way ns/op does, so this holds on a loaded CI runner. The instruction
// counts behind the current numbers, per frame at 200x50 on a Ryzen 9 9950X
// (go1.27.1, pinned with taskset, perf stat -r 3 over 200 frames):
//
//	before  65.4M instructions, 14.0M branches, 22.6k allocs
//	after   39.1M instructions,  8.0M branches,  8.3k allocs
//
// The last step replaced aggHist's columns x samples walk with a per-sample
// bucket placement, which took the frame from ~7.7ms to ~2.8ms at 200x50. It
// moved instructions and branches, not allocations: the grid is still one
// make per call.
//
//	now     29.3M instructions,  5.9M branches, 6.1k allocs
//
// The next step took the measurement away from lipgloss. widthOf, frame,
// joinBlocks and joinAcross now answer from a byte scan; a style's escape run
// is rendered once and its text substituted into it, so the braille cells cost
// one render per column instead of one per cell and a panel border costs one
// instead of two per row. Most of what the frame measures is its own output,
// which had been counted three times over: once to size it, once inside
// lipgloss's border and padding pass, and once more by the joins on the way to
// the terminal. Per frame at 200x50:
//
//	after   11.3M instructions,  2.2M branches, 3.1k allocs (~2.9ms)
//
// The last step stopped timedSeries sorting the 720-sample series on both
// charts of every frame. The sort existed only to put the newest instant last
// for compressSeriesOpts to read, which was the sole positional read in the
// bucketing; the axis now arrives as a value and every sample is placed by its
// own timestamp, so the series needs no order at all. The frame path lost no
// allocations (the series slice was already built and reserved); it lost the
// comparison sort's swaps and branches, about 24% of the frame's
// instructions:
//
//	before  8.4M instructions, 1.66M branches
//	after   6.4M instructions, 1.31M branches
//
// The last step put widthOf on the width the frame asks for itself. The
// plainWidth fast path already answered a styled row in one byte pass, but
// twenty-five call sites still asked lipgloss directly, so every panel title,
// header segment and mid-row fit test paid a genSplit plus a grapheme walk
// for a string that is mostly ASCII and box drawing. And singleCellRune,
// which plainWidth calls for every rune that is not printable ASCII, walked
// all twenty ranges linearly; the table is sorted and disjoint, so five
// binary-searched comparisons answer the same question. Per frame at 200x50:
//
//	before  129.0M instructions, 26.4M branches, 1365 allocs (~396us)
//	after   116.9M instructions, 24.0M branches, 1328 allocs (~323us)
func TestStaticFrameAllocBudget(t *testing.T) {
	skipIfInstrumentedAllocBudget(t)
	// The budget pins the invariant-locale fast path (root/English "%.Nf").
	// Under any other display locale the numbers render through x/text's
	// locale patterns, which allocate per number by design; the budget
	// would then measure the locale library, not the frame path.
	if !numInvFast {
		t.Skip("alloc budget pins the invariant-locale fast path; locale rendering allocates per number")
	}
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	defer lipgloss.SetColorProfile(prev)

	cfg := Config{Version: "0.10.0", IngestAddr: "127.0.0.1:8420", Agents: true}
	snap := perfSnap()
	for _, sz := range perfFrameSizes {
		budget, ok := allocBudget[sz]
		if !ok {
			t.Fatalf("no budget for %dx%d", sz[0], sz[1])
		}
		got := testing.AllocsPerRun(20, func() {
			_ = StaticFrame(cfg, snap, sz[0], sz[1])
		})
		if got > budget {
			t.Errorf("StaticFrame %dx%d allocates %.0f objects/frame, budget %.0f; "+
				"the frame path must not parse or format per cell", sz[0], sz[1], got, budget)
		}
	}
}

func BenchmarkStaticFrame(b *testing.B) {
	cfg := Config{Version: "0.10.0", IngestAddr: "127.0.0.1:8420", Agents: true}
	for _, sz := range perfFrameSizes {
		snap := perfSnap()
		b.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(b *testing.B) {
			b.ReportAllocs()
			var sink int
			for b.Loop() {
				frame := StaticFrame(cfg, snap, sz[0], sz[1])
				if len(frame) < 1000 || !strings.Contains(frame, "engine-0") {
					b.Fatalf("frame %dx%d did no work: len=%d", sz[0], sz[1], len(frame))
				}
				sink += len(frame)
			}
			_ = sink
		})
	}
}

func BenchmarkPlainFrame(b *testing.B) {
	cfg := Config{Version: "0.10.0", IngestAddr: "127.0.0.1:8420", Agents: true}
	snap := perfSnap()
	b.ReportAllocs()
	var sink int
	for b.Loop() {
		frame := PlainTextFrame(cfg, snap)
		if len(frame) < 500 || !strings.Contains(frame, "engine-0") {
			b.Fatalf("plain frame did no work: len=%d", len(frame))
		}
		sink += len(frame)
	}
	_ = sink
}
