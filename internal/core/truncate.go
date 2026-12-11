// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

package core

import (
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/norm"
)

// ZWJ is the joiner an emoji ZWJ sequence is built from. It is kept by
// [SanitizeText] precisely so those sequences survive as one cluster, which
// makes it the one character a cut can strand: it joins what is on either
// side, so a joiner with nothing on one side of it has lost its partner.
const ZWJ = "\u200D"

// TruncateClusters caps s at n grapheme clusters, cutting only between
// clusters. A grapheme cluster is one user-perceived character: a base letter
// with its combining marks, an emoji ZWJ sequence, a flag built from two
// regional indicators. Cutting inside one renders garbage (a dangling
// zero-width joiner, half a flag), so length caps on retained text must move
// in whole clusters even though they are counted in code points.
//
// A cluster boundary is not always far enough back to avoid that garbage: a
// base letter with a trailing joiner is one cluster to uniseg and the emoji
// that joiner points at is the next, so capping at one cluster leaves the
// letter and an unpaired joiner. The joiners a cut strands are dropped, so
// the result never ends mid-character. n <= 0 yields "".
func TruncateClusters(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if uniseg.GraphemeClusterCount(s) <= n {
		return s // fits whole: a trailing joiner still has its partner
	}
	var b strings.Builder
	state := -1
	for remaining := n; remaining > 0 && s != ""; remaining-- {
		var cluster string
		cluster, s, _, state = uniseg.FirstGraphemeClusterInString(s, state)
		b.WriteString(cluster)
	}
	return strings.TrimRight(b.String(), ZWJ)
}

// TailClusters keeps the last n grapheme clusters of s, dropping whole
// clusters from the front. It is TruncateClusters for the ends of a string
// worth reading rather than its start: a peer's stderr tail is where the
// error is, and the reason it must not be a byte slice is the same. A cut at
// a byte offset lands inside a multi-byte sequence, and trimming the partial
// rune that leaves still lands inside a grapheme: an "e" whose U+0301
// combining acute fell on the wrong side prints as an unaccented letter, and
// a family emoji cut before its last element prints as a bare person. A cut
// that strands a ZWJ, at either end, is dropped for the reason
// TruncateClusters states. n <= 0 yields "".
func TailClusters(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if uniseg.GraphemeClusterCount(s) <= n {
		return s
	}
	drop := uniseg.GraphemeClusterCount(s) - n
	state := -1
	for ; drop > 0 && s != ""; drop-- {
		_, s, _, state = uniseg.FirstGraphemeClusterInString(s, state)
	}
	// The joiner a drop stranded at the head is the same loss TruncateClusters
	// guards, from the other end: a leading joiner stands for a character that
	// was not kept, and survives every fold downstream as a mark no reader
	// can name.
	return strings.TrimLeft(s, ZWJ)
}

// ClampField composes s to NFC and caps it at n grapheme clusters, cutting
// only between clusters. Identity fields (agent names, event ids) use this
// so "café" spelled NFD (e + combining acute) and NFC (precomposed) stay one
// name, and a retained emoji is never sliced in half. Ill-formed UTF-8 is
// dropped, the way SanitizeText drops it, so the result is always valid
// UTF-8: norm.NFC passes ill-formed bytes through unchanged, and a field
// handed raw bytes (a /proc comm, a JSON string Go decoded anyway) would
// otherwise store bytes no JSON encoder or terminal can carry. Dropping
// rather than replacing with U+FFFD matches the sanitizer every caller
// that runs one first already applies. n <= 0 yields "".
func ClampField(s string, n int) string {
	if !utf8.ValidString(s) {
		s = dropIllFormed(s)
	}
	s = norm.NFC.String(s)
	if n <= 0 {
		return ""
	}
	if len(s) <= n { // fast path: ASCII within cap, no scan
		return s
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return TruncateClusters(s, n)
}

// dropIllFormed returns s with every ill-formed UTF-8 byte removed, the
// dropping SanitizeText does on its slow path. A genuine U+FFFD (three
// bytes) is well-formed and stays.
func dropIllFormed(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			i++
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

// DropIllFormedBytes decodes b into text with every ill-formed UTF-8 byte
// removed, the byte-slice form of dropIllFormed above. A boundary that
// reads kernel or argv bytes (a cut comm, a command line) cannot leave a
// half rune in place: it would enter an identity key no other reader of
// the same process can produce, and a name that lost a byte matches no
// engine, which is the right answer for a process the reader cannot
// name. Valid input takes the plain conversion, so a sweep over every
// process on the host pays only for the strings it was already turning
// into text. One helper because the /proc walks in procs and agentusage
// each carried this conversion verbatim.
func DropIllFormedBytes(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return dropIllFormed(string(b))
}

// SnippetCap bounds how much of an error response body is quoted into
// failure messages.
const SnippetCap = 256

// ModelNameMax caps an engine-supplied model id. The id is server-chosen
// data: a /v1/models listing on a misbehaving or hostile engine answers with
// megabyte strings, and one of those would otherwise ride every snapshot, the
// probe request and the --json report at full length. HuggingFace ids fit in
// well under this.
const ModelNameMax = 256

// ModelsMax caps how many models one engine listing may contribute to a
// snapshot. The listings are decoded under jsonBodyMax, so a hostile or
// broken engine can pack ~100k one-char ids into 4 MiB; every one would
// otherwise ride every snapshot, the --json report and SelectModel's scan.
// No real engine lists anywhere near this many loaded models.
const ModelsMax = 1024

// ModelName is the one shape an engine-supplied model id takes in this
// program: trimmed, terminal-sanitized, folded to one line, composed to NFC,
// capped at ModelNameMax. Every
// ModelInfo built from a listing or a health endpoint goes through it, so an
// engine cannot put a control character or an unbounded string into the
// dashboard, into a probe body, or into the machine-readable report. The
// composition is CanonicalAgent's rule applied to the other identity string
// in this program: an id that reaches the probe body is one the probe sends
// back to the engine, so the two spellings of one id (a model directory
// derived from a macOS filesystem, NFD, beside a precomposed one from a JSON
// listing) must not be two ids here. NFC is a no-op on the ASCII ids every
// engine actually ships, so the composition costs nothing on the common case. The
// probe's own cap is the same bound, so a name that survives here is one the
// probe will send unchanged. A GPU's reported name takes the same shape: it is
// driver- and vendor-chosen text, two of its four sources are JSON, and
// SanitizeText keeps newlines, which is right for a block of text and wrong
// for a name the system panel measures with lipgloss.Width and splits on
// newlines.
func ModelName(s string) string {
	return ClampField(SingleLine(s), ModelNameMax)
}

// HTTPStatus folds an http.Response.Status line into text a single cell can
// carry. The status line is the one part of a hostile engine's answer that
// reaches a message unfolded: Go reads the reason phrase off the wire and only
// trims the leading space, so a listener squatting a discovered port can put a
// tab or a second line in it, and widthOf counts a tab as one cell while the
// terminal runs it to the next stop. The same fold a body gets through Snippet
// is what keeps the reason phrase one cell and one row.
func HTTPStatus(status string) string {
	return SingleLine(Snippet([]byte(status)))
}

// Snippet collapses raw bytes to at most SnippetCap characters (grapheme
// clusters) on one line, cutting between characters so a trailing emoji or
// accented letter from an engine's body is never sliced in half.
func Snippet(b []byte) string {
	s := strings.Join(strings.Fields(string(b)), " ")
	s = SanitizeText(s)
	return TruncateClusters(s, SnippetCap)
}
