// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

// The response-body handling the engine clients share: reading out the tail of
// a body the caller stopped reading so net/http can reuse the connection, and
// rendering the failure a non-200 response carries. Both the polling and the
// discovery clients need them, and the two spellings they had drifted into one
// another, so one definition of each lives here.

package bearer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// DrainCap bounds the tail DrainAndClose and StatusError throw away so a
// connection can be reused. The bytes go to io.Discard, so this bounds time
// rather than memory: an endpoint streaming an endless body would otherwise
// hold the call on a read that answers nothing. Past the cap the connection is
// simply not reused, which is what closing an undrained body did anyway.
const DrainCap = 64 << 10

// DrainAndClose reads out the tail of a body the caller stopped reading and
// then closes it. net/http only returns a connection to the idle pool when its
// body is closed at EOF, so a decode that stops at the end of the JSON value
// has to finish the transfer here, and so does a status line that read a
// bounded snippet of a body it then abandoned.
func DrainAndClose(body io.ReadCloser) {
	DrainAndCloseUpTo(body, DrainCap)
}

// DrainAndCloseUpTo is DrainAndClose with the caller's own bound instead of
// DrainCap, for a caller whose read was itself bounded wider than DrainCap:
// a stream the probe stopped at its token cap had up to its whole read bound
// left unread, so a 64 KiB drain left most of it on the wire and the
// connection went to TIME_WAIT anyway. The bound still caps the copy, so an
// endpoint streaming forever costs the cap and not the client timeout.
func DrainAndCloseUpTo(body io.ReadCloser, limit int64) {
	drainUpTo(body, limit)
}

// DrainDeadline bounds how long a drain waits for a body whose peer has
// gone quiet. A probe hangs up on a live generation: the peer is still
// producing, or has stopped producing and left the response open, and
// either way a synchronous drain reads until the peer's next byte or the
// client timeout. The deadline turns that into at most this wait, after
// which the body is closed undrained and the connection is not reused,
// which is what a bare Close did.
const DrainDeadline = 1 * time.Second

// drainUpTo copies up to limit bytes out of body and closes it. With a
// deadline, the copy runs in the background and the body is closed when it
// expires, which unblocks the copy's Read at once; the goroutine then
// exits on its own. Without one it is a plain bounded copy, as
// DrainAndClose has always been for bodies already complete.
func drainUpTo(body io.ReadCloser, limit int64) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, limit))
	body.Close()
}

func drainCtx(body io.ReadCloser, limit int64, ctx context.Context) {
	if limit <= 0 {
		body.Close()
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(io.Discard, io.LimitReader(body, limit))
	}()
	timer := time.NewTimer(DrainDeadline)
	defer timer.Stop()
	select {
	case <-done:
	case <-ctx.Done():
		body.Close()
		<-done
	case <-timer.C:
		body.Close()
		<-done
	}
	body.Close()
}

// DrainAndCloseCtx is DrainAndCloseUpTo bounded in time as well as bytes:
// bytes already on the wire drain to EOF promptly, while a peer paused
// mid-body costs at most DrainDeadline (or ctx, whichever ends first)
// rather than holding the caller on a read that answers nothing.
func DrainAndCloseCtx(body io.ReadCloser, limit int64, ctx context.Context) {
	drainCtx(body, limit, ctx)
}

// StatusError renders the failure a non-200 engine response carries: the
// request URL, the status, and a bounded snippet of the body when it has one.
// A body that stopped partway is a fragment rather than what the engine said,
// so the cause is wrapped rather than spelled into the text, and a caller can
// still tell a truncated transfer from a bad payload.
func StatusError(url string, resp *http.Response) error {
	b, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*core.SnippetCap))
	msg := fmt.Sprintf("%s: http %s", url, core.HTTPStatus(resp.Status))
	if s := core.Snippet(b); s != "" {
		msg += ": " + s
	}
	if rerr != nil {
		return fmt.Errorf("%s: %w", msg, rerr)
	}
	return errors.New(msg)
}
