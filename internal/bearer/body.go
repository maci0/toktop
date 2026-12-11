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
	"net/url"
	"strings"
	"time"

	"github.com/maci0/toktop/internal/core"
)

// DrainCap bounds the tail DrainAndClose and StatusError throw away so a
// connection can be reused. The bytes go to io.Discard, so this bounds time
// rather than memory: an endpoint streaming an endless body would otherwise
// hold the call on a read that answers nothing. Past the cap the connection is
// simply not reused, which is what closing an undrained body did anyway.
const DrainCap = 64 << 10

// EngineTransport returns the one transport every long-lived engine client
// shares (poll, scan, probe, update). Naming the shared pool in one place
// keeps idle connections pooled once rather than per client if a client is
// ever given its own transport clone: separate clones would each keep up
// to MaxIdleConnsPerHost idle connections aging out independently, and a
// discovered engine that never answers again would pin its half-dead
// connection in each pool that touched it. One transport, one pool, one
// idle timeout: a connection a peer closed mid-poll is evicted once and
// the next poll redials instead of reusing a corpse from a second pool.
//
// Proxy is confined to the hosts selfupdate fetches: engine polls target
// loopback, LAN, or SSH-forwarded addresses named by the operator or
// discovered on the local network, and routing those through an
// HTTP_PROXY/HTTPS_PROXY from the environment would hand a cleartext
// engine request (bearer included, on --add origins) to whatever the
// environment names as a proxy, and could never reach a LAN engine
// through a proxy in any case. GitHub release fetches keep the
// environment proxy: they are https to a fixed allowlist, and a proxy
// is the only egress on some networks. Every other host goes direct.
var engineTransport = func() *http.Transport {
	tr := &http.Transport{Proxy: engineProxy}
	if d, ok := http.DefaultTransport.(*http.Transport); ok {
		if clone := d.Clone(); clone != nil {
			clone.Proxy = engineProxy
			tr = clone
		}
	}
	return tr
}()

func EngineTransport() *http.Transport { return engineTransport }

// proxyEligible reports whether req may use the environment proxy: only
// https to the selfupdate hosts (github.com, api.github.com,
// *.githubusercontent.com, the allowlist in internal/selfupdate). All
// engine traffic goes direct.
func proxyEligible(req *http.Request) bool {
	if req.URL.Scheme != "https" {
		return false
	}
	host := core.FoldASCII(req.URL.Hostname())
	return host == "github.com" || host == "api.github.com" || strings.HasSuffix(host, ".githubusercontent.com")
}

func engineProxy(req *http.Request) (*url.URL, error) {
	if !proxyEligible(req) {
		return nil, nil
	}
	return http.ProxyFromEnvironment(req)
}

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
