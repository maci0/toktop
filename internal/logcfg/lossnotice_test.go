// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package logcfg

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// A notice stderr refuses has reported nothing, so the taken count must go
// back rather than vanish with the line that carried it: the next line that
// lands reports both the original loss and the notice's own.
type scriptWriter struct {
	fail []bool
	buf  bytes.Buffer
}

func (s *scriptWriter) Write(p []byte) (int, error) {
	if len(s.fail) > 0 && s.fail[0] {
		s.fail = s.fail[1:]
		return 0, errors.New("stderr refused again")
	}
	if len(s.fail) > 0 {
		s.fail = s.fail[1:]
	}
	return s.buf.Write(p)
}

func TestARefusedLossNoticeIsReportedAgainOnTheNextLineThatLands(t *testing.T) {
	// Line one is lost, line two lands and its notice is refused, line three
	// lands and reports the count both failures earned.
	w := &scriptWriter{fail: []bool{true, false, true, false, false}}
	lw := &lossWriter{fixed: w}
	lg := slog.New(lossHandler{w: lw, inner: slog.NewTextHandler(lw, nil)})

	lg.Warn("lost line")
	lg.Warn("landing line")
	lg.Warn("next landing line")

	got := w.buf.String()
	if !strings.Contains(got, "2 audit line(s) could not be written") {
		t.Fatalf("the refused notice erased the loss it carried: %s", got)
	}
}
