package ui

// The system strip: host identity, CPU, memory, GPUs and temperatures.

import (
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/maci0/toktop/internal/core"
)

// shownCPUTemps is how many core temperature readings either renderer prints.
// The rest become a "+N more" count in the dashboard and are dropped by the
// text report, which has no width to fit them in.
const shownCPUTemps = 4

// tempLabelWidth caps a sensor label in the dashboard. The text report does
// not cap: a terminal wraps, so the full field stays readable there.
const tempLabelWidth = 7

// cpuTempLabel is a sensor's label as both renderers show it: the first
// comma-separated field, with the separator Fields needed dropped after the
// split. Trimming before the width cap matters in the dashboard, which
// shortens: capping "coretemp," to 7 cells and trimming the comma afterwards
// rendered six cells of label where seven had been budgeted.
func cpuTempLabel(label string) string {
	return strings.TrimSuffix(strings.Fields(label + ",")[0], ",")
}

func (m Model) renderSystem() string {
	w := m.w - 4
	sy := m.snap.Sys
	vitals := []string{styleTitle.Render("SYS")}
	switch {
	case sy == nil || sy.MemTotal == 0:
		vitals = append(vitals, dim("mem n/a"))
	default:
		memPct := core.UsedPct(sy.MemUsed, sy.MemTotal)
		// The gauge shows only a percentage, so its band rode color alone —
		// the one channel a monochrome or colorblind reader loses
		// (WCAG 1.4.1). KV rows already spell the word when they fit;
		// memory does the same, and carries the band's mark prefix the way
		// swap and the temperature readings beside it do: the word is
		// dropped whole when the strip has no room rather than clipping
		// the reading it describes, and a mark dropped on the same
		// condition would leave two identical conditions (critical
		// memory, critical swap) reading opposite ways on one strip.
		// The plain report already spells it unconditionally.
		memb := memBand(memPct)
		// The prefix's trailing space is its separator when it leads a
		// reading; here it trails the gauge's percentage, where the word
		// that follows supplies the space, so only the marks ride along.
		memSeg := "mem " + gaugeBar(memPct, min(max(w/6, 8), 18), memHeat) + strings.TrimRight(memb.markPrefix(), " ")
		if word := severityWord(memb); word != "" {
			memSeg += word
		}
		vitals = append(vitals,
			memSeg+" "+dim(humanBytesShort(sy.MemUsed)+"/"+humanBytesShort(sy.MemTotal)))
		if sy.SwapTotal > 0 {
			swPct := core.UsedPct(sy.SwapUsed, sy.SwapTotal)
			mb := memBand(swPct)
			vitals = append(vitals, dim("swp ")+
				wrap(fgRun(mb.color()), mb.markPrefix()+fmtPct(swPct)))
		}
		if sy.Load1 > 0 || sy.Load5 > 0 || sy.Load15 > 0 {
			vitals = append(vitals, dim("ld ")+wrap(valueFgRun(cText), fmtDec(sy.Load1, 1)+"/"+fmtDec(sy.Load5, 1)+"/"+fmtDec(sy.Load15, 1)))
		}
	}
	vitals = append(vitals, gpuSegments(sy)...)

	// Every field hostSegments can render on its own belongs in this guard:
	// a sample carrying only that field would otherwise lose the whole
	// identity row. Kernel is one — a host answering a uname and nothing else
	// (a hardened container, a remote whose /etc/os-release is unreadable)
	// missed it, and got "no sensors found" about a reading it had.
	var ident []string
	hostSegs := 0
	if sy != nil && (sy.CPUModel != "" || sy.OsName != "" || sy.Kernel != "" ||
		len(sy.Drivers) > 0 || len(sy.NPUs) > 0) {
		ident = hostSegments(sy, stripHostLimits, false)
		hostSegs = len(ident)
	}

	cpuTemps := sysCPUTemps(sy)
	shownTemps := 0
	for _, t := range cpuTemps {
		if shownTemps >= shownCPUTemps {
			break
		}
		// Labels come from local sysfs and (for remote hosts) parsed vendor
		// tooling output; they pass the terminal sanitizer like every other
		// externally sourced string.
		label := shorten(core.SanitizeText(cpuTempLabel(t.Label)), tempLabelWidth)
		tb := tempBand(float64(t.MilliC) / 1000)
		ident = append(ident, dim(label+" ")+
			wrap(boldFgRun(tb.color()), tb.markPrefix()+fmtTempC(t.MilliC)))
		shownTemps++
	}
	switch {
	case sy == nil:
	case shownTemps == 0 && len(ident) == 0:
		// Nothing rendered above: a kernel or NPU-only host used to miss
		// this and got both a segment and the "no sensors" line.
		ident = append(ident, dim("no sensors found"))
	}

	// The strip is a panel with no title row: frame(padBlock) draws it the same
	// way panel does, without lipgloss's border and padding pass over a block
	// this function had already cut to one known width.
	//
	// A row that ran out of cells reports what it left out rather than ending
	// mid-list: on a host with several accelerators the vitals row stops after
	// the first GPU and says nothing, which reads as one GPU on the machine.
	// The identity row counts the temperatures its cap never turned into
	// segments together with the ones the pack shed, so one "+N more" covers
	// the whole row.
	// Below minIdentH the identity row yields whole (see stripTwoRows):
	// the pane affords the strip's height but not a second row. Dropping
	// it silently reads as a host with no CPU model, no temperatures and
	// no sensors, which is a different fact from the one true here, so
	// the hidden rows join the vitals row's overflow count the way the
	// temperature cap's unseen readings already do: one "+N more" with
	// the way out covers everything the strip chose not to draw.
	hiddenIdent := 0
	if !m.stripTwoRows() {
		// Every segment the second row would have carried: the host
		// segments, the temperature segments the cap turned into rows
		// (shown and unshed alike, since the row itself is gone) and the
		// temperatures past the cap that never became segments. The
		// synthetic "no sensors found" line is not a reading and is not
		// counted: there is nothing more to enclose behind it.
		hiddenIdent = hostSegs + len(cpuTemps)
	}
	content := padBlock(packSegs(vitals, w, hiddenIdent), w, 1)
	if len(ident) > 0 && m.stripTwoRows() { // must match systemStripRows' budget
		content += "\n" + padBlock(packSegs(ident, w, len(cpuTemps)-shownTemps), w, 1)
	}
	return frame(content, w)
}

// packSegs fits segs into w cells and, when some do not fit, ends the row with
// the number left out. Segments are shed from the right, and a kept segment is
// given up if the count will not fit beside it: an unaccounted-for reading is
// the worse of the two losses.
//
// The count carries the way out, in the spellings moreTitle uses for the same
// overflow: the shed segments are shed for want of width, so a wider pane
// reaches them, and a bare "+N more" reads as readings the tool cannot see.
//
// extraHidden counts readings that never became segments at all (the
// temperature cap), which have to land in the same number as the ones the pack
// shed, or the row carries two "+N more" a reader cannot tell apart.
func packSegs(segs []string, w int, extraHidden int) string {
	// Segment widths are measured once, into a prefix sum, so asking how wide
	// a prefix is, or whether the overflow marker now fits beside it, is
	// arithmetic. The shed search walked the whole row it had just built for
	// every candidate it tried, once per segment it dropped, so a host with
	// several accelerators and sensors paid a full re-measure of the strip per
	// candidate.
	sums := make([]int, len(segs)+1)
	for i, s := range segs {
		wSeg := widthOf(s)
		if i > 0 {
			wSeg = widthOf(sepDim + s)
		}
		sums[i+1] = sums[i] + wSeg
	}
	kept := 0
	for kept < len(segs) && sums[kept+1] <= w {
		kept++
	}
	hidden := extraHidden + len(segs) - kept
	if hidden == 0 {
		return spreadRow(segs)
	}
	sepW := widthOf(sepDim)
	for kept > 0 {
		for _, form := range moreForms(hidden) {
			mark := dim(form)
			if sums[kept]+sepW+widthOf(mark) <= w {
				return spreadRow(slices.Concat(segs[:kept], []string{mark}))
			}
		}
		kept--
		hidden++
	}
	// Nothing fit to sit beside the count, so the count takes the row on its
	// own, in its shortest spelling: the row is packed to w and a longer marker
	// would run off the end of it.
	return dim(bareMoreForm(hidden))
}

// spreadRow joins segs with the strip's separator, for the one place that has
// to rebuild a packed row instead of appending to it.
func spreadRow(segs []string) string {
	return strings.Join(segs, sepDim)
}

// hostSegmentLimits caps each identity segment's cells. The SYS strip packs
// these left to right on one row, so cutting a long CPU model to a readable
// segment is right there; the plain report has no row to fit and asks for the
// same fields uncapped, since a truncated model name there is a fact the
// reader cannot recover.
type hostSegmentLimits struct{ cpu, os, drivers int }

// stripHostLimits are the SYS strip's per-segment caps.
var stripHostLimits = hostSegmentLimits{cpu: 22, os: 34, drivers: 40}

// fitSeg caps s to n cells, or returns it whole when n is 0 or less.
func fitSeg(s string, n int) string {
	if n <= 0 {
		return s
	}
	return shorten(s, n)
}

// hostSegments adds CPU model, OS·kernel and driver versions to the strip.
// All values can originate from another host (ssh vitals) or vendor tooling,
// so they pass the terminal sanitizer.
//
// plain drops the styling. The plain report is the screen-reader frame and
// carries no ANSI at all, and these segments were the last thing in it that
// did: the identity line came out carrying a foreground run a reader announces
// as nothing. The drawn frame no longer needs the contrast half of that
// argument: it paints cBase behind itself, so cInfo measures 9.67:1 there
// whatever profile the terminal is on (theme.go, backdropStyle).
func hostSegments(sy *core.SysSample, lim hostSegmentLimits, plain bool) []string {
	label := func(s string) string {
		if plain {
			return s
		}
		return wrap(fgRun(cCyan), s) // styleInfo run, memoized
	}
	muted := func(s string) string {
		if plain {
			return s
		}
		return dim(s)
	}
	var segs []string
	if sy.CPUModel != "" {
		segs = append(segs, muted(fitSeg(core.SingleLine(sy.CPUModel), lim.cpu)))
	}
	if sy.OsName != "" || sy.Kernel != "" {
		// Joined from the halves that are present: a kernel-only sample came
		// out as " · 6.11.0", a segment opening on a separator that joins
		// nothing. A host carrying both prints the same "os · kernel".
		osHalves := []string{core.SingleLine(sy.OsName), core.SingleLine(sy.Kernel)}
		osPart := strings.Join(slices.DeleteFunc(osHalves, func(s string) bool { return s == "" }), " · ")
		segs = append(segs, muted(fitSeg(osPart, lim.os)))
	}
	if len(sy.Drivers) > 0 {
		var parts []string
		// Keys collate, not byte-sort: a driver family named outside ASCII
		// ("Éclair" here would stand for a vendor key with an accented
		// first letter) sorted after "zebra" under slices.Sorted, while the
		// agent-name tie-break beside this strip already collates. One
		// comparison for every user-facing name list.
		keys := slices.SortedFunc(maps.Keys(sy.Drivers), core.CompareNames)
		for _, k := range keys {
			parts = append(parts, core.SingleLine(k)+" "+core.SingleLine(sy.Drivers[k]))
		}
		segs = append(segs, label(fitSeg(strings.Join(parts, " · "), lim.drivers)))
	}
	if len(sy.NPUs) > 0 {
		names := make([]string, len(sy.NPUs))
		for i, n := range sy.NPUs {
			names[i] = core.SingleLine(n)
		}
		segs = append(segs, label("npu: "+strings.Join(names, ",")))
	}
	return segs
}

// gpuSegment renders one compact accelerator readout: temp util vram watts.
func gpuSegment(g core.GPUDevice) string {
	var b strings.Builder
	// The index goes through fmtInt, not Itoa: it sits beside fmtTempC and
	// fmtPct readings in the same segment, and an Arabic-Indic locale would
	// otherwise show Latin "nv0 ٦٦°" — the mix header.go's comment forbids
	// for its counts.
	b.WriteString(dim(shortVendor(g.Vendor) + fmtInt(int64(g.Index)) + " "))
	if g.MilliC > 0 {
		tb := tempBand(float64(g.MilliC) / 1000)
		b.WriteString(wrap(boldFgRun(tb.color()), tb.markPrefix()+fmtTempC(g.MilliC)) + " ")
	}
	if g.UtilPct > 0 {
		b.WriteString(wrap(fgRun(cCyan), fmtPct(g.UtilPct)) + " ") // styleInfo run, memoized
	}
	switch {
	case g.MemTotal > 0:
		b.WriteString(dim(humanBytesShort(g.MemUsed) + "/" + humanBytesShort(g.MemTotal)))
	case g.Name != "":
		// Model names can come from a remote host's nvidia-smi output.
		b.WriteString(dim(shorten(core.SanitizeText(g.Name), 16)))
	}
	if g.PowerW > 0 {
		b.WriteString(" " + wrap(fgRun(cYellow), fmtDec(g.PowerW, 0)+"W")) // styleWarn run, memoized
	}
	return b.String()
}

func gpuSegments(sy *core.SysSample) []string {
	if sy == nil {
		return nil
	}
	segs := make([]string, 0, len(sy.GPUs))
	for _, g := range sy.GPUs {
		segs = append(segs, gpuSegment(g))
	}
	return segs
}

func shortVendor(v string) string {
	switch v {
	case core.VendorNvidia:
		return "nv"
	case core.VendorAMD, core.VendorIntel, core.VendorApple:
		return v
	default:
		return "gpu"
	}
}

// sysCPUTemps drops GPU-marked readings, which arrive via SysSample.GPUs
// instead, but only when the sample carries GPU devices. With none, every
// reading is kept: a host whose only temperature sensors are GPU-bound would
// otherwise print no temperatures at all.
func sysCPUTemps(sy *core.SysSample) []core.TempReading {
	if sy == nil {
		return nil
	}
	if len(sy.GPUs) > 0 {
		var cpu []core.TempReading
		for _, t := range sy.Temps {
			if !t.IsGPU {
				cpu = append(cpu, t)
			}
		}
		return cpu
	}
	return sy.Temps
}

// tempBand, memBand and kvBand are the ramps these readings are classified on,
// and the color each one draws with. A bare reading (a temperature, a swap
// percentage) is prefixed with its band's mark, so its severity survives a
// monochrome terminal and a colorblind reader; the gauge meters carry a bar
// and a number already and are left alone. The band is also what the plain
// report spells out in words, so a reading the meter drew and a reading the
// report prints are classified by one function (WCAG 1.4.1, 1.1.1).
// tempBand classifies the value fmtTempC prints, not the raw reading:
// fmtTempC rounds to whole degrees ("%.0f"), so 59.9°C displays as 60°
// and 79.99°C as 80°. Classifying the raw float left those readings on
// the OK (or warn) band beside a number that names the next band up —
// the same mismatch SatMilli's rounding comment describes for vendor
// floats, reached here from integer milli-degrees. Rounding first
// keeps the mark, the color, the plain-report word and the printed
// number on one band. NaN still lands on OK via bandOf.
func tempBand(celsius float64) band {
	return bandOf(math.Round(celsius), tempWarnC, tempCritC)
}

func memBand(v float64) band { return bandOf(v, memWarnPct, memCritPct) }

func memHeat(v float64) lipgloss.Color { return memBand(v).color() }

func kvBand(pct float64) band { return bandOf(pct, kvWarnPct, kvCritPct) }

// kvHeat colors the KV-cache meter. It is a gauge, so it carries a bar and a
// percentage beside the color and needs no mark of its own; the bar and the
// number are the channel a reader who cannot see the hue reads instead.
func kvHeat(v float64) lipgloss.Color { return kvBand(v).color() }

func fmtTempC(milliC int) string {
	return fmtDec(float64(milliC)/1000, 0) + "°"
}
