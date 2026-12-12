# toktop.ai

One Worker, one page, no build step.

```
make site-deploy    # from the repo root: deploy, then wait for /health to answer ok
make site-rollback  # undo the last deploy, back to the version before it, then wait for /health
```

Both targets pin the wrangler version (the Makefile's `WRANGLER`, read by the
target) and the bun version (`.bun-version`, the same file CI installs), so a
deploy cannot depend on whatever happens to be on the operator's PATH. Both
take `.toktop-site/site.lock` and both wait for `/health` when they finish, so neither
a rollback nor a deploy can report success over a site that is not answering.
The `/health` wait is a `curl`, so both targets refuse to start without one:
a missing curl fails every attempt for a reason that has nothing to do with
the site, and the poll would end reporting "the site is not serving", which
points the operator at a deploy that published perfectly.
Deploy credentials come from the environment (`CLOUDFLARE_API_TOKEN` plus
`CLOUDFLARE_ACCOUNT_ID` for the account that owns the Worker, or a
`wrangler` login already on the machine); nothing about them is written to
this repo.

`make site-deploy` also refuses to run while the Worker, its captures or
`site/wrangler.jsonc` hold an uncommitted change (`make check-deploy-source`), the rule a release already
applies to the binaries. A rollback undoes an upload, not the edit behind it,
so a Worker or a capture that is only on the operator's machine would come
back on the next deploy and go to production held by no commit. Pass
`ALLOW_DIRTY=1` to deploy anyway, and the deploy says so in the manifest
below rather than passing it over. What a deploy uploaded is recorded in
`.toktop-site/site.deployed/manifest`: the commit, the `wrangler` and `bun` pins, and
the digests of `worker.js` and of the captures. A rollback moves that
directory to `.toktop-site/site.rolled-back` with the manifest still in it, so the
version that was undone is on record too. Both are under `.toktop-site/`,
outside `dist/`, so no build sweep that empties `dist/` can take them.

`make site-rollback` runs once. `wrangler rollback` with no version undoes
whichever deployment is most recent, whoever shipped it, so running the undo
twice rolls back a rollback and puts the version that broke back on the site.
A deploy that reported success leaves `.toktop-site/site.deployed` behind, and a
rollback moves it to `.toktop-site/site.rolled-back`: a second rollback finds that,
says the first undo is already on record, and exits 0 without calling wrangler
at all. The one exception is a `wrangler` failure the run reported, such as
missing credentials or no network: that arm puts the record back before exiting,
so fixing the cause and running `make site-rollback` again retries the undo
instead of reading it as done. A failure in the `/health` poll after `wrangler`
reported success keeps the moved record, because the platform has answered and a
retry would undo the undo. Neither marker means this machine deployed nothing that is serving, or
is not the checkout that did, and that is the state where the site is broken
and this target cannot reach the undo by itself: it prints the deployment list
to read, the pinned command to run once against a version read from it, and the
other ways back, then exits 2 rather than 0, because a bad Worker left live
behind an exit code that reads "nothing to do" is the outcome the run exists to
prevent. It stops there on purpose: only the deployment list says which version
to go back to, and a rollback guessed at on the wrong machine is the damage the
markers exist to prevent. The markers are directories under `.toktop-site/`,
outside `dist/`, so `make dist-clean` and `make clean` cannot take them even
by accident: a sweep that empties the build directory leaves this directory
alone because it never looks there. A clean that took them would put every
rollback into that exit-2 state, which is why a routine clean, the first
thing somebody runs when the site looks wrong, must not reach them. The
deploy lock is held the same way, and `make clean` refuses while it is held:
removing `.toktop-site/` out from under a running deploy would free a lock
nobody is watching and let a second upload race the first. They record what
this tree did, not what the site is serving, so a rollback from a machine that
never ran `make site-deploy` is a question answered on the platform's list, not
a guess this target makes.

`worker.js` holds the HTML: it is a template literal, so there is nothing to
bundle. The palette lives in the `DARK` and `LIGHT` objects at the top of that
file, and the CSS, the light scheme and the favicon all interpolate from them:
toktop is a terminal, and a hex written into a rule is the start of a second
palette. The same colors are the TUI's (`internal/ui/theme.go`) and the capture
renderer's (`scripts/screenshot.py`); the three files are in three languages, so
`bun test site/` is what keeps them one palette, and it fails on a hex that
drifts, on a one-off hex in a rule, and on a violet anywhere in the three.

The type is the same idea: the `--fs-*` steps in `:root` are the only place
the page writes a size, one per level from `--fs-micro` to `--fs-h1`, and
`bun test site/` checks the steps descend and that no rule sizes text in
its own rems (the h1's bare `2rem` inside the `max-width: 640px` query
is the one exemption it allows). The page has no uppercase, no tracking and
no color change on a level, so size is what marks one; a step out of order or
a size written in a rule is a heading the eye can no longer find. Weight marks
the top of the scale and nothing below it: the h1 and the wordmark are the
page's only 700, because the terminal draws its own title bold
(`internal/ui/theme.go`) and at the default weight the largest type on the
page read lighter than the wordmark directly above it. Every rule below the h1
is one weight down, 600, so weight says which band of the scale a rule is in
rather than repeating what its size already says.

The page is set in one family, `--mono`, and that token names a family for
every script the page can be read in, not only the Latin ones. A run no family
covers falls to the generic `monospace` keyword, which is the platform's choice
rather than the page's: a proportional-metrics face on some systems, boxes on a
desktop with no matching family, and the code blocks on the page are laid out
in columns. Naming the families loads no font file, they are the ones the
reader already has.

The vertical rhythm is the same idea turned down a notch: `--space-tight`,
`--space-section` and `--space-runout` in `:root` are the only places the page
writes a gap between sections. A literal in each rule that wants one leaves a
page with nothing to retune, and the copies drift; `bun test site/` fails on
a section gap written as a rem.

The layout follows the capture it is showing: the four panes under "What it
shows" are laid out the way the dashboard lays them out, with System running
the full width where the dashboard's SYS strip does, because its specimen is
the longest line on the page. Four equal cells would be a card grid, and a
card grid is not this product; each pane is a top rule over text on the page
background, with no panel fill and no box on the other three sides. The
browser's own chrome is the page's
palette too, through one `theme-color` per scheme, so a phone's address bar
and overscroll glow are the terminal's background rather than a second
system drawn over it. Neither costs a byte of JavaScript, and the only
script on the page is the bar measurement at the end of the body, which
observes one element and writes one custom property.

`docs/openapi-site.yaml` is the same surface in OpenAPI 3.1, for a generated
client; a test in `worker.test.js` fails when a served path or an answer is
missing from it, the way `internal/ingest` pins `docs/openapi.yaml`.

The Worker answers `/health` with `ok` for uptime checks, serves the
dashboard capture from `public/` at `/dashboard.png`, `/dashboard.avif`,
`/dashboard-1280.avif`, `/dashboard-768.avif`, `/dashboard.webp`,
`/dashboard-1280.webp`, `/dashboard-768.webp` and `/dashboard-card.png`,
and answers every other path with the page (a one-page site should not 404
on a typo). `/favicon.ico` is the one exception, and it has to be: a crawler, a
bookmark or a client that ignored the `<link rel="icon">` data URI asks for
that path blind, and the catch-all used to answer it with the whole page,
thirteen kilobytes of `text/html` for a request that wants an image (the
sizes test below is what the page costs today). The Worker answers it with
the icon the page already carries inline, from the same bytes, with no asset
binding and no second request, and a browser that reads the `<link>` still
fetches nothing at all. The answer carries a strong `ETag` derived from the
icon's own bytes and revalidates to a bodyless `304`, because a client that
asks for the path blind asks again on every visit; it is separate from the
page's validator, so holding one never revalidates the other. Wrong methods
are `405` with `Allow: GET, HEAD` and a body naming the path and the methods
it takes (`method not allowed; /favicon.ico accepts GET, HEAD, not POST`),
the envelope the ingest port's `404` and `405` use, so a client written
against either surface parses one reason instead of two.
`/health` reports
`degraded` with a `503` while the captures are not being served, rather than
`ok`: the page still serves then, but every capture it shows is a 404, so a
probe saying `ok` describes a site nobody can use. A deploy that shipped
without its assets therefore fails `make site-deploy` instead of passing on a
green probe. A binding is not a capture, so the probe reads the store rather
than trusting the binding: it asks for the share card, the one capture a
request from outside the page always fetches, and a `404`, a `5xx` or a store
that throws is the same `degraded` with the reason named in the body and the
line. The read is one `HEAD` per probe, against a store that answers it from
the edge cache. That degraded answer is a failure, so it is logged as one
(`health-degraded`, the one event the refusal cap skips): the missing binding
or the missing files are deploy-level faults, and on a site taking no image
traffic the probe's own answer is the only thing naming it. The healthy answer logs
nothing, as every served answer does.
Image paths
without an asset binding, and 404/5xx from the asset store, are `no-store`
so a missing file is not cached as a day-long success. Error bodies are
`text/plain`, matching `/health`: a failure the asset store reports is
rewritten into that envelope, status kept, rather than passing the store's
own HTML error page through at an image path. Every one of them is a single
line ending in a newline, the shape `/health` answers `ok` in, so a client
reading a failure the way it reads the probe gets a whole reason whichever
status it was given; the newline and the `Content-Length` beside it are
computed from the same bytes. A `HEAD` that fails answers with
those same headers and no body, as a served `HEAD` does, and reports the
length the body it withheld would have had, as `/health` and the page already
do.

The page carries an ETag derived from its own bytes: reloads and visits
past the five-minute freshness window answer with an empty 304 instead of
resending the body, and `stale-while-revalidate` lets returning browsers paint
from their copy while that check runs. The revalidate window is an hour, the
one the captures use, and it is how long a returning browser can paint a page
from before the deploy that replaced it. The validator is weak (`W/`) because
the page ships in several encodings under one URL, which one strong tag may
not span.

## Scripts and the policy that admits them

The page carries exactly one script, at the end of the body: a
`ResizeObserver` that measures the sticky bar's height and writes it as the
`--bar-h` custom property the scroll offset reads, so an anchor jump clears
the bar at any viewport width and text size. Nothing about it is
caller-shaped and it opens no connection; a reader with scripting off gets
the over-clearing `--bar-h` fallback in `:root` and a readable page.

Admitting it is a CSP hash rather than `unsafe-inline`. `SCRIPT_HASH` in
`worker.js` is the SHA-256 of the script's own served text, interpolated
into `script-src` beside `default-src 'none'`, so the one script runs and
everything else does not. The two halves are pinned against the bytes the
Worker actually serves by `worker.test.js`: one test recomputes the digest
from the served page and refuses `script-src 'unsafe-inline'` and any
wildcard, and the other asserts the page carries a single script, that it is
not async, and that it only observes `.bar` and writes an offset. Editing
the script without re-reading the hash fails a test rather than silently
disabling the measurement.

## Encoding

Clients that advertise brotli, zstd, or gzip get a cached compressed body.
Compression starts inside a request, not during module initialization, so
Worker stream APIs run in a request context. Only completed bytes are shared
across requests; the in-flight build is shared too, because the cache holds the
promise rather than the value, so a burst of cold requests waits on one
pipeline instead of each starting its own. Clients that advertise none of those
get the identity bytes. Among the encodings a client accepts,
the smallest body at the highest q-value wins, so a typical `gzip, deflate,
br, zstd` request is answered with brotli rather than gzip. That ranking is a
constant list in the Worker rather than a comparison of bodies, because the
page is a constant too: brotli, then gzip, then zstd, sized under the pinned
bun and measured at the bottom of this file. zstd
lands behind gzip here, so a client that named only `zstd, gzip` still gets
gzip. Unlisted identity
is a fallback, not a preference over accepted compression: `gzip;q=0.5` now
transfers the gzip body rather than the full page in the local Worker response
test.
An explicit identity preference is respected. Refusing all available encodings
returns an uncacheable 406, including conditional requests; HEAD has no body.

Source comments
in the HTML and CSS stay in `worker.js` and are stripped before the page is
hashed, compressed, or sent. Every page response carries
`Vary: Accept-Encoding` (the `406` included), so caches never hand a compressed
page to a client that cannot decode it. The image, favicon and health paths
serve a single fixed representation each and carry no `Vary`.

A coding is built the first time a client asks for it and kept for the
isolate's life, so a cold isolate that serves brotli pays the brotli build
alone: measured against this page, brotli takes 23 ms, gzip 0.7 ms and zstd
4 ms, and building all three inside the request that only needs one of them
charged every visitor the lot. The build a request wants is started before
the negotiation finishes, and one it will not send is never started.

Answers that carry no body are decided before any build runs. A 406 comes from
what the Worker offers (`identity` plus `br`, `zstd` and `gzip`) read against
`Accept-Encoding`, and a 304 from `If-None-Match`, so neither waits on a coding
it will not send. An isolate that only ever serves revalidations never
builds a representation at all, and the reload after a deploy is answered off
the isolate's first request rather than after a pipeline. A client whose only
acceptable coding the runtime cannot build falls through to the next one it
named, and gets its 406 only when none of them can be built; the offer check
answers the refusals a client can state up front.

## Timing

Every answer carries `Server-Timing: edge;dur=<ms>`, the time the
Worker spent before writing the response, failures included: a failed request
is the one a visitor reports, and a timing series that covered only the served
requests would describe exactly the ones nobody is asking about. A byte-count
test cannot see a
regression here: the page can send the same bytes slowly. With the
header, a RUM script or a visitor's own devtools reads the edge's share of
time to first byte on the connection they actually had, and no third party
has to be added to the page to collect it.

## Logs

`wrangler.jsonc` turns on Cloudflare Workers observability with invocation
logs off, so `console.error` lands in Workers Logs and a request does not: an
invocation log records every request with the visitor's IP address and user
agent, and the site never needed one. The Worker writes one JSON object per
line there, and
nothing else: a served page, its 304s and its images are the steady state, and
a line per visit would bury the few that name a broken deploy.

| `event` | means |
| --- | --- |
| `unhandled` | a throw reached the top of `fetch`; the client gets a plain 500 instead of the edge's opaque 1101 page. The `error` names the throw and the `stack`, when the thrown value carries one, is folded onto the same line: the request that caused it is a visitor's on an isolate that is gone by the time anyone reads the line, so the frames are the only thing that says which deploy threw |
| `asset-missing` | the asset store answered 404 or 410 for a capture, the client gets the same `not found` either way |
| `asset-store-error` | the asset store answered 4xx other than 404/410, or 5xx |
| `asset-store-unreadable` | the asset store threw instead of answering, and the client gets a `text/plain` reason. The `error` names the throw and the `stack` says where, the way `unhandled`'s does: the store's own exception text names the deploy's internals, so it goes to the log and the response carries the sanitized reason only. This is the one event that names no `status`: the store never gave one |
| `assets-unbound` | an image path was requested with no asset binding, so every capture is a 404 and `/health` reports `degraded` |
| `coding-dropped` | one compression format failed to build; the page is served at its uncompressed size, and the `stack` says where the build died |
| `health-degraded` | `/health` answered 503 because the captures are not served: no binding, or the store cannot produce the share card. The `reason` field says which; the healthy answer logs nothing |
| `method-not-allowed` | a method the path does not take, on the page or on an image |
| `not-acceptable` | the client refused every encoding the isolate can produce, so the page cannot be sent to it at all |

Every request line carries the same fields: `event`, the request's ray under
`ray` (empty off Cloudflare), its `method` and `path`, the `duration_ms` the
edge spent getting there, the `status` the client was given, and whatever
reason the event adds. A filter on method, path or status works across every
event but two. `coding-dropped` names the build that failed rather than the
answer the client was given, so it carries no status (the fallback coding
decides it afterwards), and the request that asked for it is the first one on
the line, so the ray and the fields filter on. `asset-store-unreadable` is
logged from the catch that would have answered, so it carries the `path` that
was being read and neither `method`, `duration_ms` nor `status`. That is
the pivot from a failure
a visitor reports to the edge request behind it: filter Workers Logs on
`event`, then search the ray in the visitor's response headers. Past 20 lines
for one `event` in an isolate the Worker writes one more line, carrying
`dropped_after` instead of the request fields, and then stops: a client can
repeat a 405 or a 406 one request at a time, and an unearned line per request
buries the few lines an operator reads. The answer is unchanged, so the cap
costs the log nothing a client can act on. `health-degraded` is the one event
the cap skips: a probe drives it, not a client, so its volume is the probe
interval rather than traffic. It is also the only line a site shipping without
its captures writes (no image traffic, no errors, every page a 200), so capped
it would report the first minutes of every isolate and go quiet for the rest
of a day-long outage. A `405` or a
`406` is rare next to the served requests and names a client the edge cannot
serve, which is a report an operator gets rather than a broken deploy, so
both are logged; the served page, its 304s and its images are the ones that
stay silent.

## Performance budget

One request for the page, no JavaScript beyond the bar-measuring script, no
webfonts, inline CSS only. The
hero is the real dashboard capture: AVIF (45,475 bytes at 1920px, 25,343 at
1280px, 10,600 at 768px), then WebP (82,090 / 48,812 / 22,472 bytes), then
the full-size PNG for a client that speaks neither. A phone lays the figure
out at about 360 CSS px,
so the 768w candidate is the slot a 2x screen takes: without it every phone
rounded up to 1280w and fetched 25,343 bytes to fill 722 of them, which is the
58% the 768w AVIF saves. A 3x phone (1083 device pixels) and a 1x desktop
(1216) still take 1280w, and 1920w remains the 2x desktop slot.
For public visitors, including mobile networks, `sizes` follows the body
gutters, figure borders, and 76rem column cap rather than declaring a desktop
width on tablets. Each format retains its 768w, 1280w and 1920w candidates.
Served from
this Worker so a deploy updates share cards and the page together.
`wrangler.jsonc` sets `run_worker_first` so those image paths hit the Worker
(cache headers, HSTS, 405s) instead of Cloudflare's asset pipeline, and
`public/` carries no `_headers` of its own: two files setting the same policy
is one of them drifting.

Captures are cached `max-age=86400, stale-while-revalidate=3600`. They are
served under stable names rather than content-hashed ones, so revalidation is
the only thing that can retire the copy a browser holds when a deploy
re-captures; the hour bounds how long a returning browser keeps showing the
previous screenshot, and costs one conditional request on a visit that is
already past `max-age`.
Measured
against the current source with Bun 1.4.2: 15,223 bytes identity / 5,515 gzip /
4,668 brotli for the HTML, still inside the
~14 KB initial congestion window. A phone's whole visit is those 4,668 bytes
plus the 10,600-byte 768w capture, 15,268 bytes in two requests; that pair has
a ceiling of its own in the same test, next to the per-asset ones, because
each half can pass its own limit while the visit still gets heavy. The PNG
original is the one download no
srcset narrows, so it carries a ceiling of its own in the same test.

The AVIF candidates are encoded at `-q 32`, which is where this capture stops
paying: 10,600 bytes at 768w against 13,563 at `-q 40`, at 30.0 dB PSNR
against the resized source. The page draws that candidate into about 662 device
pixels, so the browser downscales it and the difference is not on screen at the
size anyone reads it. 4:2:0 was measured for the same widths and is not
smaller: the frame is mostly flat dark background, so there is little chroma to
subsample, and it costs luma detail on the text that is the picture. WebP
stays at `-quality 82`; a browser that reaches for it has no AVIF at all and
gets the better-looking of the two.

The share card is a fourth file, not a fifth srcset candidate: the og
crawlers fetch the one URL in `og:image` and draw it at card size, so
`dashboard-card.png` is the capture at 1200px, the width a
`summary_large_image` is laid out at. The capture is 262 flat colors, so the
palette PNG shows the same frame in 63,336 bytes where the 3240px original
takes 277,941: the pixels past 1200 were bytes every share downloaded and
never drew. Its width and weight are pinned in the same test, so a re-capture
that stops producing it fails there. The budget
is pinned by a test, so drift fails `bun test site/`; numbers above are
re-measurable with it:

```sh
bun test site/    # or `make site-check` from the repo root
```

The Worker and its tests are formatted and linted by biome (`biome.jsonc` at the
repo root, run by `make site-lint`, applied by `make site-fmt`; the version pin
is the Makefile's `BIOME`, which CI reads). The bun version is pinned in
`.bun-version`; CI reads the same file.

Routing is by custom domain (`toktop.ai`, `www.toktop.ai`) rather than a
route pattern, so Cloudflare manages the DNS record for both names, and
`workers_dev` is off (`site/wrangler.jsonc`), so the default
`*.workers.dev` name does not serve the same Worker. The zone's
MX and SPF records are Namecheap's email forwarding and are left alone.
