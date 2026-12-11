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
	drain(body, DrainCap, nil)
}

// drainDeadline bounds how long a drain waits for a body whose peer has
// gone quiet. A probe hangs up on a live generation: the peer is still
// producing, or has stopped producing and left the response open, and
// either way a synchronous drain reads until the peer's next byte or the
// client timeout. The deadline turns that into at most this wait, after
// which the body is closed undrained and the connection is not reused,
// which is what a bare Close did.
const drainDeadline = 1 * time.Second

// drain copies up to limit bytes out of body and closes it, bounded in
// time as well as bytes: the copy runs in the background and the body is
// closed when the deadline (or ctx, when non-nil) expires, which unblocks
// the copy's Read at once; the goroutine then exits on its own. A plain
// synchronous copy here held every poll/discovery caller on a peer that
// answered headers then paused mid-body until the client timeout (1.5s
// poll, up to 5m selfupdate) — or past it when the request ctx outlived
// the client — so one paused engine pinned its poll goroutine per tick.
func drain(body io.ReadCloser, limit int64, ctx context.Context) {
	drainReader(body, body, limit, ctx)
}

// drainReader is drain over a head reader followed by body: head holds
// bytes already pulled off body (a decoder's buffer), which the tail to
// discard must include or the connection cannot return to the idle pool.
func drainReader(head io.Reader, body io.ReadCloser, limit int64, ctx context.Context) {
	if limit <= 0 {
		body.Close()
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(io.Discard, io.LimitReader(io.MultiReader(head, body), limit))
	}()
	timer := time.NewTimer(drainDeadline)
	defer timer.Stop()
	if ctx == nil {
		select {
		case <-done:
		case <-timer.C:
			body.Close()
			<-done
		}
	} else {
		select {
		case <-done:
		case <-ctx.Done():
			body.Close()
			<-done
		case <-timer.C:
			body.Close()
			<-done
		}
	}
	body.Close()
}

// DrainAndCloseCtx is DrainAndClose bounded in time as well as bytes:
// bytes already on the wire drain to EOF promptly, while a peer paused
// mid-body costs at most drainDeadline (or ctx, whichever ends first)
// rather than holding the caller on a read that answers nothing.
func DrainAndCloseCtx(body io.ReadCloser, limit int64, ctx context.Context) {
	drain(body, limit, ctx)
}

// DrainReaderAndCloseCtx is DrainAndCloseCtx for a caller that stopped
// reading through a buffered reader: head holds bytes already pulled off
// the body (a json.Decoder's Buffered), so the tail to discard is head
// followed by body. The time bound matters here exactly as it does for a
// plain body: a synchronous copy over this pair held getJSON on a peer
// that answered one JSON value then paused mid-body until the shared
// client's full timeout, every poll of a healthy-looking engine, where
// every other drain path in this package already gave up at drainDeadline
// and closed the body undrained. Closing the body is what unblocks the
// background copy on the deadline, so the goroutine always exits.
func DrainReaderAndCloseCtx(head io.Reader, body io.ReadCloser, limit int64, ctx context.Context) {
	drainReader(head, body, limit, ctx)
}

// StatusError renders the failure a non-200 engine response carries: the
// request URL, the status, and a bounded snippet of the body when it has one.
// A body that stopped partway is a fragment rather than what the engine said,
// so the cause is wrapped rather than spelled into the text, and a caller can
// still tell a truncated transfer from a bad payload.
//
// The request id StampCorrelation minted rides the message too: it is the
// one string every failure path already carries into an audit line (the
// "engine not answering" reason, a probe sample's Err), and a failure with
// no join key left the operator to correlate an engine-side failure by
// timestamp alone. The id is not a credential and admits nothing, so
// spelling it here leaks nothing the header did not already send; a
// response with no stamped request (resp.Request nil, a hand-built
// response) spells nothing, so an unstamped failure reads as it did.
func StatusError(url string, resp *http.Response) error {
	b, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*core.SnippetCap))
	msg := fmt.Sprintf("%s: http %s", url, core.HTTPStatus(resp.Status))
	// A 429 or 503 names the wait in Retry-After, the one number a retrying
	// caller acts on; spelling it here matches the probe's backoff, the
	// self-update quota hint and the site Worker's forwarded header, so
	// every surface that meets a throttled engine says the same thing.
	if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) && resp.Header.Get("Retry-After") != "" {
		msg += " (retry after " + resp.Header.Get("Retry-After") + ")"
	}
	msg += RequestSuffix(CorrelationID(resp))
	if s := core.Snippet(b); s != "" {
		msg += ": " + s
	}
	if rerr != nil {
		return fmt.Errorf("%s: %w", msg, rerr)
	}
	return errors.New(msg)
}
