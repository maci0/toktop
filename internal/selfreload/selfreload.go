// Package selfreload watches the running executable and signals when it has
// been rebuilt. On Unix, Restart re-execs into the new image so `go build`
// gives an instantly fresh dashboard. Windows cannot replace a running image,
// so Restart prints that and the caller exits.
package selfreload

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"time"

	"github.com/maci0/toktop/internal/core"
	"github.com/maci0/toktop/internal/logcfg"
)

type identity struct {
	dev, ino   uint64
	size       int64
	mtimeNanos int64
}

// Watch polls the executable's identity and calls onChange once, the first
// time it changes, then returns. It never fires for the initial stat.
//
// A stat that fails leaves nothing to compare, so the loop keeps ticking
// without ever firing: a rebuild that lands in that window is missed and the
// session runs the old image for as long as it lasts. The transition is
// reported rather than dropped, and reported again when it clears, so an
// operator sees that the reload is off instead of a dashboard that just never
// refreshes.
func Watch(ctx context.Context, exePath string, interval time.Duration, onChange func()) {
	// A panic in onChange (or in statIdentity) kills this goroutine, and
	// Watch runs on its own goroutine from main, so one bad replacement
	// check takes the whole process down with only a runtime trace under
	// the alt screen. Recover and audit it like core.TickWith and the
	// agent watcher do, then let the loop end: hot reload is off, but the
	// dashboard keeps running the old image. ErrAbortHandler is
	// re-panicked for the net/http contract, as in TickWith.
	defer func() {
		if recov := recover(); recov != nil {
			if recov == http.ErrAbortHandler {
				panic(recov)
			}
			audit().Error("toktop: hot reload watcher panic",
				"path", logcfg.Field(core.RedactHome(exePath), logcfg.FieldCap),
				"error", logcfg.RedactedField(fmt.Sprintf("panic: %v", recov), logcfg.FieldCap),
				"stack", logcfg.Field(core.RedactHome(string(debug.Stack())), 2048))
		}
	}()
	if interval <= 0 {
		interval = time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	var (
		prev  identity
		first = true
		down  bool
	)
	for {
		if ctx.Err() != nil {
			return
		}
		id, err := statIdentity(exePath)
		switch {
		case err != nil && !down:
			down = true
			// Both values go through logcfg, the fold every other audit line
			// in this tree applies and the only one that reaches what a stat
			// failure carries. Handed over raw, the error is a *fs.PathError
			// rather than a string, and logcfg.HomeHandler folds the home
			// directory out of string attributes only: the path attribute
			// below was written as "~" while the error kept the account's own
			// directory name in full, on the very line that reports the image
			// is unreadable. Neither value was single-lined either, so an
			// executable path carrying a newline or an escape wrote a second
			// line into the log, or a sequence the operator's terminal ran.
			audit().Warn("toktop: cannot read the running executable, so a rebuild will not be picked up",
				"path", logcfg.Field(core.RedactHome(exePath), logcfg.FieldCap),
				"error", logcfg.RedactedField(err.Error(), logcfg.FieldCap))
		case err == nil && down:
			down = false
			audit().Info("toktop: the running executable is readable again")
		}
		if err == nil {
			if first {
				prev = id
				first = false
			} else if id != prev {
				onChange()
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// auditLog is the logger these lines go to; a test swaps it for a handler it
// can read.
var auditLog = logcfg.NewSwapLogger(logcfg.Logger)

func audit() *slog.Logger { return auditLog.Logger() }

func statIdentity(path string) (identity, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return identity{}, err
	}
	dev, ino := fileID(path, fi)
	return identity{
		dev:        dev,
		ino:        ino,
		size:       fi.Size(),
		mtimeNanos: fi.ModTime().UnixNano(),
	}, nil
}
