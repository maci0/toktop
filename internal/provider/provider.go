// Package provider implements discovery and metric scraping for local
// inference backends: Ollama, vLLM, SGLang, TRT-LLM/Triton, llama.cpp,
// LM Studio, MLX, KoboldCpp and further engines fingerprinted by their HTTP
// surface, plus a generic OpenAI-compatible fallback. Metric scraping reads
// Prometheus /metrics where engines publish it.
package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maci0/toktop/internal/bearer"
	"github.com/maci0/toktop/internal/core"
	"github.com/rivo/uniseg"
)

// PollTimeout bounds a single HTTP request, including a metrics scrape and
// the concurrent /v1/models probe. It is also the budget the collector gives a
// whole poll, so a chain of requests inside one poll (the version chain
// probes /api/version, /version and /get_server_info in turn) shares this
// window rather than getting one per hop: the chain is cut short rather than
// allowed to outlive the poll that started it.
const PollTimeout = 1500 * time.Millisecond

// jsonBodyMax caps what a single engine JSON response may contribute to this
// process. A body past it is truncated and the decode then fails, so a runaway
// endpoint costs the frame its response rather than the process its memory.
// The text cap is textCap, which refuses rather than truncates.
const jsonBodyMax = 4 << 20

// Metrics is the raw engine state a single poll yields. Rates are derived by
// the collector from successive samples.
type Metrics struct {
	Models   []core.ModelInfo
	OutTotal float64 // generation tokens, monotonic counter
	InTotal  float64 // prompt tokens, monotonic counter
	Running  int
	Waiting  int
	KVPct    float64 // 0..100
	HasKV    bool
	TTFTms   float64 // engine-reported mean TTFT if it publishes one

	DirectOutPS    float64 // engine-reported instantaneous tok/s, if it publishes one
	HasDirectOutPS bool
	Version        string // engine software version, best effort

	// ScrapeErr is why one sub-request of an otherwise-answering poll failed,
	// folded and bounded like any other engine-supplied text before it leaves
	// this package. An engine can serve its model listing and still refuse or
	// time out on the Prometheus /metrics scrape: the poll succeeds, the
	// dashboard shows the engine healthy, and every throughput number is zero
	// because the counters that produce them never arrived. That is a
	// degraded engine, not a down one, so the poll cannot report it as an
	// error the collector turns into an outage; it carries the reason here and
	// the collector audits it on its own boundary. Empty when every
	// sub-request answered, which is the only case that costs a nil check.
	ScrapeErr string
}

// Provider is one inference backend the collector can poll.
type Provider struct {
	Label string
	Addr  string
	Kind  string
	Poll  func(ctx context.Context) (*Metrics, error)
}

var httpClient = &http.Client{Timeout: PollTimeout, Transport: bearer.EngineTransport(), CheckRedirect: bearer.CheckRedirect}

// get issues one authorized GET and returns a 200 response whose body the
// caller must close. A redirect error carries the last response along, so
// that body is closed here rather than leaked to the caller's error path.
func get(ctx context.Context, c *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}
	bearer.Apply(req)
	resp, err := c.Do(req)
	if err != nil {
		if resp != nil {
			bearer.DrainAndClose(resp.Body)
		}
		// A transport failure has no response for StatusError to read the
		// stamped id back off resp.Request, and a wrapped url.Error never
		// spells it either, so spell the request's own correlation id here:
		// the engine-not-answering audit line that renders this error is
		// the one place an operator can join a dead poll to the engine's
		// own log, and a missing id left that join to timestamp guessing
		// on exactly the connection-refused/timeout failures it hunts.
		return nil, fmt.Errorf("%s%s: %w", url, bearer.RequestSuffix(bearer.RequestID(req)), err)
	}
	if resp.StatusCode != http.StatusOK {
		err := bearer.StatusError(url, resp)
		// StatusError stops after the snippet it puts in the message, so the
		// body is left unread. Closing it there returns the connection to
		// TIME_WAIT rather than the idle pool, and the paths that hit this
		// most are the ones an engine in trouble takes: every refused or
		// failing poll paid a fresh dial, forever. The drain finishes the
		// transfer so the next request reuses the socket. Discovery does the
		// same on a dozen requests per candidate port: every decodeScanJSON
		// caller abandons the body at the end of the JSON value, and the body
		// of a /metrics exposition is read whole, so without the drain every
		// probe pays a fresh dial and leaves a socket in TIME_WAIT.
		bearer.DrainAndClose(resp.Body)
		return nil, err
	}
	return resp, nil
}

func getJSON(ctx context.Context, url string, out any) error {
	resp, err := get(ctx, httpClient, url)
	if err != nil {
		return err
	}
	defer bearer.DrainAndClose(resp.Body)
	// Explicit UTF-8 boundary: a BOM-prefixed body (a Windows-hosted engine
	// writing its JSON with a byte-order mark) is the same document, and
	// encoding/json rejects the BOM as an invalid leading character. Strip
	// one leading BOM, the ruling the transcript readers already make.
	br := bufio.NewReader(io.LimitReader(resp.Body, jsonBodyMax))
	if lead, _ := br.Peek(3); len(lead) == 3 && lead[0] == 0xef && lead[1] == 0xbb && lead[2] == 0xbf {
		_, _ = br.Discard(3)
	}
	dec := json.NewDecoder(br)
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%s: %w", url, err)
	}
	// Decode stops at the end of the JSON value, not at EOF, and net/http
	// only returns a connection to the idle pool when the body is closed at
	// EOF. Without the drain every poll pays a fresh dial and leaves a
	// socket in TIME_WAIT. The decoder's own buffer is drained with the body,
	// so the cap has to cover both. Bounded by the same cap as the discovery
	// drain, and for the same reason: this copy runs on the poll path, so an
	// engine that answers and then keeps the body open would otherwise cost
	// every poll the full client timeout instead of the cap. The drain is
	// time-bounded too (bearer.DrainReaderAndCloseCtx, ctx included): an
	// engine that answers correctly behind a paused tail cost every poll
	// the full client timeout under a plain synchronous copy here, the one
	// drain path that had not taken the drainDeadline bound every other
	// caller of bearer.drain already had.
	bearer.DrainReaderAndCloseCtx(dec.Buffered(), resp.Body, bearer.DrainCap, ctx)
	return nil
}

// textCap bounds a text scrape. A body past it is refused rather than
// truncated: a partial exposition parses into lower counters, and the
// collector reads a counter that fell as a restart, so the tokens in the
// truncated tail are lost for good. A JSON scrape needs no such guard, since
// a body cut mid-document fails to decode.
const textCap = 8 << 20

// getText fetches a URL with the given client; the caller's context bounds
// the request alongside any client timeout.
func getText(ctx context.Context, c *http.Client, url string) (string, error) {
	resp, err := get(ctx, c, url)
	if err != nil {
		return "", err
	}
	defer bearer.DrainAndClose(resp.Body)
	b, err := io.ReadAll(io.LimitReader(resp.Body, textCap+1))
	if err != nil {
		return "", fmt.Errorf("%s: %w", url, err)
	}
	if len(b) > textCap {
		return "", fmt.Errorf("%s: response over %d bytes", url, textCap)
	}
	return string(b), nil
}

// versionCache memoizes engine version discovery across polls. Deliberately
// not a sync.Once: an engine polled while still starting answers nothing,
// and caching that miss would blank the version readout for the whole
// session. Unresolved caches retry after versionRetry so an engine that
// never publishes a version is not probed on every scrape, and resolved
// ones are re-asked after versionRefresh so an engine replaced under a
// running dashboard does not report its old version until the next start.
//
// The mutex guards the three fields and nothing else: the probe runs with it
// released, so a stalled endpoint costs the fetch that asked it and not every
// other reader of the cache.
type versionCache struct {
	mu       sync.Mutex
	resolved bool
	val      string
	at       time.Time // last probe; a miss retries after versionRetry, a hit after versionRefresh
}

// versionNow is the clock every version cache ages its probe windows against.
// The retry and refresh spacing decides which polls reach the network at all,
// so on the wall clock a run's version traffic is a function of how long the
// process happened to be up: the same polls replayed from the same seed hit
// different endpoints, and a cache that expires mid-replay blanks the version
// readout for that frame. SetNow replaces it, so a replayed or simulated run
// expires the windows on its own timeline. Call it before Discover or Attach,
// the way the other SetNow seams are called before their Run. Guarded, because
// a poll running on another goroutine reads it on every fetch.
var versionClock = core.NewClock()

// SetNow overrides the clock the version caches time their retry and refresh
// windows against, restoring the wall clock for nil. It does not move request
// deadlines: those are real HTTP timeouts and belong to the wall clock.
func SetNow(fn func() time.Time) { versionClock.Set(fn) }

// versionRetry spaces out probes of an unresolved version. Retrying a miss
// every poll would add three HTTP round trips to every scrape of engines
// with no version endpoint.
const versionRetry = 30 * time.Second

// versionRefresh is how long a resolved version is reused before the engine
// is asked again. Engines are replaced under a running dashboard (a
// container re-pulled, an ollama upgrade, a remote host behind the forward
// restarted with a new image), and a hit kept for the process lifetime would
// report the old version until the operator quit and relaunched. The window
// is long because a version changes rarely and the probe is cheap next to
// the scrape that triggers it: three requests per engine per window, not
// three per poll.
const versionRefresh = 10 * time.Minute

// versionWindow is how long the last probe stands: a miss is retried on the
// short retry spacing, a hit on the long refresh spacing.
func versionWindow(resolved bool) time.Duration {
	if resolved {
		return versionRefresh
	}
	return versionRetry
}

// fetch probes common engine version endpoints and caches the first success.
// Engines differ wildly here: /api/version (Ollama-style), /version (vLLM,
// llama.cpp), /get_server_info (SGLang embeds one).
//
// The probe runs with c.mu released. It is up to three HTTP round trips under
// the caller's context, and holding the cache mutex across them pins every
// other reader of this cache for the whole chain: a version cache is shared by
// a provider's poll and by an ad-hoc Identify, and one engine that stalls on
// /api/version would then block the /version answer behind it as well.
// versionClock.Now() is called with no lock held for the same reason it is
// documented that way: it is caller-supplied, and a simulated clock takes the
// demo source's own mutex.
func (c *versionCache) fetch(ctx context.Context, base string) string {
	now := versionClock.Now()
	if v, fresh := c.fresh(now); fresh {
		return v
	}
	val, resolved := probeVersion(ctx, base)
	c.mu.Lock()
	defer c.mu.Unlock()
	// A probe that finished behind a newer one stores nothing: the later
	// stamp is the one the window has to be measured from, and overwriting it
	// with an older one would age the entry by a whole extra refresh. Both
	// probes read the same endpoints, so the value is the same either way.
	// Sub, not After: both stamps come off versionInstant, which in
	// production carries a monotonic reading, and After compares wall
	// readings only. A forward NTP step between the two probes would
	// read the earlier stamp as the later one and keep its value for a
	// whole extra refresh; Sub keeps the order the probes finished in.
	if c.at.Sub(now) > 0 {
		return c.val
	}
	c.at = now
	if resolved {
		c.val, c.resolved = val, true
	}
	return c.val
}

// fresh reports the cached version when the window it was recorded in still
// stands, and whether the caller should probe instead. A cache that has never
// been written is not fresh, and neither is one whose last probe has aged out
// of versionWindow.
func (c *versionCache) fresh(now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A stamp ahead of now floors to zero age and would hold the cached
	// version for a whole extra window past the step; treat it as stale.
	if c.at.IsZero() || c.at.After(now) || core.Age(now, c.at) >= versionWindow(c.resolved) {
		return "", false
	}
	return c.val, true
}

// versionBodyMax bounds one version-probe body read. extractVersionField
// returns at most versionCap graphemes, and the JSON shapes it accepts
// (flat {"version":…} or one nested backend_version_info/server_info/
// versions object) hold that value within a few hundred bytes of the
// document the engines actually serve; getText's 8 MiB textCap sized the
// probe buffers for /metrics scrapes, not for a 128-grapheme version
// string, so a hostile or wedged engine answering /version with 8 MiB
// forced an 8 MiB allocation and copy on every probe (every versionRetry
// on a miss, every versionRefresh on a hit) to keep the first 128
// graphemes. Past this bound the body is refused whole, the way getText
// refuses a body past textCap, so a version buried past it reads as no
// version rather than as a truncated one. The bound is generous over the
// accepted shapes: the longest nest is {"backend_version_info":{
// "sglang_version":"<128 graphemes>"}} plus engine padding, well under
// 4 KiB even counting escaped \uXXXX spellings of every grapheme.
const versionBodyMax = 4 << 10

// probeVersion asks the engine's known version endpoints in turn and reports the
// first usable answer. Every request is bounded by ctx, so a chain against a
// wedged engine costs the caller's budget and not more.
func probeVersion(ctx context.Context, base string) (string, bool) {
	for _, path := range []string{"/api/version", "/version", "/get_server_info"} {
		resp, err := get(ctx, httpClient, base+path)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, versionBodyMax+1))
		bearer.DrainAndClose(resp.Body)
		if err != nil || len(b) > versionBodyMax {
			continue
		}
		if val := extractVersionField(string(b)); val != "" {
			return val, true
		}
	}
	return "", false
}

// versionCap is the bound capVersion applies, so every branch of
// extractVersionField shares it: the value is cached for versionRefresh and
// re-rendered every frame, so a hostile engine answering an 8 MB "version"
// member must not be able to hold it.
const versionCap = 128

// capVersion bounds a version string to versionCap grapheme clusters and
// strips what a terminal would interpret in it. The engine, not the operator,
// chooses the text. The cap counts clusters, so it never splits a multi-byte
// rune, a combining mark, or an emoji sequence. Sanitizing comes first:
// ClampField only normalizes, so the quoted and plain-text branches of
// extractVersionField would otherwise hand a bare invalid byte (an engine
// answering 0x8c and nothing else) straight through as the cached version.
// A version is one field on one line, so whitespace runs collapse to a single
// space: the quoted branch strips quotes but not what is between them, and an
// engine answering "\n" would otherwise buy itself a second row in the
// version readout.
func capVersion(s string) string {
	return core.ClampField(core.SingleLine(s), versionCap)
}

// extractVersionField pulls a "version" member out of JSON-ish bodies.
func extractVersionField(body string) string {
	// One leading BOM is stripped before the whitespace trim: TrimSpace does
	// not remove U+FEFF, so a BOM-prefixed version document (or a bare
	// BOM-prefixed plain version) missed the '{' test and the typed decode
	// refused it, blanking the version readout for a healthy engine.
	trimmed := strings.TrimSpace(strings.TrimPrefix(body, "\ufeff"))
	// Typed decode in place of map[string]any: the generic tree boxed a
	// value per member and copied the whole body through []byte(trimmed)
	// on every probe, to read one string of at most versionCap graphemes.
	// The typed shape decodes directly off the string's bytes (json.Unmarshal
	// takes []byte, so the conversion below is the one copy left, of the
	// versionBodyMax-bounded probe body) and allocates only for the
	// members present. Fields the typed shape does not model are skipped
	// by the decoder, which is the same reading the map gave: a nested
	// "version" object, a non-string version, or trailing junk all fall
	// through to the plain-text reject below exactly as before, because a
	// body that fails to decode as this shape, or that decodes with no
	// usable member, yields "" here rather than the prose branch — the
	// trimmed body starting with '{' never reaches it, and a bare quoted
	// or plain version never decodes as an object at all.
	if len(trimmed) > 0 && trimmed[0] == '{' {
		type nested struct {
			Version       *string `json:"version"`
			SglangVersion *string `json:"sglang_version"`
			VllmVersion   *string `json:"vllm_version"`
		}
		var doc struct {
			Version            *string `json:"version"`
			VersionCap         *string `json:"Version"`
			BackendVersionInfo *nested `json:"backend_version_info"`
			ServerInfo         *nested `json:"server_info"`
			Versions           *nested `json:"versions"`
		}
		if json.Unmarshal([]byte(trimmed), &doc) == nil {
			for _, s := range []*string{doc.Version, doc.VersionCap} {
				if s != nil && *s != "" {
					return capVersion(*s)
				}
			}
			for _, inner := range []*nested{doc.BackendVersionInfo, doc.ServerInfo, doc.Versions} {
				if inner == nil {
					continue
				}
				for _, s := range []*string{inner.Version, inner.SglangVersion, inner.VllmVersion} {
					if s != nil && *s != "" {
						return capVersion(*s)
					}
				}
			}
		}
		return ""
	}
	// llama.cpp /version may answer with a bare quoted string or plain text.
	// Cheap reject for a body that is not a version at all: past this many
	// characters the plain-text answer is not a version string either.
	//
	// Counted in grapheme clusters, not bytes or runes, because that is the
	// unit capVersion bounds this value in, and the two branches of
	// extractVersionField must not disagree about the same length: counted in
	// runes, 128 CJK characters are over the cap while 128 ASCII ones are not,
	// and 100 accented or ZWJ-joined clusters (200 runes) were dropped here
	// while capVersion would have kept all 100.
	if trimmed == "" || uniseg.GraphemeClusterCount(trimmed) > versionCap {
		return ""
	}
	if strings.HasPrefix(trimmed, "\"") && strings.HasSuffix(trimmed, "\"") {
		return capVersion(strings.Trim(trimmed, "\""))
	}
	if !strings.ContainsAny(trimmed, "{}\n") {
		return capVersion(trimmed)
	}
	return ""
}

// parseProm scrapes a minimal Prometheus text exposition into family values.
// Labeled series of the same family are summed; histograms contribute their
// _sum and _count families verbatim.
func parseProm(text string) map[string]float64 {
	fam := map[string]float64{}
	for line := range strings.SplitSeq(text, "\n") {
		line = trimSpaceByte(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, val, ok := splitMetric(line)
		if !ok || strings.HasSuffix(name, "_bucket") {
			continue
		}
		// Each series parsed finite, but the running family sum can still
		// overflow past MaxFloat64; keep the last good value rather than
		// let a poisoned family reach the stored totals and every derived
		// rate from here on.
		if sum := fam[name] + val; finite(sum) {
			fam[name] = sum
		}
	}
	return fam
}

// finite reports whether v is a usable measurement: NaN and ±Inf would
// poison downstream math and render as garbage.
func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// fastFloat parses an exposition value without strconv.ParseFloat's
// hexfloat/underscore/very-long-literal machinery. Prometheus values are
// decimal floats, so the common shapes decode with one integer/fraction
// accumulation and a single multiply by a power of ten; anything outside
// that shape falls back to ParseFloat verbatim, which keeps NaN/+Inf,
// hex, underscores and subnormal edges exactly as ParseFloat decided
// them (callers reject non-finite via finite).
func fastFloat(s string) (float64, error) {
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	neg := false
	i := 0
	if c := s[i]; c == '+' || c == '-' {
		neg = c == '-'
		i++
		if i >= len(s) {
			return 0, strconv.ErrSyntax
		}
	}
	if c := s[i]; c < '0' || c > '9' {
		return strconv.ParseFloat(s, 64)
	}
	var mant int64
	ndig := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if ndig >= 18 {
			return strconv.ParseFloat(s, 64)
		}
		mant = mant*10 + int64(s[i]-'0')
		ndig++
		i++
	}
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			if ndig >= 18 {
				return strconv.ParseFloat(s, 64)
			}
			mant = mant*10 + int64(s[i]-'0')
			ndig++
			fracDigits++
			i++
		}
		if i == start {
			return strconv.ParseFloat(s, 64)
		}
	}
	exp := 0
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		esign := 1
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			if s[i] == '-' {
				esign = -1
			}
			i++
		}
		if i >= len(s) {
			return strconv.ParseFloat(s, 64)
		}
		e := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			if e < 10000 {
				e = e*10 + int(s[i]-'0')
			}
			i++
		}
		exp = esign * e
	}
	if i != len(s) {
		return strconv.ParseFloat(s, 64)
	}
	p := exp - fracDigits
	if p < -22 || p > 22 {
		return strconv.ParseFloat(s, 64)
	}
	// A single multiply/divide is not correctly rounded once the mantissa
	// passes 2^53 (a 17-digit mantissa rounds on conversion, then again on
	// the scaling): "7.1" landed 1 ULP above ParseFloat's correctly
	// rounded value, the same misround large counters hit. The fast path
	// stays exact only while the mantissa converts losslessly; past that
	// hand the decimal to ParseFloat, which is rare in well-formed
	// expositions and bounded by splitMetric's first-value-run cut.
	if mant > 1<<53 {
		return strconv.ParseFloat(s, 64)
	}
	v := float64(mant)
	if p < 0 {
		v /= math.Pow10(-p)
	} else {
		v *= math.Pow10(p)
	}
	if neg {
		v = -v
	}
	return v, nil
}

// trimSpaceByte trims the ASCII whitespace a Prometheus exposition carries
// (space, tab, CR, LF) by byte. strings.TrimSpace decodes runes at both
// ends of every line -- thousands per scrape -- to reach the same tests;
// an exposition line is ASCII apart from label values, whose edge bytes
// are never this whitespace, so the cut matches on every byte the format
// produces.
func trimSpaceByte(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\r' || s[0] == '\n') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\r' || s[len(s)-1] == '\n') {
		s = s[:len(s)-1]
	}
	return s
}

// metricSeparator is the index of the space or tab between a metric's name
// (with any label block) and its value: the first separator seen outside a
// label block and outside a quoted label value. -1 when the line has none.
//
// The state machine is the byte-at-a-time scan this replaced, with each
// phase's walk replaced by memchr hops to the next byte that can change the
// phase: outside labels that is '{' or a separator, inside labels '"' or
// '}', inside quotes '"' or '\\' (the escaped byte is skipped whole, the
// way the scan's escaped flag consumed it). A scrape is thousands of lines
// per poll and this was 74% of parseProm's CPU in the BenchmarkScrapeProm
// profile, almost all of it switch steps over name and label bytes that
// cannot affect the answer. Quotes open only inside labels and braces
// inside quotes are inert, as they were there.
func metricSeparator(line string) int {
	for i := 0; i < len(line); {
		// Outside a label block: the next '{' opens one, the next
		// separator ends the name, and every other byte -- a stray '}'
		// or a '"' with no block around it -- is inert.
		j := firstOf3(line[i:], '{', ' ', '\t')
		if j < 0 {
			return -1
		}
		if line[i+j] != '{' {
			return i + j
		}
		i += j + 1
		// Inside the block: '"' opens a quoted value, '}' closes the
		// block, and '"' of a value is entered only from here. A
		// separator here is label text and counts for nothing.
	labels:
		for i < len(line) {
			k := firstOf2(line[i:], '"', '}')
			if k < 0 {
				return -1
			}
			if line[i+k] == '}' {
				i += k + 1
				break
			}
			i += k + 1 // past the opening quote
			// Inside a quoted value only '"' ends it and '\\' escapes
			// the next byte, quote included, which the scan consumed
			// without examining. Hop to whichever comes first; the
			// escaped byte is stepped over whole.
			for i < len(line) {
				m := firstOf2(line[i:], '\\', '"')
				if m < 0 {
					return -1
				}
				if line[i+m] == '"' {
					i += m + 1
					continue labels
				}
				i += m + 2
			}
			break labels
		}
	}
	return -1
}

// firstOf2 is the index of the first byte of either kind in s, or -1. The
// nearer of the two IndexByte searches wins, and the farther search is
// bounded to the bytes before it by slicing: left unbounded, the second
// search swept the rest of the line -- a quoted label's value, the metric
// name after it, everything the first search had already passed -- for an
// answer the slice had already ruled out. The slice costs nothing: it is
// the same backing bytes with a shorter length.
func firstOf2(s string, a, b byte) int {
	ia := strings.IndexByte(s, a)
	if ia >= 0 {
		s = s[:ia]
	}
	if ib := strings.IndexByte(s, b); ib >= 0 {
		return ib
	}
	return ia
}

// firstOf3 is firstOf2 for three kinds.
func firstOf3(s string, a, b, c byte) int {
	if i := firstOf2(s, a, b); i >= 0 {
		if ic := strings.IndexByte(s[:i], c); ic >= 0 {
			return ic
		}
		return i
	}
	return strings.IndexByte(s, c)
}

func splitMetric(line string) (string, float64, bool) {
	sp := metricSeparator(line)
	if sp < 0 {
		return "", 0, false
	}
	name := line[:sp]
	// The value is the first space-delimited run after the name. strings.Fields
	// built a slice holding every field on the line to read one of them: the
	// exposition carries thousands of lines per scrape and a vLLM poll
	// answers with thousands, so that was one slice plus one string header
	// per field per line, 98% of the allocations in the scrape path. The run
	// is cut here instead, and the rest of the line (the timestamp a
	// recording rule appends) is skipped the way Fields skipped it. One byte
	// pass, not TrimLeft plus IndexAny: IndexAny decodes runes, and this line
	// is ASCII apart from the label values the first loop already stepped
	// over.
	rest := line[sp:]
	for len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
		rest = rest[1:]
	}
	val := rest
	for i := 0; i < len(rest); i++ {
		if rest[i] == ' ' || rest[i] == '\t' {
			val = rest[:i]
			break
		}
	}
	if val == "" {
		return "", 0, false
	}
	v, err := fastFloat(val)
	if err != nil || name == "" {
		return "", 0, false
	}
	// The exposition format allows NaN/+Inf values (0/0 gauges on engines
	// that have not served yet); they would poison the summed family and,
	// through the stored totals, every derived rate from here on.
	if !finite(v) {
		return "", 0, false
	}
	if i := strings.IndexByte(name, '{'); i >= 0 {
		name = name[:i]
	}
	return name, v, true
}

// classify maps scraped families onto our Metrics using fuzzy, version-tolerant
// name matching across engines (vLLM, SGLang, Triton/TRT-LLM, llama.cpp…).
func classify(fam map[string]float64, m *Metrics) {
	// A busy vLLM publishes thousands of families per poll and only a handful
	// can match a branch below: every one of them names tokens, requests, a
	// cache or throughput. Filtering first (case-insensitively, so the common
	// path allocates nothing) keeps the lowercasing and the sort proportional
	// to the matches rather than to the exposition.
	// The map is keyed by the folded name, but only names that reach a branch
	// below are kept, and the loop below reads each match in sorted order:
	// collecting the kept names into a slice as they fold (rather than
	// materializing maps.Keys(lower) into a second slice and sorting it)
	// keeps one allocation for the names instead of two, and the sort stays
	// proportional to the matches either way.
	lower := make(map[string]float64, 16)
	names := make([]string, 0, 16)
	for k, v := range fam {
		n := core.FoldASCII(k)
		if !classifiable(n) {
			continue
		}
		if _, dup := lower[n]; !dup {
			names = append(names, n)
		}
		lower[n] = v
	}
	slices.Sort(names)
	// Iterate in sorted order: several names can contest one scalar field,
	// and random map order would flip the winner (and the rendered queue
	// depth or KV percentage) between polls on identical input. Sorting the
	// filtered names is the same order sorting all of them would give.
	for _, n := range names {
		v := lower[n]
		hasTok := strings.Contains(n, "token")
		switch {
		case hasTok && strings.Contains(n, "total"):
			outish := core.ContainsAny(n, "generat", "predict", "complet", "eval")
			inish := core.ContainsAny(n, "prompt", "input")
			switch {
			case inish:
				m.InTotal = max(v, 0) // counters are unsigned; a negative gauge is junk
			case outish:
				m.OutTotal = max(v, 0)
			}
		case strings.Contains(n, "token_usage"):
			if v >= 0 && v <= 1 { // SGLang: fraction of token pool in use
				m.KVPct = core.SatPct(v * 100)
				m.HasKV = true
			}
		case strings.Contains(n, "req") && core.ContainsAny(n, "run", "process", "active", "inflight") &&
			!core.ContainsAny(n, "time", "duration", "second"):
			m.Running = core.SatInt(v)
		case core.ContainsAny(n, "req") && core.ContainsAny(n, "wait", "queue", "pend") &&
			!core.ContainsAny(n, "time", "duration", "second"):
			m.Waiting = core.SatInt(v) // covers vLLM requests_waiting and SGLang num_queue_reqs
		case strings.Contains(n, "cache") && core.ContainsAny(n, "usage", "util", "ratio", "perc"):
			pct := v
			// A 0..1 fraction is rescaled to a percentage; a family that
			// publishes 0..100 passes through. The value is the only
			// evidence here: vLLM's own gpu_cache_usage_perc carries a
			// fraction, so a name test would misread it.
			if pct <= 1.0 {
				pct *= 100
			}
			if pct >= 0 && pct <= 100 {
				m.KVPct = core.SatPct(pct)
				m.HasKV = true
			}
		case strings.Contains(n, "time_to_first_token") && strings.HasSuffix(n, "_sum"):
			cnt := lower[strings.TrimSuffix(n, "_sum")+"_count"]
			if cnt > 0 {
				if ms := v / cnt * 1000; ms > 0 && finite(ms) { // junk means no reading; a denormal count overflows the mean
					m.TTFTms = core.SatTTFTms(ms)
				}
			}
		case strings.Contains(n, "throughput") && core.ContainsAny(n, "gen", "generation", "decode"):
			if v >= 0 && finite(v) {
				m.DirectOutPS = core.SatTokPS(v)
				m.HasDirectOutPS = true
			}
		}
	}
}

// classifiable reports whether a family name can reach any branch of classify.
// The four substrings are exactly what those branches test for, and
// "time_to_first_token" is covered by "token".
// This is the pre-filter that decides whether a family reaches classify's own
// tests. It takes the name already folded by the caller, so the fold of a
// family name happens once per poll rather than once here and once there.
// core.FoldASCII leaves an all-lowercase Prometheus name as it found it, so
// the filter allocates nothing in the common case.
func classifiable(folded string) bool {
	return strings.Contains(folded, "token") || strings.Contains(folded, "req") ||
		strings.Contains(folded, "cache") || strings.Contains(folded, "throughput")
}
