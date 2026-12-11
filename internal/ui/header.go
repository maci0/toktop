package ui

// Header and the height budget the whole frame is laid out against.

import (
	"slices"
	"strings"
	"sync"

	"github.com/maci0/toktop/internal/core"
)

func (m Model) renderHeader() string {
	logo := wordmark
	segs := []headerSeg{{text: logo}, {text: dim("v" + m.cfg.Version), shed: 40}}

	up, tot := upCount(m.snap.Providers)
	rates := m.agentRates()
	if tot == 0 {
		n := len(rates)
		if n == 0 {
			n = uniqueAgents(m.snap.Agents)
		}
		label := agentCountLabel(n)
		st := styleOK
		if n == 0 {
			st = styleWarn
		}
		segs = append(segs, headerSeg{text: st.Render(label)})
	} else {
		dot := dotUp
		st := styleOK
		switch {
		case up == 0:
			dot, st = dotBad, styleBad
		case up < tot:
			dot, st = dotWarn, styleWarn
		}
		// The counts go through fmtInt, not %d: under an Arabic-Indic
		// numeric locale the rates beside this segment render Arabic
		// digits, and Latin counts in the same row would mix scripts.
		segs = append(segs, headerSeg{text: st.Render(strip(dot) + " " + fmtInt(int64(up)) + "/" + fmtInt(int64(tot)) + " engines")})
		if n := len(rates); n > 0 {
			segs = append(segs, headerSeg{text: dim(agentCountLabel(n)), shed: 45})
		}
	}

	outV := wrap(valueFgRun(heatColor(norm(m.aggLast, m.aggMax))), "▲ "+fmtRate(m.aggLast))
	inV := wrap(fgRun(cCyan), "▼ "+fmtRate(m.aggIn())) // styleInfo run, memoized
	segs = append(segs,
		headerSeg{text: outV + " " + dim("tok/s out"), shed: 10},
		headerSeg{text: inV + " " + dim("in"), shed: 20},
	)

	if tot > 0 {
		// "session", matching --once --plain: "up 5m" next to "2/3 engines"
		// reads as engine uptime.
		segs = append(segs, headerSeg{text: dim("session " + fmtDur(m.snap.Uptime)), shed: 50})
	}
	if m.snap.Sys != nil {
		switch {
		case m.snap.Sys.RemoteErr != "":
			// The target is not answering. Name it and the reason: without
			// this the ssh readings drop out of the frame and the local
			// host's numbers pass for the watched one's.
			target := m.snap.Sys.RemoteHost
			if target == "" {
				target = "remote"
			}
			segs = append(segs, headerSeg{text: styleBad.Render(
				strip(dotBad) + " ssh " + core.SingleLine(target) + ": " + core.SingleLine(m.snap.Sys.RemoteErr))})
		case m.snap.Sys.RemoteHost != "":
			segs = append(segs, headerSeg{text: wrap(fgRun(cCyan), "via ssh:"+core.SanitizeText(m.snap.Sys.RemoteHost))}) // styleInfo run, memoized
		}
	}

	right := ""
	if m.paused {
		right += wrap(fgRun(cYellow), "‖ PAUSED ") + dim("│ ") // styleWarn run, memoized
	}
	// Ticks and snapshot stamps may carry UTC or a sender offset; show the
	// viewer's clock, matching feedLine.
	right += dim(fmtClock(displayTime(m.clock, m.simClock())))
	left := fitSegments(segs, m.w-widthOf(right)-1)
	return joinSpread(left, right, m.w)
}

// headerSeg is one header chunk plus how eagerly it yields space on narrow
// panes: 0 pins the segment, larger numbers shed sooner.
type headerSeg struct {
	text string
	shed int
}

// headerSegWidth is the width of the dim separator every pair of surviving
// segments is joined with. The separator is the same string on every pair, so
// its styled width is measured once rather than inside the shed loop, which
// re-rendered and re-walked it on every pass.
var headerSegWidth = sync.OnceValue(func() int { return widthOf(sepDim) })

// fitSegments sheds the highest-numbered segments (rightmost first) until
// the dim-piped row fits avail cells. When nothing sheddable remains it hard
// clips as a last resort: even one wrapping cell drags every later frame line
// out of alignment on terminals narrower than the row.
//
// Each segment is measured once, when the row is first summed, and the running
// total is adjusted as segments leave. The loop dropped one segment per pass,
// so re-measuring the whole row each time walked every surviving label again
// for an answer the sum already carried.
func fitSegments(segs []headerSeg, avail int) string {
	if avail <= 0 || len(segs) == 0 {
		return ""
	}
	kept := slices.Clone(segs)
	sep := headerSegWidth()
	widths := make([]int, len(kept))
	total := 0
	for i, s := range kept {
		widths[i] = widthOf(s.text)
		total += widths[i]
		if i > 0 {
			total += sep
		}
	}
	for len(kept) > 1 && total > avail {
		worst, idx := 0, -1
		for i, s := range kept {
			if s.shed >= worst && s.shed > 0 {
				worst, idx = s.shed, i
			}
		}
		if idx < 0 {
			break
		}
		// The segment's own cells go, and one separator with it: the two
		// separators on either side of a removed segment become the single
		// one joining its neighbours, so a row of n segments always carries
		// n-1 separators and losing one segment loses exactly one.
		total -= widths[idx]
		if len(kept) > 1 {
			total -= sep
		}
		kept = append(kept[:idx], kept[idx+1:]...)
		widths = append(widths[:idx], widths[idx+1:]...)
	}
	parts := make([]string, len(kept))
	for i, s := range kept {
		parts[i] = s.text
	}
	line := strings.Join(parts, sepDim)
	if w := widthOf(line); w > avail {
		line = clip(line, avail)
	}
	return line
}

// minDashW / minDashH are the shortest pane where the full layout still
// covers its own chrome (header, titles, borders, footer, one system strip
// row) plus the smallest panel split from sectionHeights. Below either, a
// squeezed full frame overflows and bubbletea clips it from the top, hiding
// the header; the compact view stays honest instead. Help uses the same
// gate so a pane that advertises "?" does not open a box taller than itself.
const (
	minDashW = 62
	minDashH = 30
)

// minIdentH is the shortest pane that still affords a second system strip
// row; below it identity and sensors yield rather than pushing the frame
// past the pane edge.
const minIdentH = 31

// stripTwoRows reports whether the pane affords the system strip's second
// row. It must agree with renderSystem's row-2 gate or the height budget
// lies by one row; erring toward fewer rendered rows than budgeted is safe
// (the leftover becomes padding), the opposite direction overflows.
func (m Model) stripTwoRows() bool {
	return m.snap.Sys != nil && m.h >= minIdentH
}

// systemStripRows is the total height of the system strip: border (2) plus
// one row of vitals, plus a second identity row when stripTwoRows says so.
func (m Model) systemStripRows() int {
	if m.stripTwoRows() {
		return 4
	}
	return 3
}

// sectionHeights splits the body into exact inner heights for the throughput
// chart, the mid-row panels and the agent feed. Fixed chrome is computed from
// the header, blank spacer, three panel titles, box borders, the prompt chart
// row, system strip and footer: outH+midIn+feedIn must sum to exactly f or
// the frame overflows the pane and bubbletea clips it from the top, hiding
// the header. Minimums reshuffle the split but never change the sum.
func (m Model) sectionHeights() (outH, midIn, feedIn int) {
	f := max(m.h-17-m.systemStripRows(), 10)
	outH = min(max(int(float64(f)*0.42), 3), 99)
	feedIn = min(max(int(float64(f)*0.22), 2), 12)
	midIn = f - outH - feedIn
	if midIn < 5 { // mid-row panels need room for three detail lines
		// Only f == 10 lands here (outH 4, feedIn 2, midIn 4), so the
		// shortfall is one row and outH lands on its own floor of 3: the
		// feed cannot give up more than it was given.
		outH -= 5 - midIn
		midIn = 5
	}
	return outH, midIn, feedIn
}
