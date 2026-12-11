// Copyright (C) 2026 Marcel W. Wysocki
// SPDX-License-Identifier: MIT

// Run with `bun test site/` from the repository root (no other deps needed).

import { expect, test } from "bun:test";
import { createHash } from "node:crypto";
import { readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { inflateSync } from "node:zlib";

import worker from "./worker.js";

const ORIGIN = "https://toktop.ai";
// Regexes live at the top level: a literal inside a function is recompiled on
// every call, and the worker's own regexes are hoisted for the same reason.
const METHOD_RE = /^(GET|HEAD)$/;
const FONT_SIZE_RE = /font-size:\s*([^;}]+)/g;
const FONT_STEP_RE = /^var\(--fs-([\w-]+)\)$/;
// The selector opening the rule a bare font-size sits in, and the media block
// closing on a line of its own: the two ends of the phone query, which is
// where the one size written outside the scale is allowed to live.
const RULE_OPEN_RE = /([^{};]+)\{\s*$/;
const BLOCK_CLOSE_RE = /^\s*\}$/m;
const PALETTE_ENTRY_RE = /\d+/g;
const ANSI16_BLOCK_RE = /^ANSI16: dict\[int, RGB\] = \{([\s\S]*?)^\}/m;
const ANSI16_ENTRY_RE = /^\s*(\d+): (\(\d+, \d+, \d+\))/gm;
const EDGE_DUR_RE = /^edge;dur=(\d+)$/;
// A border on :hover draws a second line under a link's underline.
const HOVER_BORDER_RE = /a:hover[^}]*border-/;
// The Makefile build tags the install command has to match, the command
// itself, and the agent-name list agentusage/definitions.go declares.
const MAKE_TAGS_RE = /^TAGS\s+\?=\s*(\S+)/m;
const MAKE_ZONE_TAG_RE = /^ZONE_TAG\s*:?=\s*(\S+)/m;
const GO_INSTALL_RE = /go install[^<]*/;
const KNOWN_AGENTS_RE = /knownAgents = \[\]string\{([^}]*)\}/;
const QUOTED_NAME_RE = /"([\w-]+)"/g;
const DUR_SUFFIX_RE = /dur=\d+(?:\.\d+)?$/;
const IMG_TAG_RE = /<img\b[^>]*>/g;
// The transfer sizes site/README.md states as prose, and the phone visit it
// derives from them.
const README_SIZES_RE = /([\d,]+) bytes identity \/ ([\d,]+) gzip \/\s*([\d,]+) brotli/;
const README_VISIT_RE =
  /whole visit is those ([\d,]+) bytes[\s\S]*?([\d,]+) bytes in two requests/g;
// The phone-visit total as CONTRIBUTING.md and the Makefile both quote it: the
// bytes a phone's visit costs, right before "-byte visit". The Makefile wraps
// the phrase over two comment lines and CONTRIBUTING.md over one, so the gap
// between the words is free rather than a single space.
const VISIT_TOTAL_RE = /([\d,]+)-byte visit/;
const thousandsStripped = (value) => Number(value.replaceAll(",", ""));
// The h1 cursor's animation rule, and the parts of it that say whether the
// blink ever stops. Named apart from the tests that read them so a rule
// rewritten under them is a readable failure rather than a silent pass.
const BLINK_CURSOR_BLOCK_RE = /h1 \.cursor \{[^}]*animation:[^}]*\}/;
const INFINITE_RE = /\binfinite\b/;
const BLINK_CYCLES_RE = /step-end\s+(\d+)/;
const BLINK_PERIOD_RE = /blink\s+([\d.]+)s/;
const NAV_BLOCK_RE = /<nav\b[\s\S]*?<\/nav>/;
const NAV_LABELED_RE = /<nav aria-label="[^"]+">/;
const ANCHOR_TAG_RE = /<a\b[^>]*>/g;
const ARIA_LABEL_ATTR_RE = /aria-label=/;
const ARIA_LABELLEDBY_ATTR_RE = /aria-labelledby=/;
// A rule that takes the focus indicator off the skip link's target, and the
// shell prompt in the capture caption, which is decoration rather than part
// of the command it introduces.
const FOCUS_KILLED_RE = /main\s*:\s*focus[^{]*\{\s*outline:\s*none/;
const SHELL_PROMPT_RE = /<figcaption><span class="dim" aria-hidden="true">\$<\/span>/;
const KBD_RULE_RE = /kbd\s*\{[^}]*\}/;
// The one radius the page is allowed to draw, named in :root so that a second
// rounded box is argued for there rather than typed into whichever rule wanted
// one.
const RADIUS_RULE_RE = /border-radius:\s*([^;}]+)/g;
const RADIUS_TOKEN_RE = /--radius-key:\s*([\d.]+px);/;
const BAR_RULE_RE = /\.bar \{[^}]*\}/;
const NAV_CSS_RE = /nav \{[^}]*\}/;
const PRE_RULE_RE = /pre \{[^}]*\}/;
const paletteVarRE = (name) => new RegExp(`--dark-${name}: (#[0-9a-f]{6});`, "i");

// WCAG 2.x relative contrast between two #rrggbb values, the measure the
// page's own palette is held to: 4.5:1 for text, 3:1 for a control boundary.
const relLuminance = (hex) => {
  const ch = [0, 2, 4].map((i) => Number.parseInt(hex.slice(1 + i, 3 + i), 16) / 255);
  return ch
    .map((c) => (c <= 0.039_28 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
    .reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
};
const relContrast = (a, b) => {
  const [hi, lo] = [relLuminance(a), relLuminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};
const IMG_SIZE_RE = /width="(\d+)" height="(\d+)"/;
const INLINED_ICON_RE = /rel="icon" href="data:image\/svg\+xml;base64,([^"]+)"/;
// The h1 is the terminal's own bold title; the brand above it is bold too.
const H1_RULE_RE = /h1 \{ font-size: var\(--fs-h1\); font-weight: 700;/;
const BRAND_RULE_RE = /\.brand \{ font-weight: 700;/;
const FONT_WEIGHT_RE = /font-weight:\s*(\d+)/g;
const H1_RULE_END = "font-weight: 700; margin: 0; }";
const SPACE_STEP_RE = /--space-(?:tight|section|runout):\s*([\d.]+rem);/g;
const SECTION_GAP_RE = /h2 \{[^}]*margin: var\(--space-section\) 0 \.7rem;/;
const TIGHT_GAP_RE = /\.shot \+ h2, h2 \+ pre \+ h2 \{ margin-top: var\(--space-tight\); \}/;
const RUNOUT_GAP_RE = /footer \{ margin-top: var\(--space-runout\);/;
// A section gap written as a literal instead of one of the three steps above.
const LITERAL_GAP_RE = /margin(?:-top)?: [^;]*\b(?:1\.5|2\.8)rem\b/;
// Out of main, the footer carries the body column width itself.
const FOOTER_MAXWIDTH_RE = /footer \{[^}]*max-width: 76rem/;
// The role is the documented remedy for a list whose markers are removed.
const GRID_LIST_RE = /<ul class="grid" role="list">/;
const GRID_LIST_STYLE_RE = /\.grid \{[^}]*list-style: none/;
// The forced-colors block, and the two declarations that have to sit inside
// it. A skip link drawn on --panel over a --bg page is the one control a
// single-color system theme can erase, and the focus ring cannot keep the
// accent token once the browser is choosing the palette.
const FORCED_COLORS_BLOCK_RE = /@media \(forced-colors: active\) \{[\s\S]*?\n {2}\}/;
const FORCED_SKIP_LINK_RE = /\.skip-link \{[^}]*background: Highlight;[^}]*color: HighlightText;/;
const FORCED_OUTLINE_RE = /:focus-visible \{ outline-color: Highlight; \}/;
// The base rule the override sits beside: the skip link is only drawn once
// focused, so the override has to reach the same state.
const BASE_OUTLINE_RE = /:focus-visible \{ outline: 2px solid var\(--accent\);/;
// The one property that puts a panel back under author control while its text
// is still forced, which is the failure the block above exists to prevent.
const OPTED_OUT_RE = /forced-color-adjust:\s*none/;
// The terminal frame re-points the scheme it paints in; every scheme token its
// text can name has to be in that list.
const SHOT_FRAME_RE = /\.shot \{[^}]*\}/;
// The scroll offset the sticky bar clears, declared once on :root as the
// value a reader with scripting off gets, and the flexbox fact that decides
// whether the footer's longest token can leave the column at 320px.
const BAR_H_TOKEN_RE = /--bar-h:\s*([\d.]+)rem;/g;
const FOOTER_CHILDREN_RULE_RE = /footer > \* \{[^}]*\}/;
const SET_PROPERTY_RE = /setProperty\("--bar-h"/;
const SCRIPT_SRC_RE = /script-src '([^']+)'/;
const SCRIPT_WILDCARD_RE = /script-src[^;]*\*/;
const INLINE_SCRIPT_RE = /<script>([\s\S]*?)<\/script>/;
const SCRIPT_ATTRS_RE = /<script\b[^>]*>([\s\S]*?)<\/script>/g;
const ASYNC_ATTR_RE = /\b(?:async|defer)\b/;
const NETWORK_RE = /fetch|XMLHttpRequest/;
const EXTERNAL_SRC_RE = /<(?:script|link)\b[^>]*\bsrc=/;
const call = (headers = {}, init = {}) =>
  worker.fetch(
    new Request(ORIGIN + (init.path ?? "/"), {
      method: init.method ?? "GET",
      headers,
    }),
    init.env,
  );

const identityBody = await call().then((r) => r.text());

// The page is set in one font token, so that token is where script coverage is
// decided. A family named in it is matched per run, so one run in a script no
// family covers goes to the generic keyword, and there the platform's own
// monospace is what renders: a proportional face, which is the one thing the
// code blocks on the page cannot survive, or boxes.
const FONT_TOKEN_RE = /--mono:\s*([^;]+);/;
// A script the page has no family for, and the generic keyword it falls to.
const UNCOVERED_SCRIPTS = [
  ["CJK", "Noto Sans Mono CJK"],
  ["Cyrillic", "Noto Sans Mono"],
  ["Devanagari", "Noto Sans Mono Devanagari"],
  ["Arabic", "Noto Sans Arabic"],
];

async function decompress(bytes, format) {
  const out = await new Response(
    new Response(bytes).body.pipeThrough(new DecompressionStream(format)),
  ).arrayBuffer();
  return new TextDecoder().decode(out);
}

test("compression starts in a request and only completed bytes are reused", async () => {
  const NativeCompressionStream = globalThis.CompressionStream;
  let inRequest = false;
  let constructions = 0;
  globalThis.CompressionStream = new Proxy(NativeCompressionStream, {
    construct(target, args) {
      constructions++;
      if (!inRequest) {
        throw new Error("compression outside a request");
      }
      return Reflect.construct(target, args);
    },
  });
  try {
    const { default: freshWorker } = await import("./worker.js?request-context");
    expect(constructions).toBe(0);
    inRequest = true;
    const request = () =>
      new Request(ORIGIN, {
        headers: { "accept-encoding": "gzip" },
      });
    const [first, concurrent] = await Promise.all([
      freshWorker.fetch(request()),
      freshWorker.fetch(request()),
    ]);
    expect(first.headers.get("content-encoding")).toBe("gzip");
    const bytes = new Uint8Array(await first.arrayBuffer());
    expect(await decompress(bytes, "gzip")).toBe(identityBody);
    expect(new Uint8Array(await concurrent.arrayBuffer())).toEqual(bytes);
    // One build for the pair, not one each: the cache holds the in-flight
    // promise, so the concurrent request awaited this one's compression
    // instead of starting a second pipeline. One, not three: a client that
    // asked for gzip never pays the brotli and zstd builds.
    const afterFirst = constructions;
    expect(afterFirst).toBe(1);
    const second = await freshWorker.fetch(request());
    expect(new Uint8Array(await second.arrayBuffer())).toEqual(bytes);
    expect(constructions).toBe(afterFirst);
    // A coding is built when a client asks for it, so the brotli body is
    // built now and the gzip body is served from the first build.
    const brotli = await freshWorker.fetch(
      new Request(ORIGIN, { headers: { "accept-encoding": "br" } }),
    );
    expect(brotli.headers.get("content-encoding")).toBe("br");
    expect(await decompress(new Uint8Array(await brotli.arrayBuffer()), "brotli")).toBe(
      identityBody,
    );
    expect(constructions).toBe(2);
  } finally {
    globalThis.CompressionStream = NativeCompressionStream;
  }
});

// A 304 and a 406 carry no body, so neither may wait on the three compressed
// representations it will not send. The construction count is the observable:
// an isolate that only ever sees revalidations never builds a coding at all.
test("revalidation and refusal answer without building any representation", async () => {
  const NativeCompressionStream = globalThis.CompressionStream;
  let constructions = 0;
  globalThis.CompressionStream = new Proxy(NativeCompressionStream, {
    construct(target, args) {
      constructions++;
      return Reflect.construct(target, args);
    },
  });
  try {
    const etag = (await call()).headers.get("etag");
    // The conditional request is the first one the fresh isolate sees, so a
    // build here would show up as a nonzero count.
    const { default: freshWorker } = await import("./worker.js?no-build");
    expect(constructions).toBe(0);

    for (const headers of [
      { "if-none-match": etag },
      { "if-none-match": "*", "accept-encoding": "gzip" },
    ]) {
      const res = await freshWorker.fetch(new Request(ORIGIN, { headers }), {});
      expect(res.status).toBe(304);
      expect(await res.text()).toBe("");
      expect(constructions).toBe(0);
    }

    for (const ae of ["identity;q=0", "*;q=0", "deflate, identity;q=0"]) {
      const res = await freshWorker.fetch(
        new Request(ORIGIN, { headers: { "accept-encoding": ae } }),
        {},
      );
      expect(res.status).toBe(406);
      expect(constructions).toBe(0);
    }

    // The bytes are still there for a client that wants them, and the
    // isolate builds the one coding that client asked for.
    const body = await freshWorker.fetch(
      new Request(ORIGIN, { headers: { "accept-encoding": "gzip" } }),
      {},
    );
    expect(constructions).toBe(1);
    expect(await decompress(new Uint8Array(await body.arrayBuffer()), "gzip")).toBe(identityBody);
  } finally {
    globalThis.CompressionStream = NativeCompressionStream;
  }
});

test("no accept-encoding: identity body, no content-encoding", async () => {
  const res = await call();
  expect(res.status).toBe(200);
  expect(res.headers.get("content-encoding")).toBeNull();
  expect(await res.text()).toBe(identityBody);
});

test("single-coding clients get a body that decompresses to the page", async () => {
  for (const [ae, format] of [
    ["gzip", "gzip"],
    ["zstd", "zstd"],
    ["br", "brotli"],
  ]) {
    const res = await call({ "accept-encoding": ae });
    expect(res.status).toBe(200);
    expect(res.headers.get("content-encoding")).toBe(ae);
    const bytes = new Uint8Array(await res.arrayBuffer());
    expect(await decompress(bytes, format)).toBe(identityBody);
  }
});

test("page responses disable Workers automatic body encoding", async () => {
  const NativeResponse = globalThis.Response;
  const options = new WeakMap();
  globalThis.Response = new Proxy(NativeResponse, {
    construct(target, args) {
      const response = Reflect.construct(target, args);
      options.set(response, args[1]);
      return response;
    },
  });
  try {
    for (const [coding, format] of [
      ["gzip", "gzip"],
      ["br", "brotli"],
      ["zstd", "zstd"],
      ["identity", null],
    ]) {
      for (const method of ["GET", "HEAD"]) {
        const res = await call({ "accept-encoding": coding }, { method });
        expect(options.get(res)?.encodeBody).toBe("manual");
        const bytes = new Uint8Array(await res.arrayBuffer());
        expect(res.headers.get("content-encoding")).toBe(format ? coding : null);
        if (method === "HEAD") {
          expect(bytes.byteLength).toBe(0);
        } else {
          expect(Number(res.headers.get("content-length"))).toBe(bytes.byteLength);
          expect(format ? await decompress(bytes, format) : new TextDecoder().decode(bytes)).toBe(
            identityBody,
          );
        }
      }
    }
  } finally {
    globalThis.Response = NativeResponse;
  }
});

test("brotli-capable clients are served br, not gzip", async () => {
  for (const ae of ["br", "gzip, deflate, br", "gzip, deflate, br, zstd"]) {
    const res = await call({ "accept-encoding": ae });
    expect(res.status).toBe(200);
    expect(res.headers.get("content-encoding")).toBe("br");
    const bytes = new Uint8Array(await res.arrayBuffer());
    expect(await decompress(bytes, "brotli")).toBe(identityBody);
  }
});

test("accept-encoding variants negotiate correctly", async () => {
  for (const [ae, want] of [
    ["gzip", "gzip"],
    ["GZIP", "gzip"],
    ["*", "br"],
    // zstd is bigger than gzip on this page, so the ranking the Worker
    // negotiates from is a list, not the order the codings are offered in,
    // and a client naming both gets the smaller.
    ["zstd, gzip", "gzip"],
    ["gzip, deflate, br, zstd", "br"],
    ["gzip;q=0.5, br", "br"],
    ["br;q=0.1, gzip", "gzip"],
    ["br", "br"],
    ["zstd", "zstd"],
    ["gzip;q=0", null],
    ["deflate", null],
  ]) {
    const res = await call({ "accept-encoding": ae });
    expect(res.headers.get("content-encoding")).toBe(want);
    if (want === null) {
      expect(await res.text()).toBe(identityBody);
    }
  }
});

// RFC 9110 12.5.3: identity is acceptable by default, so a header naming no
// page encoding at all (or refusing the listed ones with q=0) falls back to
// identity bytes. Only identity;q=0 itself refuses the raw bytes.
test("clients listing no compatible encoding get identity, per accept-encoding rules", async () => {
  for (const ae of ["deflate", "br;q=0, gzip;q=0, zstd;q=0", "deflate;q=1"]) {
    const res = await call({ "accept-encoding": ae });
    expect(res.headers.get("content-encoding")).toBeNull();
    expect(await res.text()).toBe(identityBody);
  }
});

test("implicit identity does not outweigh an accepted compressed representation", async () => {
  for (const ae of ["gzip;q=0.5", "br;q=0.1, gzip;q=0.5", "gzip;q=0.001"]) {
    const res = await call({ "accept-encoding": ae });
    const bytes = new Uint8Array(await res.arrayBuffer());
    // Recorded gzip size: 4906 bytes (see the congestion-window test).
    expect(res.headers.get("content-encoding")).toBe("gzip");
    expect(await decompress(bytes, "gzip")).toBe(identityBody);
  }
  const preferred = await call({ "accept-encoding": "identity;q=1, gzip;q=0.5" });
  expect(preferred.headers.get("content-encoding")).toBeNull();
  expect(await preferred.text()).toBe(identityBody);
});

test("unacceptable encodings return an uncacheable 406, including conditional requests", async () => {
  // A fresh isolate so the per-isolate cap starts at zero. The not-acceptable
  // lines are counted in module state, and this file's own refusals plus every
  // one the fuzz file drives against the shared module spend the budget: the
  // fuzz seeds alone emit more than REFUSAL_LOG_CAP, so on the shared isolate
  // the 12 lines asserted below are past the cap and silently dropped, and the
  // assertion reads the empty list as a pass with a failure shape.
  const { default: freshWorker } = await import("./worker.js?not-acceptable");
  const logs = captureLogs();
  try {
    const etag = (await freshWorker.fetch(new Request(ORIGIN))).headers.get("etag");
    let refused = 0;
    for (const ae of ["identity;q=0", "*;q=0", "deflate, identity;q=0"]) {
      for (const method of ["GET", "HEAD"]) {
        for (const conditional of [{}, { "if-none-match": etag }]) {
          const res = await freshWorker.fetch(
            new Request(ORIGIN, { method, headers: { "accept-encoding": ae, ...conditional } }),
          );
          expect(res.status).toBe(406);
          expect(res.headers.get("cache-control")).toBe("no-store");
          expect(res.headers.get("vary")).toBe("Accept-Encoding");
          expect(res.headers.get("content-encoding")).toBeNull();
          for (const name of SECURITY_HEADER_NAMES) {
            expect(res.headers.get(name)).not.toBeNull();
          }
          if (method === "HEAD") {
            expect(await res.text()).toBe("");
          }
          refused++;
        }
      }
    }
    // A 406 is a client the edge cannot serve at all, so it is one of the
    // failures a visitor reports: one line each, and none of the served
    // requests around them.
    expect(logs.parse()).toEqual(
      Array.from({ length: refused }, () => ({
        event: "not-acceptable",
        ray: "",
        method: expect.stringMatching(METHOD_RE),
        path: "/",
        status: 406,
        duration_ms: expect.any(Number),
      })),
    );
    const accepted = await freshWorker.fetch(
      new Request(ORIGIN, { headers: { "accept-encoding": "*;q=0, gzip;q=0.5" } }),
    );
    expect(accepted.status).toBe(200);
    expect(accepted.headers.get("content-encoding")).toBe("gzip");
  } finally {
    logs.restore();
  }
});

test("every variant carries Vary: Accept-Encoding", async () => {
  const fresh = await call({ "accept-encoding": "gzip" });
  expect(fresh.headers.get("vary")).toBe("Accept-Encoding");
  const plain = await call();
  expect(plain.headers.get("vary")).toBe("Accept-Encoding");
  const etag = plain.headers.get("etag");
  const revalidated = await call({ "if-none-match": etag });
  expect(revalidated.status).toBe(304);
  expect(revalidated.headers.get("vary")).toBe("Accept-Encoding");
});

test("weak ETag round trip, including validators from older strong-form deploys", async () => {
  const etag = (await call()).headers.get("etag");
  expect(etag.startsWith('W/"')).toBe(true);
  for (const echoed of [etag, etag.slice(2), `"x", ${etag}`, "*"]) {
    const res = await call({ "if-none-match": echoed });
    expect(res.status).toBe(304);
    expect(res.headers.get("etag")).toBe(etag);
    expect(await res.text()).toBe("");
  }
});

test("changed validator re-sends the body", async () => {
  const res = await call({ "if-none-match": '"deadbeef"' });
  expect(res.status).toBe(200);
  expect(await res.text()).toBe(identityBody);
});

test("HEAD answers with page headers and no body", async () => {
  const res = await call({}, { method: "HEAD" });
  expect(res.status).toBe(200);
  expect(res.headers.get("content-type")).toContain("text/html");
  expect(res.headers.get("content-encoding")).toBeNull();
  expect((await res.arrayBuffer()).byteLength).toBe(0);
});

test("HEAD with Accept-Encoding matches GET's coding and length, with no body", async () => {
  const get = await call({ "accept-encoding": "gzip, deflate, br" });
  const head = await call({ "accept-encoding": "gzip, deflate, br" }, { method: "HEAD" });
  expect(head.status).toBe(200);
  expect(head.headers.get("content-encoding")).toBe(get.headers.get("content-encoding"));
  expect(head.headers.get("content-length")).toBe(get.headers.get("content-length"));
  expect((await head.arrayBuffer()).byteLength).toBe(0);
});

const SECURITY_HEADER_NAMES = [
  "content-security-policy",
  "x-content-type-options",
  "x-frame-options",
  "strict-transport-security",
  "referrer-policy",
];

test("non-GET methods and /health keep their contract", async () => {
  const env = staticAssets();
  const denied = await call({}, { method: "POST", env });
  expect(denied.status).toBe(405);
  expect(denied.headers.get("allow")).toBe("GET, HEAD");
  expect(denied.headers.get("content-type")).toBe("text/plain; charset=utf-8");
  expect(denied.headers.get("cache-control")).toBe("no-store");
  // The reason names the path and the methods it takes, the envelope the
  // ingest port's 404 and 405 use, so a body logged without its headers
  // says which request it belongs to. One line, newline included, the
  // shape /health answers ok in.
  expect(await denied.text()).toBe("method not allowed; / accepts GET, HEAD, not POST\n");
  // The same reason from the other refusal site, an image path rather than
  // the page catch-all, so both are pinned by one contract.
  const deniedImage = await call({}, { method: "PUT", path: "/dashboard.avif", env });
  expect(deniedImage.status).toBe(405);
  expect(deniedImage.headers.get("allow")).toBe("GET, HEAD");
  expect(await deniedImage.text()).toBe(
    "method not allowed; /dashboard.avif accepts GET, HEAD, not PUT\n",
  );
  const health = await call({}, { path: "/health", env });
  expect(health.status).toBe(200);
  expect(await health.text()).toBe("ok\n");
  expect(health.headers.get("cache-control")).toBe("no-store");
  const healthHead = await call({}, { method: "HEAD", path: "/health", env });
  expect(healthHead.status).toBe(200);
  expect(healthHead.headers.get("content-type")).toBe(health.headers.get("content-type"));
  expect(healthHead.headers.get("content-length")).toBe(health.headers.get("content-length"));
  expect((await healthHead.arrayBuffer()).byteLength).toBe(0);
  for (const res of [denied, health, healthHead]) {
    for (const name of SECURITY_HEADER_NAMES) {
      expect(res.headers.get(name)).not.toBeNull();
    }
  }
});

test("every error answer states its length, and a HEAD states the GET's", async () => {
  const refused = await call({}, { method: "POST", env: staticAssets() });
  const refusedBody = await refused.text();
  expect(refused.status).toBe(405);
  expect(refused.headers.get("content-length")).toBe(
    String(new TextEncoder().encode(refusedBody).byteLength),
  );

  const missing = await call({}, { path: "/dashboard.avif", env: {} });
  const missingBody = await missing.text();
  expect(missing.status).toBe(404);
  expect(missing.headers.get("content-length")).toBe(
    String(new TextEncoder().encode(missingBody).byteLength),
  );
  const missingHead = await call({}, { path: "/dashboard.avif", method: "HEAD", env: {} });
  expect(missingHead.status).toBe(404);
  expect(missingHead.headers.get("content-length")).toBe(missing.headers.get("content-length"));
  expect((await missingHead.arrayBuffer()).byteLength).toBe(0);

  const unreadable = await call({ "accept-encoding": "identity;q=0" });
  expect(unreadable.status).toBe(406);
  const unreadableHead = await call({ "accept-encoding": "identity;q=0" }, { method: "HEAD" });
  expect(unreadableHead.status).toBe(406);
  expect(unreadableHead.headers.get("content-length")).toBe(
    unreadable.headers.get("content-length"),
  );
  expect(unreadableHead.headers.get("vary")).toBe(unreadable.headers.get("vary"));
  expect((await unreadableHead.arrayBuffer()).byteLength).toBe(0);
});

test("every failure is a whole line, the way /health answers", async () => {
  const answers = [
    ["method not allowed", await call({}, { method: "POST", env: staticAssets() })],
    ["assets unbound", await call({}, { path: "/dashboard.png", env: {} })],
    [
      "asset store error",
      await call(
        {},
        {
          path: "/dashboard.png",
          env: { ASSETS: { fetch: () => Promise.resolve(new Response("", { status: 502 })) } },
        },
      ),
    ],
    ["not acceptable", await call({ "accept-encoding": "identity;q=0" })],
  ];
  for (const [what, res] of answers) {
    const body = await res.text();
    expect(res.status, what).toBeGreaterThanOrEqual(400);
    expect(res.headers.get("content-type"), what).toBe("text/plain; charset=utf-8");
    expect(body.endsWith("\n"), `${what}: ${JSON.stringify(body)}`).toBe(true);
    expect(body.slice(0, -1).includes("\n"), `${what}: ${JSON.stringify(body)}`).toBe(false);
    expect(res.headers.get("content-length"), what).toBe(
      String(new TextEncoder().encode(body).byteLength),
    );
  }
});

test("/health reports degraded while the asset binding is missing", async () => {
  const logs = captureLogs();
  try {
    const degraded = await call({ "cf-ray": "probe-TOK" }, { path: "/health", env: {} });
    expect(degraded.status).toBe(503);
    expect(await degraded.text()).toBe(
      "degraded: no asset binding; the dashboard captures are not served\n",
    );
    expect(degraded.headers.get("cache-control")).toBe("no-store");
    const head = await call({}, { method: "HEAD", path: "/health", env: {} });
    expect(head.status).toBe(503);
    expect(head.headers.get("content-length")).toBe(degraded.headers.get("content-length"));
    expect((await head.arrayBuffer()).byteLength).toBe(0);
    expect((await call({}, { path: "/health", env: staticAssets() })).status).toBe(200);
    // The 503 is a failure, so it carries the request behind it: the binding
    // is a deploy-level thing, and on a site taking no image traffic the
    // probe's answer is the only thing that says it. The healthy answer is a
    // served one and writes nothing.
    expect(logs.parse()).toEqual([
      {
        event: "health-degraded",
        ray: "probe-TOK",
        method: "GET",
        path: "/health",
        status: 503,
        duration_ms: expect.any(Number),
        reason: "no asset binding",
      },
      {
        event: "health-degraded",
        ray: "",
        method: "HEAD",
        path: "/health",
        status: 503,
        duration_ms: expect.any(Number),
        reason: "no asset binding",
      },
    ]);
  } finally {
    logs.restore();
  }
});

// A binding is not a capture. A deploy that shipped the Worker and left the
// files behind answers 200 here with every image on the page a 404, and the
// deploy gate polls this path right after shipping, so the store is read and
// a missing or failing capture is the 503 that stops the deploy.
test("/health reports degraded when the store cannot serve the share card", async () => {
  const missing = { ASSETS: { fetch: () => new Response("nope", { status: 404 }) } };
  const logs = captureLogs();
  try {
    const res = await call({ "cf-ray": "probe-TOK" }, { path: "/health", env: missing });
    expect(res.status).toBe(503);
    expect(await res.text()).toBe(
      "degraded: the share card answered 404 from the asset store; " +
        "the dashboard captures are not served\n",
    );
    expect(logs.parse()).toEqual([
      {
        event: "health-degraded",
        ray: "probe-TOK",
        method: "GET",
        path: "/health",
        status: 503,
        duration_ms: expect.any(Number),
        reason: "the share card answered 404 from the asset store",
      },
    ]);

    // A store that is down is the same answer, not a 500: the Worker is
    // serving, the captures are not, and a 500 would name the wrong one.
    const broken = { ASSETS: { fetch: () => Promise.reject(new Error("store unreachable")) } };
    const down = await call({}, { path: "/health", env: broken });
    expect(down.status).toBe(503);
    // /health is unauthenticated and public, so the reason it carries is fixed
    // text: a store exception message names the deploy's internals to whoever
    // asks. The detail is logged instead, where an operator reads it.
    const downBody = await down.text();
    expect(downBody).toBe(
      "degraded: the asset store could not be read; the dashboard captures are not served\n",
    );
    expect(downBody).not.toContain("store unreachable");
    const storeLine = logs.parse().find((l) => l.event === "asset-store-unreadable");
    expect(storeLine.error).toBe("the asset store could not be read: store unreachable");
  } finally {
    logs.restore();
  }
});

// The cap on a folded line counts code points, not UTF-16 code units. A store
// message long enough to reach the cap with an astral character astride the
// cut used to lose half of it, and the line then carried a lone surrogate:
// it reads as U+FFFD in the answer and as an escape in the log. The padding
// puts the high surrogate exactly on the boundary the old unit-counting cut
// fell on.

// Only 200 and 304 are served at a capture path, so a store answering any
// other status below 400 (another 2xx, a 3xx) serves no capture there --
// the image route rewrites it to 502. The probe must agree: degraded, not
// ok, naming the status the store gave.
test("/health reports degraded when the store answers a non-served status below 400", async () => {
  for (const status of [201, 301]) {
    const store = {
      ASSETS: { fetch: () => Promise.resolve(new Response("", { status })) },
    };
    const res = await call({}, { path: "/health", env: store });
    expect(res.status, `store ${status}`).toBe(503);
    expect(await res.text(), `store ${status}`).toBe(
      `degraded: the share card answered ${status} from the asset store; ` +
        "the dashboard captures are not served\n",
    );
  }
});

test("a folded reason caps on code points, never between the halves of one", async () => {
  const padding = "x".repeat(164);
  const broken = { ASSETS: { fetch: () => Promise.reject(new Error(`${padding}😀tail`)) } };
  const logs = captureLogs();
  try {
    const res = await call({}, { path: "/health", env: broken });
    expect(res.status).toBe(503);
    const body = await res.text();
    // The cap is on the logged detail, which is where the store's own text
    // lands; the answer carries fixed text and none of it.
    expect(body).not.toContain(padding);
    // 35 characters of prefix plus 164 of padding is 199 units, so the emoji's
    // high surrogate is unit 200 and the low one is past the old cut.
    const storeLine = logs.parse().find((l) => l.event === "asset-store-unreadable");
    expect(storeLine.error).toBe(`the asset store could not be read: ${padding}😀`);
    expect(storeLine.error).not.toContain("�");
    expect(logs.parse().at(-1).reason).toBe("the asset store could not be read");
  } finally {
    logs.restore();
  }
});

// The code-point cap can land inside one grapheme cluster: a flag astride
// the cut kept only its first regional indicator, a ZWJ sequence kept a
// stranded joiner, and an accented letter kept its bare base. Each backs
// off by the partial cluster instead of logging half a character.
test("a folded reason never ends inside a grapheme cluster", async () => {
  const cases = [
    // Flag: two regional indicators, one cluster.
    { text: `${"x".repeat(164)}🇫🇷tail`, kept: "x".repeat(164) },
    // Family emoji: joined by U+200D, one cluster; a cut after the
    // joiner or after the next member is inside it.
    { text: `${"x".repeat(163)}👨‍👩‍👧‍👦tail`, kept: "x".repeat(163) },
    // Decomposed accent: base plus combining acute, one cluster.
    { text: `${"x".repeat(164)}étail`, kept: "x".repeat(164) },
  ];
  for (const { text, kept } of cases) {
    const broken = {
      ASSETS: {
        fetch: () => Promise.reject(new Error(text)),
      },
    };
    const logs = captureLogs();
    try {
      const res = await call({}, { path: "/health", env: broken });
      expect(res.status).toBe(503);
      const storeLine = logs.parse().find((l) => l.event === "asset-store-unreadable");
      expect(storeLine.error).toBe(`the asset store could not be read: ${kept}`);
      expect(storeLine.error).not.toContain("�");
      expect(storeLine.error.endsWith("\u200D")).toBe(false);
    } finally {
      logs.restore();
    }
  }
});

// A coding the runtime cannot build is a fallback, not a failed request: the
// next acceptable coding answers, and the client sees a page. It is logged
// anyway, because the slot then holds that failure for the isolate's life and
// the site answers uncompressed from then on. A fresh isolate so the coding
// cache starts empty.
test("a coding the runtime cannot build is logged with the request behind it", async () => {
  const NativeCompressionStream = globalThis.CompressionStream;
  globalThis.CompressionStream = class extends NativeCompressionStream {
    constructor(format) {
      super(format);
      if (format === "gzip") {
        throw new Error("gzip unavailable");
      }
    }
  };
  const { default: freshWorker } = await import("./worker.js?coding-dropped");
  const logs = captureLogs();
  try {
    const res = await freshWorker.fetch(
      new Request(ORIGIN, {
        headers: { "accept-encoding": "gzip, identity;q=0.5", "cf-ray": "zip-TOK" },
      }),
      staticAssets(),
    );
    expect(res.status).toBe(200);
    expect(res.headers.get("content-encoding")).toBeNull();
    expect(logs.parse()).toEqual([
      {
        event: "coding-dropped",
        ray: "zip-TOK",
        method: "GET",
        path: "/",
        duration_ms: expect.any(Number),
        coding: "gzip",
        error: "gzip unavailable",
        // The frames ride along for the same reason the unhandled line's do:
        // a build that dies mid-pipeline leaves the page uncompressed for the
        // isolate's life, and the message alone says which format, not where.
        stack: expect.stringContaining("gzip unavailable"),
      },
    ]);
    expect(logs.parse()[0].stack).not.toContain("\n");
  } finally {
    logs.restore();
    globalThis.CompressionStream = NativeCompressionStream;
  }
});

test("every page answer carries the security headers, not only revalidations", async () => {
  const fresh = await call();
  const gzipped = await call({ "accept-encoding": "gzip" });
  const brotli = await call({ "accept-encoding": "br" });
  const revalidated = await call({ "if-none-match": fresh.headers.get("etag") });
  expect(revalidated.status).toBe(304);
  for (const res of [fresh, gzipped, brotli, revalidated]) {
    for (const name of SECURITY_HEADER_NAMES) {
      expect(res.headers.get(name)).not.toBeNull();
    }
  }
  // includeSubDomains is what pins a subdomain nobody configured before its
  // first request, so dropping it is a silent weakening of the same header.
  const hsts = fresh.headers.get("strict-transport-security");
  expect(hsts).toContain("max-age=");
  expect(hsts).toContain("includeSubDomains");
});

const IMAGE_CACHE = "public, max-age=86400, stale-while-revalidate=3600";

function staticAssets(body = new Uint8Array([1, 2, 3, 4])) {
  return {
    ASSETS: {
      fetch: () =>
        new Response(body, {
          status: 200,
          headers: { "content-type": "image/png" },
        }),
    },
  };
}

test("dashboard images take cache and security headers from the worker", async () => {
  const body = new Uint8Array([1, 2, 3, 4]);
  const env = staticAssets(body);
  for (const path of ["/dashboard.png", "/dashboard.webp"]) {
    const res = await worker.fetch(new Request(ORIGIN + path), env);
    expect(res.status).toBe(200);
    expect(res.headers.get("cache-control")).toBe(IMAGE_CACHE);
    expect(res.headers.get("content-type")).toBe("image/png");
    for (const name of SECURITY_HEADER_NAMES) {
      expect(res.headers.get(name)).not.toBeNull();
    }
    expect(new Uint8Array(await res.arrayBuffer())).toEqual(body);
  }
});

test("dashboard image HEAD is bodyless with the same headers as GET", async () => {
  const env = staticAssets();
  const get = await worker.fetch(new Request(`${ORIGIN}/dashboard.png`), env);
  const head = await worker.fetch(new Request(`${ORIGIN}/dashboard.png`, { method: "HEAD" }), env);
  expect(head.status).toBe(200);
  expect(head.headers.get("cache-control")).toBe(get.headers.get("cache-control"));
  expect((await head.arrayBuffer()).byteLength).toBe(0);
  for (const name of SECURITY_HEADER_NAMES) {
    expect(head.headers.get(name)).not.toBeNull();
  }
});

test("dashboard images reject non-GET/HEAD without fetching assets", async () => {
  let fetched = false;
  const env = {
    ASSETS: {
      fetch: () => {
        fetched = true;
        return new Response("no");
      },
    },
  };
  const res = await worker.fetch(new Request(`${ORIGIN}/dashboard.png`, { method: "POST" }), env);
  expect(res.status).toBe(405);
  expect(res.headers.get("allow")).toBe("GET, HEAD");
  expect(fetched).toBe(false);
  for (const name of SECURITY_HEADER_NAMES) {
    expect(res.headers.get(name)).not.toBeNull();
  }
});

test("served HTML does not carry source comments", () => {
  expect(identityBody.includes("<!--")).toBe(false);
  expect(identityBody.includes("/*")).toBe(false);
});

// The install command is the one thing on the page a reader runs verbatim, so
// its tags are the release binaries' own: the Makefile builds every binary with
// `-tags "$(strip $(TAGS) $(ZONE_TAG))"` (TAGS=sqlite, ZONE_TAG=timetzdata), and
// a command naming only one of them built a different program than the page is
// about. Without timetzdata the header clock and the feed stamps resolve against
// the host's zone files and fall back to UTC on a host that has none, which is
// the case a downloaded binary does not have. The tags are read from the
// Makefile rather than repeated here, so a build that changes its own tag list
// fails this instead of the page quietly teaching an old command.
test("the install command carries the tags the release binaries are built with", () => {
  const makefile = readFileSync(join(import.meta.dir, "..", "Makefile"), "utf8");
  const driver = makefile.match(MAKE_TAGS_RE)?.[1];
  const zone = makefile.match(MAKE_ZONE_TAG_RE)?.[1];
  expect(driver).toBe("sqlite");
  expect(zone).toBe("timetzdata");
  const command = identityBody.match(GO_INSTALL_RE)?.[0] ?? "";
  expect(command).toContain(`-tags "${driver} ${zone}"`);
  // Both tags are then explained, so the command above is not an incantation
  // the reader has to take on trust.
  expect(identityBody).toContain(`<code>${driver}</code>`);
  expect(identityBody).toContain(`<code>${zone}</code>`);
});

// The agents the page names are the agents the package recognises: a list that
// has fallen behind agentusage/definitions.go describes a smaller product than
// the one being installed, and the page is the only place a reader meets a name
// before the binary is in front of them.
test("the agent list names every agent the package recognises", () => {
  const source = readFileSync(join(import.meta.dir, "..", "agentusage", "definitions.go"), "utf8");
  const block = source.match(KNOWN_AGENTS_RE)?.[1] ?? "";
  const known = [...block.matchAll(QUOTED_NAME_RE)].map(([, name]) => name);
  expect(known.length).toBeGreaterThan(10);
  for (const agent of known) {
    expect(identityBody).toContain(agent);
  }
});

test("hero is the captured dashboard, not an ASCII stand-in", () => {
  expect(identityBody.includes("<picture>")).toBe(true);
  expect(identityBody.includes('type="image/avif"')).toBe(true);
  expect(
    identityBody.includes(
      "/dashboard-768.avif 768w, /dashboard-1280.avif 1280w, /dashboard.avif 1920w",
    ),
  ).toBe(true);
  expect(
    identityBody.includes(
      "/dashboard-768.webp 768w, /dashboard-1280.webp 1280w, /dashboard.webp 1920w",
    ),
  ).toBe(true);
  expect(identityBody.includes('src="/dashboard.png"')).toBe(true);
  expect(identityBody.includes("decoding=")).toBe(false);
});

test("hero source sizes account for body gutters, column cap, and figure borders", () => {
  const sources = [...identityBody.matchAll(/<source\b[^>]*>/g)];
  expect(sources).toHaveLength(2);
  for (const [source] of sources) {
    expect(source).toContain(
      'sizes="(max-width: 640px) calc(100vw - 1.7rem - 2px), calc(min(76rem, 100vw - 2.5rem) - 2px)"',
    );
  }
});

test("section titles are sentence case on the body scale, not marketing labels", () => {
  expect(identityBody.includes("text-transform")).toBe(false);
  expect(identityBody.includes("letter-spacing")).toBe(false);
  expect(identityBody.includes("max-width: 62ch")).toBe(true);
});

// Every level of the page is a named step, and the steps descend. Size is the
// only thing marking a level on a page with no uppercase, no tracking and no
// color change, so a rule that sizes text in rems of its own, or a step that
// lands below the one under it, is a level the eye can no longer find.
test("the type scale is named, ordered, and the one place a size is written", () => {
  const steps = new Map(
    [...identityBody.matchAll(/--fs-([\w-]+):\s*([\d.]+)(px|rem)/g)].map(
      ([, name, value, unit]) => [name, Number(value) * (unit === "rem" ? 16 : 1)],
    ),
  );
  expect([...steps.keys()].sort()).toEqual(["body", "h1", "h2", "lead", "micro", "small"].sort());
  expect(steps.get("h1")).toBe(steps.get("h2") * 2);
  expect(steps.get("h2")).toBeGreaterThan(steps.get("lead"));
  expect(steps.get("lead")).toBeGreaterThan(steps.get("body"));
  expect(steps.get("body")).toBeGreaterThan(steps.get("small"));
  expect(steps.get("small")).toBeGreaterThan(steps.get("micro"));
  for (const [, value] of identityBody.matchAll(FONT_SIZE_RE)) {
    const token = FONT_STEP_RE.exec(value.trim());
    if (token) {
      expect(steps.has(token[1]), `${token[1]} is not a step on the scale`).toBe(true);
    }
  }
  // Every font-size in the page is one of the steps above, with exactly one
  // named exception: the h1 at a bare 2rem inside the max-width: 640px query,
  // the phone step. Checking only the value would let a second bare size
  // appear on any rule and still pass, and that the scale is the one place a
  // size is written is the whole thing this test holds.
  const bare = [...identityBody.matchAll(FONT_SIZE_RE)]
    .filter(([, value]) => !FONT_STEP_RE.test(value.trim()))
    .map((match) => ({ value: match[1].trim(), index: match.index }));
  expect(bare).toHaveLength(1);
  expect(bare[0].value).toBe("2rem");
  const phoneQuery = identityBody.indexOf("@media (max-width: 640px)");
  expect(phoneQuery).toBeGreaterThan(-1);
  const selector = identityBody.slice(0, bare[0].index).match(RULE_OPEN_RE);
  expect(selector[1].trim()).toBe("h1");
  // The rule sits inside that query rather than after it: the media block
  // closes on a line holding only its brace, so an exemption that drifted
  // out to the base rules would show one here.
  const inside = identityBody.slice(phoneQuery, bare[0].index);
  expect(inside).not.toMatch(BLOCK_CLOSE_RE);
});

// The order test above reads px and rem as the same 16px root, so a scale that
// mixed them still passed it. The ratios are the whole point of the scale, and
// they only hold while every step moves together: a step in pixels keeps its
// size while the three above it follow the reader's browser text size, which
// doubles the h1 over an unchanged body step and leaves the eye with a level
// it cannot place. One unit, all six steps.
test("every step of the type scale is in the same unit", () => {
  const steps = [...identityBody.matchAll(/--fs-([\w-]+):\s*([\d.]+)(px|rem)/g)];
  expect(steps).toHaveLength(6);
  expect([...new Set(steps.map(([, , , unit]) => unit))]).toEqual(["rem"]);
});

// The page is monospaced on purpose, and a reader in Arabic or Japanese is not
// a hypothetical one. A stack that names only Latin families leaves every other
// script to the generic monospace keyword, which is the platform's choice
// rather than the page's: a proportional-metrics face on some systems, boxes
// on a desktop with no matching family. Naming one family per script is the
// whole fix, and it costs no webfont, because the page ships none.
test("the font token names a family for every script the page can fall to", () => {
  const token = FONT_TOKEN_RE.exec(identityBody);
  expect(token).not.toBeNull();
  const stack = token[1].replace(/\s+/g, " ");
  // A family may only follow the Latin ones; leading with a script-specific
  // face would let it take over the Latin run too.
  expect(stack.indexOf("Noto Sans Mono CJK")).toBeGreaterThan(stack.indexOf("Consolas"));
  for (const [script, family] of UNCOVERED_SCRIPTS) {
    expect(stack, `no ${script} family in --mono`).toContain(family);
  }
  expect(stack.endsWith("monospace")).toBe(true);
});

// The hero is the terminal's own title, and the terminal draws that title bold
// (internal/ui/theme.go, wordmark). At the default weight the largest type on
// the page read lighter than the sticky wordmark directly above it, so the
// first thing a reader saw had less presence than the navigation. Weight marks
// the top of the scale and nothing below it: bold on an h2 or a paragraph
// would put a second idea beside size on the levels the scale has to carry.
test("the hero wordmark is the terminal's bold title, and weight stops there", () => {
  expect(identityBody).toMatch(H1_RULE_RE);
  expect(identityBody).toMatch(BRAND_RULE_RE);
  const afterH1 = identityBody.slice(identityBody.indexOf(H1_RULE_END) + H1_RULE_END.length);
  expect([...new Set([...afterH1.matchAll(FONT_WEIGHT_RE)].map(([, w]) => w))]).toEqual(["600"]);
});

// The gaps between sections are a rhythm, not a number per rule. A literal in
// each rule that wants one leaves a page with nothing to retune: changing the
// rhythm means finding every copy, and the copy drifts.
test("vertical rhythm is three named steps, never a literal in a margin", () => {
  expect([...new Set([...identityBody.matchAll(SPACE_STEP_RE)].map(([, v]) => v))].length).toBe(3);
  expect(identityBody).toMatch(SECTION_GAP_RE);
  expect(identityBody).toMatch(TIGHT_GAP_RE);
  expect(identityBody).toMatch(RUNOUT_GAP_RE);
  expect(identityBody).not.toMatch(LITERAL_GAP_RE);
});

// A link is underlined at rest so color is not its only cue, and hover
// thickens that underline. A second device alongside it, a border that filled
// on hover, drew a rule two pixels under the one already there: every link the
// pointer crossed read as a rendering fault. The underline is the whole cue, so
// nothing else may draw under a link.
test("one underline device carries the link, at rest and on hover", () => {
  expect(identityBody).not.toMatch(HOVER_BORDER_RE);
  expect([...identityBody.matchAll(/text-decoration-thickness/g)]).toHaveLength(2);
  expect([...identityBody.matchAll(/text-decoration:\s*underline/g)]).toHaveLength(1);
  // The wordmark and the skip link are the two links that opt out of the
  // underline, so the count above stays the count of the body links.
  expect([...identityBody.matchAll(/text-decoration:\s*none/g)]).toHaveLength(2);
});

// The hero's three refusals are its pitch, and the footer repeated the same
// list two screens lower, where a reader who had scrolled past the hero had
// already read it. A footer line that says nothing the page has not already
// said is there to fill the bar, which is what makes a footer read as
// furniture. The footer names the repository and the license and stops.
test("the footer says what the page has not already said", () => {
  const footer = identityBody.slice(identityBody.indexOf("<footer>"));
  expect(footer.includes("no telemetry, no account, no daemon")).toBe(false);
  expect(footer.includes("github.com/maci0/toktop")).toBe(true);
  expect(footer.includes("MIT licensed")).toBe(true);
});

// The footer is the page's contentinfo landmark, and a <footer> inside <main>
// is not one: its role is scoped to the main landmark and a screen reader
// finds no contentinfo to jump to. It sits after </main>, not inside it.
test("the footer is the contentinfo landmark, outside main", () => {
  expect(identityBody).toContain("</main>\n\n<footer>");
  const main = identityBody.slice(identityBody.indexOf("<main"), identityBody.indexOf("</main>"));
  expect(main.includes("<footer")).toBe(false);
  // Out of main, the footer is a body child, so it carries main's column width
  // itself. Without it the footer spans the padded body and the two no longer
  // line up on a wide screen.
  expect(identityBody).toMatch(FOOTER_MAXWIDTH_RE);
});

// Safari drops the list semantics of any list whose markers are removed, so
// VoiceOver reads the four feature panes as four loose paragraphs and never
// announces the list or its length (WCAG 1.3.1). The role is the documented
// remedy, and it is the only thing standing between the grid styling and that
// regression, which is why it is pinned here.
test("the feature grid keeps its list semantics under list-style: none", () => {
  expect(identityBody).toMatch(GRID_LIST_RE);
  expect(identityBody).toMatch(GRID_LIST_STYLE_RE);
});

// The second accent is cYellow in the terminal, where amber is pressure. On
// the page it marks the pane about pressure and nothing else: a second accent
// alternated by position is decoration, and decoration is what makes a page
// read as a template rather than as this product.
test("the second accent marks the pressure pane, and only it", () => {
  expect([...identityBody.matchAll(/var\(--warm\)/g)]).toHaveLength(1);
  expect(identityBody.includes(".grid li:last-child { border-top-color: var(--warm); }")).toBe(
    true,
  );
  expect(identityBody.includes("nth-child")).toBe(false);
  const panes = [...identityBody.matchAll(/<li><b>([^<]+)<\/b>/g)].map(([, name]) => name);
  expect(panes).toEqual(["Engines", "Agents", "Probes", "System"]);
});

// The panes are laid out the way the dashboard lays them out: the pressure
// pane is the full-width SYS strip under the charts, not a fourth equal cell.
// Four equal cells is the card grid, and a grid that one reflow "tidies" back
// into symmetry is a grid that stopped being a picture of the product.
test("the pressure pane runs the width the dashboard's SYS strip runs", () => {
  expect(identityBody.includes(".grid li:last-child { grid-column: 1 / -1; }")).toBe(true);
});

// A pane is a top rule over text on the page background, not a filled tile:
// a panel fill and a rule on all four sides is the web card the dashboard
// never draws, laid out four times. The top rule is the one edge the TUI
// pane's own title line carries, so it stays - in the accent, and in warm on
// the pressure pane alone (the test above).
test("the panes carry a top rule, not a card box", () => {
  const pane = identityBody.match(/\.grid li \{[^}]*\}/)?.[0] ?? "";
  expect(pane).toContain("border-top: 2px solid var(--accent)");
  expect(pane).not.toContain("background");
  expect(pane).not.toMatch(/(?:^|[\s;])border:\s/);
  expect(pane).not.toMatch(/border-(?:right|bottom|left)/);
});

// The page is a picture of a terminal, so it has to be the same terminal.
// Three files carry the palette (this worker, internal/ui/theme.go,
// scripts/screenshot.py) in three languages, and nothing in the build ties
// them together: a hex edited in one leaves a site that no longer matches the
// dashboard it is showing. These are the checks that make the comments in
// those files true rather than aspirational.
const repoFile = (rel) => readFileSync(join(import.meta.dir, "..", ...rel), "utf8");
const repoHexes = (rel) => repoFile(rel).match(/#[0-9a-f]{6}/gi) ?? [];

const themeHex = (token) =>
  repoFile(["internal", "ui", "theme.go"]).match(
    new RegExp(`${token}\\s*=\\s*lipgloss\\.Color\\("(#[0-9a-f]{6})"\\)`),
  )?.[1];

// scripts/screenshot.py states its colors as RGB tuples; read them back as the
// hex the TUI uses so the two are compared in one notation.
const shotPalette = () => {
  const src = repoFile(["scripts", "screenshot.py"]);
  const toHex = (tuple) =>
    `#${tuple
      .match(PALETTE_ENTRY_RE)
      .map((n) => Number(n).toString(16).padStart(2, "0"))
      .join("")}`;
  const named = (name) => {
    const m = src.match(new RegExp(`^${name}: RGB = (\\(\\d+, \\d+, \\d+\\))`, "m"));
    if (m === null) {
      throw new Error(`${name} not found in scripts/screenshot.py`);
    }
    return toHex(m[1]);
  };
  const block = src.match(ANSI16_BLOCK_RE);
  if (block === null) {
    throw new Error("ANSI16 not found in scripts/screenshot.py");
  }
  const ansi = {};
  for (const [, index, tuple] of block[1].matchAll(ANSI16_ENTRY_RE)) {
    ansi[index] = toHex(tuple);
  }
  return { bg: named("BG"), fg: named("FG_DEFAULT"), ansi };
};
const SHOT = shotPalette();

// The five values internal/ui/theme.go names as shared with the site, by CSS
// token on the dark scheme and, where the renderer has an SGR slot for them,
// by that slot's index.
const SHARED = [
  ["cBase", "--dark-bg"],
  ["cText", "--dark-fg"],
  ["cDim", "--dark-dim"],
  ["cGreen", "--dark-accent", 2],
  ["cYellow", "--dark-warm", 3],
];

test("the page ships the terminal's palette, not one of its own", () => {
  for (const [token, cssVar, sgr] of SHARED) {
    const hex = themeHex(token);
    expect(hex, `${token} not found in internal/ui/theme.go`).toBeDefined();
    expect(
      identityBody.includes(`${cssVar}: ${hex}`),
      `${cssVar} does not carry theme.go ${token} (${hex})`,
    ).toBe(true);
    if (sgr !== undefined) {
      expect(SHOT.ansi[sgr], `scripts/screenshot.py ANSI16[${sgr}]`).toBe(hex);
    }
  }
  // The two the renderer states outside the ANSI table: the page background
  // behind the capture, and the text a cell sets no color for.
  expect(SHOT.bg).toBe(themeHex("cBase"));
  expect(SHOT.fg).toBe(themeHex("cText"));
});

// The renderer also paints the TUI's status colors, which the page has no
// token for: they are the heat ramp and the kind badges, in the capture the
// site is showing.
test("the capture renderer paints the status colors of the dashboard", () => {
  for (const [token, sgr] of [
    ["cBorder", 0],
    ["cRed", 1],
    ["cBlue", 4],
    ["cCyan", 6],
  ]) {
    expect(SHOT.ansi[sgr], `scripts/screenshot.py ANSI16[${sgr}]`).toBe(themeHex(token));
  }
});

// Every hex the page ships is a named token. A hex written straight into a
// rule is the start of a second palette, which is how a site stops being one.
test("the page paints in named tokens only", () => {
  const named = new Set(
    [...identityBody.matchAll(/--(?:dark-)?[\w-]+:\s*(#[0-9a-f]{6})/gi)].map(([, hex]) =>
      hex.toLowerCase(),
    ),
  );
  const loose = [...identityBody.matchAll(/#[0-9a-f]{6}/gi)]
    .map(([hex]) => hex.toLowerCase())
    .filter((hex) => !named.has(hex));
  expect(loose).toEqual([]);
  expect(named.size).toBe(14); // seven dark, seven light
});

// The identity is phosphor green on cool dark. Violet is the default this
// product does not have, and in a one-line palette edit it would be invisible
// in the diff, so it is named here rather than left to a reviewer's eye.
test("no purple or violet in the palette of any of the three files", () => {
  for (const rel of [["site"], ["internal", "ui", "theme.go"], ["scripts", "screenshot.py"]]) {
    const violets = rel.length === 1 ? servedVioletHexes() : repoHexes(rel).filter(isViolet);
    expect(violets, `${rel.join("/")} has a violet`).toEqual([]);
  }
  // The shipped marks are the fourth carrier of the palette, and the one a
  // hex scan cannot see: docs/icon.svg and the logos spell their colors in
  // the file, but docs/icon.png, icon.ico and icon.icns carry them as
  // pixels, which is how a violet trace shipped in all three while every
  // hex test above stayed green. The PNG is the master the other two are
  // packed from, so its flat colors are the statement: each one is a
  // palette hex or the tints the trace's translucent fill blends to, and
  // none of them sits in the violet band.
  const iconPng = readFileSync(join(import.meta.dir, "..", "docs", "icon.png"));
  expect([...iconPng.subarray(0, 8)]).toEqual([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
  // The PNG's own colors, read out of its IDAT rather than trusted from the
  // SVG beside it: the .ico and .icns are packed from this PNG, so a violet
  // here is a violet in all three files. The filter walk is the PNG spec's
  // five cases, written out because a wrong unfilter that still "finds no
  // violet" would be a worse test than none.
  expect(pngFlatHexes(iconPng).filter(isViolet), "docs/icon.png has a violet").toEqual([]);
  for (const rel of [
    ["docs", "icon.svg"],
    ["docs", "logo-dark.svg"],
    ["docs", "logo-light.svg"],
  ]) {
    expect(repoHexes(rel).filter(isViolet), `${rel.join("/")} has a violet`).toEqual([]);
  }
  // The marks are a picture of the dashboard frame, which has square
  // corners and no gradient in it: a rounded tile or a gradient trace on
  // the logo is the web-app softness the page and the TUI both refuse, in
  // the one asset a reader meets before either. Named here because the
  // violet check above cannot see a corner, and a second palette drawn in
  // gradients is still a second palette.
  for (const rel of [
    ["docs", "icon.svg"],
    ["docs", "logo-dark.svg"],
    ["docs", "logo-light.svg"],
  ]) {
    const svg = repoFile(rel);
    expect(svg, `${rel.join("/")} uses a gradient`).not.toContain("Gradient");
    expect(svg.match(/\brx=/g) ?? [], `${rel.join("/")} rounds a corner`).toEqual([]);
  }

  function servedVioletHexes() {
    return [...new Set(identityBody.match(/#[0-9a-f]{6}/gi) ?? [])].filter(isViolet);
  }

  function isViolet(hex) {
    const [r, g, b] = [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16) / 255);
    const [max, min] = [Math.max(r, g, b), Math.min(r, g, b)];
    const delta = max - min;
    if (delta / max < 0.25) {
      return false; // a neutral or a near-neutral has no hue to get wrong
    }
    const hue =
      60 *
      (max === r ? ((g - b) / delta) % 6 : max === g ? (b - r) / delta + 2 : (r - g) / delta + 4);
    // 230-315 degrees covers indigo (239-245) through violet, which is the
    // band Tailwind's indigo-500 and violet-600 sit in. cBlue sits at 217 and
    // the sand ANSI16[5] the renderer uses at 26, so both stay clean.
    return hue > 230 && hue < 315;
  }

  // Every flat color in an 8-bit RGBA PNG, as #rrggbb. The icon is packed
  // at 512px by ffmpeg with filter 0 rows, but the walk handles all five
  // filter types, so a re-encode with a smarter filter still un-filters to
  // the same pixels rather than to noise that happens to contain no violet.
  function pngFlatHexes(png) {
    const view = new DataView(png.buffer, png.byteOffset, png.byteLength);
    const chunks = [];
    let width = 0;
    let height = 0;
    for (let at = 8; at < png.byteLength; ) {
      const len = view.getUint32(at);
      const type = png.toString("latin1", at + 4, at + 8);
      if (type === "IHDR") {
        width = view.getUint32(at + 8);
        height = view.getUint32(at + 12);
        expect([png[at + 16], png[at + 17]], "icon.png is 8-bit RGBA").toEqual([8, 6]);
      }
      if (type === "IDAT") {
        chunks.push(png.subarray(at + 8, at + 8 + len));
      }
      at += 12 + len;
    }
    const raw = inflateSync(Buffer.concat(chunks));
    const bpp = 4;
    const stride = width * bpp;
    let prev = new Uint8Array(stride);
    const colors = new Set();
    for (let y = 0; y < height; y++) {
      const row = raw.subarray(y * (stride + 1) + 1, (y + 1) * (stride + 1));
      const line = Uint8Array.from(row);
      const filter = raw[y * (stride + 1)];
      for (let i = 0; i < stride; i++) {
        const left = i >= bpp ? line[i - bpp] : 0;
        const up = prev[i];
        const upLeft = i >= bpp ? prev[i - bpp] : 0;
        let add = 0;
        if (filter === 1) {
          add = left;
        } else if (filter === 2) {
          add = up;
        } else if (filter === 3) {
          // biome-ignore lint/suspicious/noBitwiseOperators: the PNG Average filter is floor((left+up)/2), spelled as the spec spells it.
          add = (left + up) >> 1;
        } else if (filter === 4) {
          const p = left + up - upLeft;
          const pa = Math.abs(p - left);
          const pb = Math.abs(p - up);
          const pc = Math.abs(p - upLeft);
          add = pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
        }
        // biome-ignore lint/suspicious/noBitwiseOperators: a PNG reconstructor adds modulo 256, which is what the mask spells.
        line[i] = (line[i] + add) & 0xff;
      }
      for (let i = 0; i < stride; i += bpp) {
        colors.add(
          `#${[line[i], line[i + 1], line[i + 2]]
            .map((n) => n.toString(16).padStart(2, "0"))
            .join("")}`,
        );
      }
      prev = line;
    }
    return [...colors];
  }
});

// The light scheme is a designed variant, and the judgment it rests on is a
// temperature one, which is the one kind of palette decision no contrast
// measurement on the page can see: replacing these three near-whites with
// pure paper passes every ratio above, because the difference between
// #fbfbf9 and #ffffff is invisible to all of them. What separates them is
// which side of neutral they sit on. The dark scheme is cool (phosphor on
// cold glass); the light scheme is warm (paper), and the ink is cool in both,
// so a reader in either scheme is still reading inside one world.
//
// Measured as warm or cool by which channel leads, not by a hue in degrees: a
// near-neutral's hue swings under a single digit of change, so the sign of the
// red-minus-blue channel difference is the claim that survives a hex written by
// hand or by another tool. That reads neutrals only, where the sign means
// something; the accent and the warm are saturated and are compared as hues.
test("the two schemes are chosen apart: cool glass, warm paper, cool ink", () => {
  const dark = scheme("dark");
  const light = scheme("light");

  // Surfaces. Red above blue is warm paper; blue above red is the cold glass
  // the dark scheme is named for. Every surface token is checked, so warming
  // the panel alone is as loud a failure as warming the page.
  for (const token of ["bg", "panel", "line"]) {
    expect(channels(dark[token]), `${token} dark is not cool`).toBeLessThan(0);
    expect(channels(light[token]), `${token} light is not warm`).toBeGreaterThan(0);
  }
  // Ink and secondary text stay cool in both: the neutrals carry the scheme's
  // temperature and the type carries the terminal's.
  for (const token of ["fg", "dim"]) {
    expect(channels(dark[token]), `${token} dark is not cool`).toBeLessThan(0);
    expect(channels(light[token]), `${token} light is not cool`).toBeLessThan(0);
  }
  // The gap has to be a decided one, not a stray digit. The dark page runs
  // ten channels cool (#0d1117) and the light paper two warm (#fbfbf9);
  // #ffffff ties and is the "cleanup" that erases this whole judgment while
  // passing every ratio above. Three either way is the floor that keeps a
  // hand-typed hex a stride or two from landing on a tie by accident.
  expect(channels(dark.bg), "the dark page needs cool air in it").toBeLessThanOrEqual(-3);
  expect(channels(light.bg), "the light page needs warm air in it").toBeGreaterThanOrEqual(2);

  // And the identity holds across both: the accent and the warm are the same
  // two hues in either scheme, only lighter. A light scheme that picked a
  // different green would be a second brand, and this is what catches it.
  for (const token of ["accent", "warm"]) {
    expect(
      Math.abs(hue(light[token]) - hue(dark[token])),
      `${token} changes hue between schemes`,
    ).toBeLessThan(15);
  }

  function scheme(which) {
    const out = {};
    const re =
      which === "dark" ? /--dark-([\w-]+):\s*(#[0-9a-f]{6})/gi : /--([\w-]+):\s*(#[0-9a-f]{6})/gi;
    for (const [, token, hex] of identityBody.matchAll(re)) {
      // The dark names are declared under :root too, so a light read has to
      // skip them or every token resolves to the dark value.
      if (which === "light" && token.startsWith("dark-")) {
        continue;
      }
      if (token in out) {
        continue;
      }
      out[token] = hex;
    }
    return out;
  }
  // Red minus blue across 0-255: negative is cool, positive is warm, zero ties.
  function channels(hex) {
    return Number.parseInt(hex.slice(1, 3), 16) - Number.parseInt(hex.slice(5, 7), 16);
  }
  function hue(hex) {
    const ch = [0, 2, 4].map((i) => Number.parseInt(hex.slice(1 + i, 3 + i), 16) / 255);
    const [r, g, b] = ch;
    const max = Math.max(r, g, b);
    const delta = max - Math.min(r, g, b);
    if (delta === 0) {
      return 0;
    }
    const h =
      max === r ? ((g - b) / delta) % 6 : max === g ? (b - r) / delta + 2 : (r - g) / delta + 4;
    return (((h * 60) % 360) + 360) % 360;
  }
});

// The page has exactly one radius, on the one control that is a physical key.
// Every other box is a rule and a background, which is what a terminal draws;
// a rounded code block would be the page borrowing a web app's soft-edged
// cards to describe a frame that has no corner radius at all. The value is a
// named token rather than a literal, so a second rounded box has to be argued
// for in :root instead of typed into whichever rule happened to want one.
test("the keycap holds the page's only radius", () => {
  const kbd = identityBody.match(KBD_RULE_RE)?.[0] ?? "";
  expect(kbd).toContain("border-radius: var(--radius-key)");
  const radii = [...identityBody.matchAll(RADIUS_RULE_RE)].map(([, v]) => v.trim());
  expect(radii).toEqual(["var(--radius-key)"]);
  expect(identityBody.match(RADIUS_TOKEN_RE)?.[1], "--radius-key is declared").toBeDefined();
});

// The wordmark is foreground ink with an accent cursor alone on the page
// (.brand, .brand .cursor) and in the shipped logos. The logos once set the
// whole word in the accent, which read as a second brand beside the tile
// and passed every palette check either way: nothing else in this suite
// can see the split, so the split itself is pinned here.
test("the logo wordmark is ink with an accent cursor, like the page brand", () => {
  const spans = (rel) =>
    [...repoFile(rel).matchAll(/<tspan fill="(#[0-9a-f]{6})">([^<]+)<\/tspan>/gi)].map(
      ([, c, t]) => [c.toLowerCase(), t],
    );
  expect(spans(["docs", "logo-dark.svg"])).toEqual([
    ["#d7dde5", "toktop"],
    ["#4cc38a", "_"],
  ]);
  expect(spans(["docs", "logo-light.svg"])).toEqual([
    ["#1b1f24", "toktop"],
    ["#1a7f4b", "_"],
  ]);
  expect(identityBody).toContain('>toktop<span class="cursor"');
});

// The favicon is the shipped mark at small size: frame, stepped trace capped
// by the cursor block, throughput bars. A bare accent rectangle is the
// placeholder glyph any template ships, and it passed every palette check
// above because its colors were the palette's. The trace stroke is pinned
// too: icon.svg draws it 9 wide in a 256 box, so 4 in this 100 box; the SVG
// default of 1 passed every shape check above while drawing a hairline
// that vanished at tab size, leaving the generic bars-and-block glyph.
test("the favicon carries the dashboard trace, not a placeholder block", async () => {
  const body = await (await call({}, { path: "/favicon.ico" })).text();
  for (const shape of ["<path ", "M20 66", "#4cc38a", "#e3b341", "#7d8895", "stroke-width='4'"]) {
    expect(body, `favicon has no ${shape}`).toContain(shape);
  }
});

// The hero capture is a --demo frame. The figcaption says so where it can be
// seen; the alt text and the share card's alt are the copies that travel
// without it, so they carry the label too, or a reader who never sees the
// caption meets a simulated fleet dressed as a live one.
test("the hero capture is labelled simulated in its alt text", () => {
  const heroAlt = identityBody.match(/<img[^>]*\balt="([^"]*)"/)?.[1] ?? "";
  expect(heroAlt).toContain("--demo");
  expect(identityBody).toContain('og:image:alt" content="toktop --demo ');
  const readme = readFileSync(join(import.meta.dir, "..", "README.md"), "utf8");
  expect(readme).toContain('alt="toktop dashboard on a simulated fleet (toktop --demo)"');
});

test("accessibility contracts: skip link, motion preferences, focus indicators, and landmarks", () => {
  expect(identityBody.includes('class="skip-link"')).toBe(true);
  expect(identityBody.includes("prefers-reduced-motion: no-preference")).toBe(true);
  expect(identityBody.includes(":focus-visible")).toBe(true);
  expect(identityBody.includes('role="region"')).toBe(true);
  expect(identityBody.includes('aria-labelledby="install-heading"')).toBe(true);
  expect(identityBody.includes('<html lang="en">')).toBe(true);
});

// The bar is sticky over the page, so the scroll offset has to clear it, and
// it has to be the offset the scrollport uses rather than one written onto a
// section: a per-element margin covers an anchor jump and nothing else, so
// the browser bringing a focus stop into view on Tab still put the ring
// under the bar, and a keyboard user tabbing the bar's own links watched it
// disappear (WCAG 2.4.11 Focus Not Obscured, 2.4.7 Focus Visible).
//
// The offset cannot be a hand-written length. The bar's height is the brand
// line, plus however many lines the section list wraps to AT THIS WIDTH,
// plus padding, at THIS reader's text size: two independent inputs, and one
// rem token tracks the text size while saying nothing about the width. The
// token that shipped (4rem, raised to 6rem on a phone) was right on a
// desktop and wrong on the same page at 200% text on a phone, where the bar
// stood 30-44px taller than the offset cleared and every section heading a
// nav link names landed underneath it. So the bar is measured and the
// measurement is what scroll-padding-top reads. These assertions pin the
// mechanism, and the browser-level check in the comment is what pins the
// behavior: an offset that stops tracking the bar has to fail here.
test("the scroll offset is measured from the bar, not written as a length", () => {
  // One declaration of the token, with a value that over-clears rather than
  // under: it is what a reader with scripting off gets, and the one below
  // that shrinks it to the truth on first paint.
  const declared = [...identityBody.matchAll(BAR_H_TOKEN_RE)];
  expect(declared, "--bar-h is not declared exactly once on :root").toHaveLength(1);
  const fallback = Number(declared[0][1]);
  expect(fallback, "the scripting-off fallback does not over-clear").toBeGreaterThanOrEqual(10);
  expect(identityBody).toContain("html { scroll-padding-top: var(--bar-h); }");
  // The observer writes the measured height, so the offset follows the bar
  // when the reader resizes and not only at load.
  expect(identityBody).toContain("new ResizeObserver");
  expect(identityBody).toMatch(SET_PROPERTY_RE);
  // No element-level offset left behind: two spellings of the same
  // clearance is one of them going stale.
  expect(identityBody).not.toContain("scroll-margin-top");
});

// default-src 'none' refuses every script, so the one script the page runs
// is admitted by a hash rather than by loosening the policy. A hash that
// no longer matches the script is a page that has silently lost its
// measured scroll offset and gone back to the over-clearing fallback,
// which no other assertion here can see: the CSP is sent as a header and
// the script is in the body. So the two are compared here, from the bytes
// this Worker actually serves.
test("the CSP admits the bar-measuring script by a hash of its served text", async () => {
  const csp = (await call()).headers.get("content-security-policy");
  expect(csp).toContain("default-src 'none'");
  const declared = csp.match(SCRIPT_SRC_RE);
  expect(declared, "the CSP names no script-src").not.toBeNull();
  // The policy is not opened up past the one script: no unsafe-inline and
  // no wildcards, so an injected script still has nothing to be allowed by.
  expect(csp).not.toContain("script-src 'unsafe-inline'");
  expect(csp).not.toMatch(SCRIPT_WILDCARD_RE);
  const served = identityBody.match(INLINE_SCRIPT_RE);
  expect(served, "the served page carries no script").not.toBeNull();
  const digest = `sha256-${createHash("sha256").update(served[1], "utf8").digest("base64")}`;
  expect(digest, "the CSP hash does not match the script the page serves").toBe(declared[1]);
});

// The page's only script measures the bar, and stops the h1 cursor's blink
// when its button is pressed. It is the one thing on the page
// that costs the phone's visit a parse, so what it may do is pinned: a script
// that grew into a fetch, or one that blocks first paint, shows up here and
// in the visit test's byte ceiling rather than passing quietly.
test("the inline script is the page's only script and only measures and stops the blink", () => {
  const scripts = [...identityBody.matchAll(SCRIPT_ATTRS_RE)];
  expect(scripts).toHaveLength(1);
  expect(scripts[0][0]).not.toMatch(ASYNC_ATTR_RE);
  // It observes and writes one custom property, and handles the one button.
  expect(scripts[0][1]).toContain("ResizeObserver");
  expect(scripts[0][1]).toContain(".bar");
  // biome-ignore lint/security/noSecrets: the high-entropy string is an element id in the served page, not a credential; this asserts the inline script's own markup.
  expect(scripts[0][1]).toContain('getElementById("stop-blink")');
  expect(scripts[0][1]).toContain("cursor-still");
  expect(scripts[0][1]).not.toMatch(NETWORK_RE);
});

// A bounded blink still moves for its four cycles with no way to stop it
// (WCAG 2.2.2): the bound says when it ends, not how a reader ends it. The
// page therefore carries a real button, labelled by the text it shows
// (2.5.3), at the 24px target floor (2.5.8), and the stylesheet a rule the
// button's class turns the animation off with. The button is the only one
// on the page, so its name cannot be confused with a link's.
test("the blinking cursor has a stop control", () => {
  const button = identityBody.match(/<button\b[^>]*\bid="stop-blink"[^>]*>[^<]*<\/button>/)?.[0];
  expect(button, "no stop-blink button").toBeDefined();
  expect(button).toContain(">Stop blinking<");
  expect(button).not.toMatch(ARIA_LABEL_ATTR_RE);
  expect(button).not.toMatch(ARIA_LABELLEDBY_ATTR_RE);
  expect(button).toMatch(/type="button"/);
  // Disabling the focused button on click drops keyboard focus to <body>
  // (WCAG 2.4.3) and gives a screen reader no pressed state to announce
  // (4.1.3): the button stays enabled and reports aria-pressed instead.
  expect(button).toContain('aria-pressed="false"');
  expect(button).not.toMatch(/\sdisabled/);
  const script = identityBody.match(INLINE_SCRIPT_RE)?.[1] ?? "";
  expect(script).toContain('setAttribute("aria-pressed", "true")');
  expect(script).not.toContain(".disabled = true");
  const still = identityBody.match(/html\.cursor-still\s+h1\s+\.cursor\s*\{[^}]*\}/)?.[0];
  expect(still, "no cursor-still rule").toBeDefined();
  expect(still).toContain("animation: none");
  const rule = identityBody.match(/button\.stop-blink\s*\{[^}]*\}/)?.[0];
  expect(rule, "no stop-blink button rule").toBeDefined();
  expect(rule).toMatch(/min-height:\s*24px/);
});

// The blink has to stop, not just be skippable by preference. A user who
// never set prefers-reduced-motion faces a page that blinks for as long as
// they read it, with nothing on the page to stop it, which 2.2.2 does not
// allow (WCAG). The animation is therefore bounded, and a rule that reopens
// it as an infinite loop is a test failure.
test("the blinking cursor stops instead of looping forever", () => {
  const block = identityBody.match(BLINK_CURSOR_BLOCK_RE)?.[0];
  expect(block).toBeDefined();
  expect(block).not.toMatch(INFINITE_RE);
  // The bound is a cycle count on the animation, not a duration elsewhere.
  const cycles = Number(block?.match(BLINK_CYCLES_RE)?.[1]);
  expect(cycles).toBeGreaterThan(0);
  // Under five seconds of motion at the declared period.
  const period = Number(block?.match(BLINK_PERIOD_RE)?.[1]);
  expect(cycles * period).toBeLessThanOrEqual(5);
});

// A nav link's accessible name has to contain the text it shows, because a
// voice-control user says what they see and the page must answer to it
// (WCAG 2.5.3). The section headings the labels used to repeat are already
// reachable, so overriding the visible text bought nothing.
test("nav links are named by their visible text, not an aria-label", () => {
  const nav = identityBody.match(NAV_BLOCK_RE)?.[0];
  expect(nav).toBeDefined();
  // The nav landmark keeps its own label; the links inside it carry none,
  // so each one is named by the text it shows.
  expect(nav).toMatch(NAV_LABELED_RE);
  const links = [...nav.matchAll(ANCHOR_TAG_RE)].map((match) => match[0]);
  expect(links.length).toBeGreaterThan(0);
  for (const link of links) {
    expect(link).not.toMatch(ARIA_LABEL_ATTR_RE);
    expect(link).not.toMatch(ARIA_LABELLEDBY_ATTR_RE);
  }
  for (const [href, text] of [
    ["#shows", "Shows"],
    ["#measured", "Measured"],
  ]) {
    expect(nav).toContain(`<a href="${href}">${text}</a>`);
  }
});

// The skip link is only useful if the reader can see where it put them. main
// takes focus from that key press, and a rule that removed the outline there
// left a keyboard user with no focus indicator at all (WCAG 2.4.7), so the
// page must not suppress it on the skip target.
test("the skip link's focus target keeps a visible focus indicator", () => {
  expect(identityBody.includes('<main id="top" tabindex="-1">')).toBe(true);
  expect(identityBody).not.toMatch(FOCUS_KILLED_RE);
});

// A shell prompt is decoration. Read out, the figcaption announced "dollar"
// ahead of the command it introduces (WCAG 1.1.1 / 4.1.2).
test("the shell prompt in the capture caption is hidden from assistive technology", () => {
  expect(identityBody).toMatch(SHELL_PROMPT_RE);
});

// Windows High Contrast (and every other forced-colors mode) hands the
// palette to the reader: the browser overrides author colors on text,
// surfaces and borders, so a system theme that paints surfaces one color
// collapses --bg and --panel to the same Canvas. Nothing on the page opts out
// of that, which is what is wanted, but the skip link is the one control it
// erases: drawn on --panel over a --bg page, it went invisible on exactly the
// display a reader had turned high contrast on, taking the first Tab stop
// with it. It takes the system highlight pair here, and the focus ring
// follows it there, since the accent token is no longer the browser's to
// honor. Both declarations are read out of the block so an edit that drops
// either fails here rather than in the field.
test("the skip link and the focus ring follow the system palette in forced colors", () => {
  const block = identityBody.match(FORCED_COLORS_BLOCK_RE)?.[0] ?? "";
  expect(block, "the page declares no forced-colors block").not.toBe("");
  expect(block).toMatch(FORCED_SKIP_LINK_RE);
  expect(block).toMatch(FORCED_OUTLINE_RE);
  expect(identityBody).not.toMatch(OPTED_OUT_RE);
  expect(identityBody).toMatch(BASE_OUTLINE_RE);
});

// The capture is the product, drawn as a terminal on the light paper too. The
// frame re-points the scheme tokens so nothing inside it can be recolored by
// the page it sits on, and the list is complete rather than the four tokens
// its surfaces happen to paint with: --fg and --accent still carrying the
// light values put near-black text on the dark frame and a light accent on a
// dark surface, unreadable rather than merely out of place. Each pair is
// checked in both directions, so dropping either re-point fails here.
test("the terminal frame carries the whole dark scheme, text tokens included", () => {
  const frame = identityBody.match(SHOT_FRAME_RE)?.[0] ?? "";
  for (const name of ["bg", "panel", "line", "fg", "dim", "accent"]) {
    expect(frame, `.shot does not re-point --${name}`).toContain(`--${name}: var(--dark-${name})`);
  }
});

// kbd is a UI component and this border is the only thing that draws it:
// --line measures about 1.3:1 against the page background, under the 3:1 that
// identifies a component's boundary (WCAG 1.4.11). Both schemes are measured,
// so a token edit that helps one scheme cannot quietly break the other.
test("a keycap's boundary meets the 3:1 non-text contrast floor in both schemes", () => {
  const kbd = identityBody.match(KBD_RULE_RE)?.[0] ?? "";
  expect(kbd).toContain("border: 1px solid var(--fg)");
  const token = (name) => identityBody.match(paletteVarRE(name))?.[1];
  for (const bg of [token("bg"), token("panel")]) {
    expect(relContrast(token("fg"), bg)).toBeGreaterThanOrEqual(3);
  }
  // The divider the keycap replaced, recorded so a future edit that puts it
  // back fails with the number it dropped to rather than only the inequality.
  expect(relContrast(token("line"), token("bg"))).toBeCloseTo(1.32, 2);
});

// The same 3:1 floor, on the two boundaries that name something rather than
// divide the page. The sticky bar is --bg, the token the page scrolls under
// it on, so its rule is the only edge between the bar and the section passing
// behind. A code block is a focusable scroller whose scrollbar does not appear
// until it is hovered, and --panel against --bg is itself under 1.5:1, so its
// rule is the only cue that it scrolls at all. Both schemes are measured, the
// way the keycap above is.
test("the sticky bar and the code block meet the 3:1 boundary floor", () => {
  const token = (name) => identityBody.match(paletteVarRE(name))?.[1];
  for (const rule of [BAR_RULE_RE, PRE_RULE_RE]) {
    const body = identityBody.match(rule)?.[0] ?? "";
    expect(body, `${rule} matched no rule`).toContain("solid var(--fg)");
    expect(body, `${rule} still draws its edge with --line`).not.toContain("solid var(--line)");
  }
  for (const bg of [token("bg"), token("panel")]) {
    expect(relContrast(token("fg"), bg)).toBeGreaterThanOrEqual(3);
  }
});

// Every label in the bar is the only route to its section, so no width may
// push one out of reach. Text is sized in rem, so a reader at a 1.4.4 text
// size gets the same layout at fewer pixels across, and the bar has no
// horizontal scroller: a nav that did not wrap pushed the last link past the
// right edge with nothing to scroll to it. The wrap belongs in the base rules
// rather than the phone breakpoint, because enlarged text makes a wide pane as
// tight as a narrow one.
test("the section list wraps at every width, not only on a phone", () => {
  for (const rule of [BAR_RULE_RE, NAV_CSS_RE]) {
    const body = identityBody.match(rule)?.[0] ?? "";
    expect(body, `${rule} matched no rule`).toContain("flex-wrap: wrap");
  }
});

// The bar's links are the footer's size at the footer's line-height, so the
// 24px floor the footer buys with padding is owed here too (WCAG 2.2 AA
// SC 2.5.8): half a rem short, a motor-impaired reader's tap lands on the
// section above the one they meant. Selected text keeps the system pair,
// which clears 4.5:1 in both schemes and under forced colors (SC 1.4.3).
test("nav targets clear 24px, and selection keeps system contrast", () => {
  const navLink = identityBody.match(/nav a \{[^}]*\}/)?.[0] ?? "";
  expect(navLink).toContain("min-height: 24px");
  // Every link, not only the bar's: an inline link's min-height does not
  // grow its box, so the base rule makes the box flex (2.5.8). A prose
  // link at the small step is otherwise a 21.6px target.
  const baseLink = identityBody.match(/(?:^|\n) {2}a \{[^}]*\}/)?.[0] ?? "";
  expect(baseLink, "no base a rule").toContain("min-height: 24px");
  expect(baseLink).toContain("display: inline-flex");
  expect(identityBody).toContain("::selection { background: Highlight; color: HighlightText; }");
});

// The other two bar/footer controls owed the same floor and bought it only
// by accident of the type scale: the brand wordmark is the bar's tallest
// line only while --fs-lead stays put, and the footer link's padding only
// reaches 24px while --fs-small does. Both state the floor now (SC 2.5.8),
// so a scale retune cannot silently shrink a target under it.
test("brand and footer targets state their own 24px floor", () => {
  const brand = identityBody.match(/\.brand \{[^}]*\}/)?.[0] ?? "";
  expect(brand).toContain("min-height: 24px");
  const footerChild = identityBody.match(FOOTER_CHILDREN_RULE_RE)?.[0] ?? "";
  expect(footerChild).toContain("min-height: 24px");
});

// 320 CSS px is the narrowest a reflowable page has to survive, and 400% zoom
// on a 1280 screen lands on it. The footer's repository URL is one unbroken
// token, and a flex item will not shrink below its content, so at that width
// it was 311px wide inside a 266px column: the page gained a horizontal
// scrollbar and everything else on it sat off the right edge (WCAG 1.4.10
// Reflow). min-width:0 is what lets the item take the width it has been
// given and overflow-wrap is what breaks the token inside it; either alone
// does not, which is why both are pinned.
test("no unbroken token overflows the column at the 320px reflow width", () => {
  const match = identityBody.match(FOOTER_CHILDREN_RULE_RE);
  const footer = match === null ? "" : match[0];
  expect(footer, "the footer child rule matched no rule").toContain("min-width: 0");
  expect(footer, "the footer child rule matched no rule").toContain("overflow-wrap: anywhere");
  // The URL is the token that overflows, so it is the one that has to break.
  expect(identityBody).toContain(">github.com/maci0/toktop</a>");
});

// RFC 6928 initcwnd: ten ~1460-byte segments (~14 KB) start a connection.
// The compressed sizes are what actually crosses the wire, so they stay
// inside it. Identity is the record: a copy change that grows the document
// re-measures here rather than hiding under the ceiling. The blink stop
// control (WCAG 2.2.2) took the document past the window on identity
// alone; its compressed cost is 201 brotli bytes, which is the price
// actually paid, so identity is recorded and bounded instead of forced.
// The visit ceiling below (25 KB, brotli + capture) still fails a page
// that grows without bound.
// The two compressed sizes are recorded as measured under the pinned bun.
// Re-measure them with this test when the page changes.
test("recorded transfer sizes stay inside the initial congestion window", async () => {
  const budget = 10 * 1460;
  const identity = new Uint8Array(await (await call()).arrayBuffer()).byteLength;
  const gzipped = new Uint8Array(await (await call({ "accept-encoding": "gzip" })).arrayBuffer())
    .byteLength;
  const brotli = new Uint8Array(await (await call({ "accept-encoding": "br" })).arrayBuffer())
    .byteLength;
  // Recorded sizes: identity 15223, gzip 5515, br 4668 bytes.
  expect(identity).toBe(15_223);
  expect(gzipped).toBeLessThan(budget);
  expect(brotli).toBeLessThan(budget);
  expect(brotli).toBeLessThan(gzipped);
  expect(gzipped).toBeLessThan(identity);
});

// The three numbers above are the only record anybody keeps of how heavy the
// page got, and site/README.md restates them as prose. Prose is not measured:
// a copy edit moved the page 30 bytes and the README kept quoting the old
// three, so the one document that says how fast the site is described a page
// this repo no longer serves. The README is read here and its figures are
// compared against the bodies just measured, so a re-record is a test failure
// with the new numbers in it rather than a silent drift.
//
// CONTRIBUTING.md (the `-q 32` rationale) and the Makefile recipe it explains
// quote the same phone-visit total, and each had drifted to its own value
// while the README stayed right, because only the README was read. They are
// read here too, so one measurement has one restatement.
test("the READMEs record the transfer sizes the page actually ships", async () => {
  const readme = readFileSync(join(import.meta.dir, "README.md"), "utf8");
  const recorded = readme.match(README_SIZES_RE);
  expect(recorded).not.toBeNull();
  const stated = recorded.slice(1).map(thousandsStripped);
  const visit = [...readme.matchAll(README_VISIT_RE)].map((match) =>
    match.slice(1).map(thousandsStripped),
  );
  for (const [index, coding] of ["", "gzip", "br"].entries()) {
    const bytes = new Uint8Array(
      await (await call(coding ? { "accept-encoding": coding } : {})).arrayBuffer(),
    ).byteLength;
    expect(stated[index]).toBe(bytes);
  }
  // The same pair the phone test bounds above, stated as the whole visit.
  expect(visit).toEqual([[stated[2], stated[2] + assetBytes("dashboard-768.avif")]]);
  // Recorded phone-visit total: 15_080 bytes.
  for (const name of ["CONTRIBUTING.md", "Makefile"]) {
    const quoted = readFileSync(join(import.meta.dir, "..", name), "utf8").match(VISIT_TOTAL_RE);
    expect(`${name} quotes ${quoted?.[1]}`).toBe(
      `${name} quotes ${visit[0][1].toLocaleString("en-US")}`,
    );
  }
});

const PUBLIC = join(import.meta.dir, "public");
const assetBytes = (name) => statSync(join(PUBLIC, name)).size;

// The byte counts above say how much the page sends; they cannot see the edge
// taking longer to send it, which is the other half of time to first byte and
// the half a cold isolate controls. Every page and image answer therefore
// carries the edge's own cost in Server-Timing, where a RUM script or a
// visitor's own devtools can read it. The failures carry it too: a failed
// request is the one a visitor reports, and its time at the edge is part of
// that report, so a timing series that covered only the served requests would
// describe exactly the ones nobody is asking about.
test("every answer, served or failed, reports the edge cost in Server-Timing", async () => {
  const dur = (value) => EDGE_DUR_RE.exec(value ?? "")?.[1];
  for (const headers of [{}, { "accept-encoding": "br" }]) {
    const res = await call(headers);
    expect(dur(res.headers.get("server-timing"))).toBeDefined();
  }
  const etag = (await call()).headers.get("etag");
  const revalidated = await call({ "if-none-match": etag });
  expect(dur(revalidated.headers.get("server-timing"))).toBeDefined();
  const image = await call({}, { path: "/dashboard.png", env: staticAssets() });
  expect(dur(image.headers.get("server-timing"))).toBeDefined();
  const failures = [
    await call({}, { method: "POST" }),
    await call({ "accept-encoding": "identity;q=0" }),
    await call({}, { path: "/health", env: staticAssets() }),
  ];
  for (const res of failures) {
    expect(dur(res.headers.get("server-timing"))).toBeDefined();
  }
});

// Two requests, both from this origin: the document and the one hero image
// its srcset picks. Nothing else is fetched, because the page fetches nothing
// at all: no webfont, no external stylesheet, and the favicon is a data URI
// rather than a file. The one script is inline and only measures the sticky
// bar, so it costs a parse rather than a request (the test above pins what it
// is allowed to do). The per-asset ceilings below bound each half; this
// bounds the pair, which is what a phone on a mobile network waits for.
test("a phone's visit is the document and the 768w capture, and fits in 25 KB", async () => {
  expect(identityBody.includes('rel="stylesheet"')).toBe(false);
  // No src or href the browser has to go and get: the document and one image.
  expect(identityBody).not.toMatch(EXTERNAL_SRC_RE);
  // The one <link> is the data-URI favicon: a link to a file would be a
  // fourth thing on the critical path.
  const links = [...identityBody.matchAll(/<link\b[^>]*>/g)];
  expect(links).toHaveLength(1);
  expect(links[0][0]).toContain('rel="icon"');
  expect(links[0][0]).toContain("data:image/svg+xml;base64,");

  const brotli = new Uint8Array(await (await call({ "accept-encoding": "br" })).arrayBuffer())
    .byteLength;
  const visit = brotli + assetBytes("dashboard-768.avif");
  // Recorded phone-visit total: 15_080 bytes.
  expect(visit).toBeLessThan(25_000);
});

// The captures keep stable names, so a re-capture deploy cannot reach a
// browser that still holds the old one: revalidation is the whole invalidation
// story, and stale-while-revalidate is when it runs. A week of that window is
// a week-old screenshot of the dashboard on a public page, so the ceiling here
// is a day and the hour-long window is deliberate.
test("a re-capture reaches a returning browser within a day, not a week", () => {
  const directives = new Map(
    IMAGE_CACHE.split(",").map((part) => {
      const [name, value] = part.trim().split("=");
      return [name, Number(value)];
    }),
  );
  expect(directives.get("max-age")).toBe(86_400);
  expect(directives.get("stale-while-revalidate")).toBeLessThanOrEqual(86_400);
});

// The page carries the same window the captures do. Its bytes change only at a
// deploy, so a browser holding one serves it from cache and revalidates behind
// the paint: that is what keeps a repeat visit off the edge. The window is
// still how long a returning browser can paint a page from before the deploy
// that replaced it, so it is an hour rather than a day, and it is pinned here
// because nothing else measures the page's freshness.
test("the page's revalidate window is the hour the captures use", async () => {
  const policy = "public, max-age=300, stale-while-revalidate=3600";
  const cacheControl = (await call()).headers.get("cache-control");
  expect(cacheControl).toBe(policy);
  const revalidated = await call({ "if-none-match": (await call()).headers.get("etag") });
  expect(revalidated.headers.get("cache-control")).toBe(policy);
});

test("hero AVIF is smaller than WebP at every width, and each width beats the next", () => {
  for (const width of ["768", "1280", ""]) {
    const suffix = width ? `-${width}` : "";
    expect(assetBytes(`dashboard${suffix}.avif`)).toBeLessThan(
      assetBytes(`dashboard${suffix}.webp`),
    );
  }
  expect(assetBytes("dashboard-768.avif")).toBeLessThan(assetBytes("dashboard-1280.avif"));
  expect(assetBytes("dashboard-1280.avif")).toBeLessThan(assetBytes("dashboard.avif"));
  expect(assetBytes("dashboard-768.webp")).toBeLessThan(assetBytes("dashboard-1280.webp"));
  expect(assetBytes("dashboard-1280.webp")).toBeLessThan(assetBytes("dashboard.webp"));
  expect(assetBytes("dashboard.avif")).toBeLessThan(50_000);
  expect(assetBytes("dashboard-1280.avif")).toBeLessThan(30_000);
  expect(assetBytes("dashboard-768.avif")).toBeLessThan(12_000);
  expect(assetBytes("dashboard-1280.webp")).toBeLessThan(100_000);
  expect(assetBytes("dashboard-768.webp")).toBeLessThan(45_000);
  expect(assetBytes("dashboard.webp")).toBeLessThan(160_000);
});

// The slot a phone actually takes: a 2x screen at the 360 CSS px the figure
// occupies needs 722 device pixels, so the srcset hands it the 768w candidate.
// Without that entry the browser rounds up to 1280w and downloads 25,343 bytes
// to fill 722 of them. A 768w capture covers 36% of the 1280w area and lands
// at 42% of its weight; the ceiling is set past that, so a re-capture that
// drops or fattened the phone candidate fails here instead of quietly
// doubling the weight of the visit that matters most.
test("the phone slot is served by the 768w capture, not the 1280w one", () => {
  expect(assetBytes("dashboard-768.avif")).toBeLessThan(assetBytes("dashboard-1280.avif") * 0.6);
  expect(assetBytes("dashboard-768.webp")).toBeLessThan(assetBytes("dashboard-1280.webp") * 0.6);
});

// The <img src> fallback is the one download on the page that no srcset
// narrows: a client with neither AVIF nor WebP pays all of it. Nothing else
// measures that path, so a re-capture at a higher scale would double the
// worst-case hero weight with CI green. The ceiling is above today's 277,941
// and well under the ~14 KB the rest of the page fits in, so it records the
// gap instead of hiding it.
test("the PNG fallback stays bounded", () => {
  expect(assetBytes("dashboard.png")).toBeLessThan(320_000);
});

// The repository front page is a browser surface too, and a bigger download
// than the site it links to: GitHub's renderer drops srcset and picture, so
// the README gets exactly the one file it names, at whatever size that file
// is. It named the 3240px PNG, 303,865 bytes, where the same frame at 1920px
// in AVIF is 45,475. The ceiling and the identity of the bytes are both
// pinned: the capture is the site's 1920w candidate, so a re-capture cannot
// leave the repository showing one dashboard and the landing page another.
const REPO = join(import.meta.dir, "..");
const README_IMAGE = "docs/images/dashboard.avif";
const README_BUDGET = 60_000;
test("the README names a capture inside its own byte budget", () => {
  const readme = readFileSync(join(REPO, "README.md"), "utf8");
  // The logo <img> inside the <picture> header comes first in the file, so
  // the dashboard capture is the tag naming README_IMAGE, not the first tag:
  // pinning the first would fail on any logo the front page gains, and pass
  // a capture that had silently left it.
  const tags = readme.match(/<img\b[^>]*>/g) ?? [];
  const tag = tags.find((t) => t.includes(`src="${README_IMAGE}"`));
  expect(tag).toBeDefined();
  // The height the box is reserved with, so the README's own render does not
  // shift the image down the page after it paints.
  expect(tag).toMatch(IMG_SIZE_RE);
  const bytes = readFileSync(join(REPO, README_IMAGE));
  expect(bytes.byteLength).toBeLessThan(README_BUDGET);
  expect(bytes.byteLength).toBeLessThan(assetBytes("dashboard.png") * 0.2);
  expect(bytes).toEqual(readFileSync(join(PUBLIC, "dashboard.avif")));
});

// The share card is the same frame at the width a card is laid out at. The
// og:image crawlers fetch it on every share, so the pixels past 1200 are
// bytes they download and never draw: the 3240px original is 278 KB of which
// a 1200px palette PNG shows 63 KB. This pins both halves, so a re-capture
// that stops producing the card (or stops quantizing it) fails here instead
// of shipping a share preview four times its size.
test("the share card is the capture at card width, not the full-size original", () => {
  const card = readFileSync(join(PUBLIC, "dashboard-card.png"));
  // IHDR width and height, big-endian at the fixed offset 16: every PNG
  // starts with an 8-byte signature, a 4-byte length, the "IHDR" type, then
  // the two fields.
  const view = new DataView(card.buffer, card.byteOffset, card.byteLength);
  expect([view.getUint32(16), view.getUint32(20)]).toEqual([1200, 704]);
  expect(assetBytes("dashboard-card.png")).toBeLessThan(80_000);
  expect(assetBytes("dashboard-card.png")).toBeLessThan(assetBytes("dashboard.png") * 0.3);
  expect(identityBody).toContain(`og:image" content="${ORIGIN}/dashboard-card.png"`);
  expect(identityBody).toContain(`twitter:image" content="${ORIGIN}/dashboard-card.png"`);
});

// The <img width height> is the aspect ratio the browser reserves the box with
// before the fallback arrives, so it has to be the fallback file's own size and
// not the width the page happens to draw it at. Stating a size the file does
// not have reserves the right ratio by coincidence: a re-capture at a slightly
// different ratio shifts the hero by a few pixels after it paints. Both halves
// are read off the file, so a re-capture that changes the capture without
// changing the markup fails here.
test("the hero's reserved box is the fallback capture's own size", () => {
  const png = readFileSync(join(PUBLIC, "dashboard.png"));
  const view = new DataView(png.buffer, png.byteOffset, png.byteLength);
  const declared = [...identityBody.matchAll(IMG_TAG_RE)][0][0].match(IMG_SIZE_RE);
  expect([Number(declared[1]), Number(declared[2])]).toEqual([
    view.getUint32(16),
    view.getUint32(20),
  ]);
});

// A browser that reads the <link> never asks for this, but a crawler, a
// bookmark or a client that ignored the data URI does, and the one-page
// catch-all answered it with the whole document: 3,606 bytes of text/html for
// a request that wants an image, on a page whose whole budget is two requests.
// The answer must be the icon itself, and it must not need the asset binding
// the captures need.
test("/favicon.ico answers with the icon, not the page", async () => {
  const res = await call({}, { path: "/favicon.ico" });
  expect(res.status).toBe(200);
  expect(res.headers.get("content-type")).toBe("image/svg+xml");
  const body = await res.text();
  expect(body.startsWith("<svg ")).toBe(true);
  expect(Number(res.headers.get("content-length"))).toBe(new TextEncoder().encode(body).byteLength);
  // The same mark the page inlines, so the two cannot drift.
  const [, inlined] = identityBody.match(INLINED_ICON_RE);
  expect(Buffer.from(inlined, "base64").toString("utf8")).toBe(body);
  expect(res.headers.get("cache-control")).toBe((await call()).headers.get("cache-control"));
  for (const name of SECURITY_HEADER_NAMES) {
    expect(res.headers.get(name)).not.toBeNull();
  }
  // A client that asks for the path blind asks again on every visit, so the
  // answer carries a validator and a repeat visit costs a 304 rather than the
  // icon again. The tag is strong: the icon ships as one encoding under one
  // URL, so unlike the page's it describes every representation of it.
  const etag = res.headers.get("etag");
  expect(etag).toBe(`"${etag.slice(1, -1)}"`);
  const revalidated = await call({ "if-none-match": etag }, { path: "/favicon.ico" });
  expect(revalidated.status).toBe(304);
  expect(revalidated.headers.get("etag")).toBe(etag);
  expect(revalidated.headers.get("content-length")).toBeNull();
  expect(EDGE_DUR_RE.exec(revalidated.headers.get("server-timing") ?? "")?.[1]).toBeDefined();
  expect(await revalidated.text()).toBe("");
  // A client's page validator says nothing about the icon: they are separate
  // constants in separate responses, and answering the icon fresh against the
  // page's tag would hand back a 304 for bytes the client never holds.
  const pageEtag = (await call()).headers.get("etag");
  const wrongTag = await call({ "if-none-match": pageEtag }, { path: "/favicon.ico" });
  expect(wrongTag.status).toBe(200);
  expect(await wrongTag.text()).toBe(body);
  expect((await call({ "if-none-match": "*" }, { path: "/favicon.ico" })).status).toBe(304);
  // HEAD carries the GET headers and no body, like every other HEAD here.
  const head = await call({}, { method: "HEAD", path: "/favicon.ico" });
  expect(head.status).toBe(200);
  expect(head.headers.get("content-type")).toBe("image/svg+xml");
  expect(await head.text()).toBe("");
  // A POST to it is still the one the method check answers.
  expect((await call({}, { method: "POST", path: "/favicon.ico" })).status).toBe(405);
});

function assetsEnv(bodies) {
  return {
    ASSETS: {
      fetch(request) {
        const url = new URL(request.url);
        const body = bodies[url.pathname];
        if (!(url.pathname in bodies)) {
          return Promise.resolve(new Response("missing", { status: 404 }));
        }
        const headers = {
          "content-type": "application/octet-stream",
          etag: `"${url.pathname}"`,
        };
        if (request.headers.get("accept-encoding")) {
          return Promise.resolve(
            new Response("compressed-by-mistake", {
              status: 500,
              headers,
            }),
          );
        }
        if (request.method === "HEAD") {
          return Promise.resolve(new Response(null, { status: 200, headers }));
        }
        return Promise.resolve(new Response(body, { status: 200, headers }));
      },
    },
  };
}

test("image paths 404 without ASSETS instead of falling through to the page", async () => {
  const logs = captureLogs();
  try {
    const res = await call({}, { path: "/dashboard.avif" });
    expect(res.status).toBe(404);
    expect(await res.text()).not.toBe(identityBody);
    expect(res.headers.get("content-type")).toBe("text/plain; charset=utf-8");
    expect(res.headers.get("cache-control")).toBe("no-store");
    for (const name of SECURITY_HEADER_NAMES) {
      expect(res.headers.get(name)).not.toBeNull();
    }
  } finally {
    logs.restore();
  }
});

test("image 404s from ASSETS are not cached as successes", async () => {
  const logs = captureLogs();
  try {
    const env = {
      ASSETS: {
        fetch: () => new Response("missing", { status: 404 }),
      },
    };
    const res = await call({}, { path: "/dashboard.png", env });
    expect(res.status).toBe(404);
    expect(res.headers.get("cache-control")).toBe("no-store");
  } finally {
    logs.restore();
  }
});

test("asset-store error envelopes state their length on GET and HEAD alike", async () => {
  const logs = captureLogs();
  try {
    const env = {
      ASSETS: {
        fetch: () => Promise.resolve(new Response("missing", { status: 404 })),
      },
    };
    const get = await call({}, { path: "/dashboard.png", env });
    const body = await get.text();
    expect(body).toBe("not found\n");
    // The envelope states its length from the same bytes it sends, so a
    // client can size the reason without reading it first, as on the page,
    // the icon and /health. A HEAD withholds the body but not the length:
    // it reports the length of the answer the GET would have given.
    expect(get.headers.get("content-length")).toBe(
      String(new TextEncoder().encode(body).byteLength),
    );
    const head = await call({}, { path: "/dashboard.png", env, method: "HEAD" });
    expect(head.status).toBe(404);
    expect(head.headers.get("content-length")).toBe(get.headers.get("content-length"));
    expect(await head.text()).toBe("");
    // No asset binding answers through the same envelope, length included.
    const unbound = await call({}, { path: "/dashboard.png" });
    expect(unbound.status).toBe(404);
    expect(unbound.headers.get("content-length")).toBe(
      String(new TextEncoder().encode(await unbound.text()).byteLength),
    );
  } finally {
    logs.restore();
  }
});

test("an asset-store failure answers with the worker's own error envelope", async () => {
  const logs = captureLogs();
  try {
    const missing = {
      ASSETS: {
        fetch: () =>
          Promise.resolve(
            new Response("<html><body>not here</body></html>", {
              status: 404,
              headers: { "content-type": "text/html" },
            }),
          ),
      },
    };
    const gone = {
      ASSETS: {
        fetch: () => Promise.resolve(new Response("gone", { status: 410 })),
      },
    };
    const failed = {
      ASSETS: {
        fetch: () => Promise.resolve(new Response("boom", { status: 502 })),
      },
    };
    for (const [env, status, body] of [
      [missing, 404, "not found\n"],
      [gone, 410, "not found\n"],
      [failed, 502, "asset store error\n"],
    ]) {
      const res = await call({}, { path: "/dashboard.png", env });
      expect(res.status).toBe(status);
      expect(await res.text()).toBe(body);
      expect(res.headers.get("content-type")).toBe("text/plain; charset=utf-8");
      expect(res.headers.get("cache-control")).toBe("no-store");
      for (const name of SECURITY_HEADER_NAMES) {
        expect(res.headers.get(name)).not.toBeNull();
      }
    }
    const head = await call({}, { path: "/dashboard.png", env: missing, method: "HEAD" });
    expect(head.status).toBe(404);
    expect((await head.arrayBuffer()).byteLength).toBe(0);
  } finally {
    logs.restore();
  }
});

test("a store status that is neither 200 nor 304 is rewritten to the error envelope", async () => {
  const logs = captureLogs();
  try {
    for (const [status, headers] of [
      [206, { "content-range": "bytes 0-6/7" }],
      [301, { location: "/elsewhere" }],
      [201, {}],
    ]) {
      const env = {
        ASSETS: { fetch: () => Promise.resolve(new Response("slice", { status, headers })) },
      };
      const res = await call({}, { path: "/dashboard.png", env });
      expect(res.status).toBe(502);
      expect(await res.text()).toBe("asset store error\n");
      expect(res.headers.get("content-type")).toBe("text/plain; charset=utf-8");
      expect(res.headers.get("cache-control")).toBe("no-store");
      expect(res.headers.get("content-range")).toBeNull();
      expect(res.headers.get("location")).toBeNull();
    }
    expect(logs.parse().map((l) => l.store_status)).toEqual([206, 301, 201]);
    expect(logs.parse().map((l) => l.status)).toEqual([502, 502, 502]);
  } finally {
    logs.restore();
  }
});

test("a 429 or 503 from the store forwards its Retry-After, other errors do not", async () => {
  const logs = captureLogs();
  try {
    for (const [status, wait, want] of [
      [429, "7", "7"],
      [503, "9", "9"],
      [500, "9", null],
      [429, null, null],
    ]) {
      const headers = wait ? { "retry-after": wait } : {};
      const env = {
        ASSETS: { fetch: () => Promise.resolve(new Response("busy", { status, headers })) },
      };
      const res = await call({}, { path: "/dashboard.png", env });
      expect(res.status).toBe(status);
      expect(res.headers.get("retry-after")).toBe(want);
    }
  } finally {
    logs.restore();
  }
});

test("image paths are served from ASSETS with cache and security headers", async () => {
  const env = assetsEnv({ "/dashboard.avif": "avif-bytes" });
  const res = await call({ "accept-encoding": "gzip, br" }, { path: "/dashboard.avif", env });
  expect(res.status).toBe(200);
  expect(await res.text()).toBe("avif-bytes");
  expect(res.headers.get("cache-control")).toBe(IMAGE_CACHE);
  expect(res.headers.get("etag")).toBe('"/dashboard.avif"');
  for (const name of SECURITY_HEADER_NAMES) {
    expect(res.headers.get(name)).not.toBeNull();
  }
});

test("every dashboard URL in the HTML is served as an image asset", async () => {
  const paths = [...new Set([...identityBody.matchAll(/\/dashboard[-.\w]+/g)].map((m) => m[0]))];
  expect(paths.length).toBeGreaterThanOrEqual(5);
  const env = assetsEnv(Object.fromEntries(paths.map((p) => [p, p])));
  for (const path of paths) {
    const res = await call({}, { path, env });
    expect(res.status).toBe(200);
    expect(await res.text()).toBe(path);
  }
});

test("image revalidation forwards If-None-Match without Accept-Encoding", async () => {
  const env = {
    ASSETS: {
      fetch(request) {
        if (request.headers.get("accept-encoding")) {
          return Promise.resolve(new Response("compressed-by-mistake", { status: 500 }));
        }
        if (request.headers.get("if-none-match") === '"abc"') {
          return Promise.resolve(new Response(null, { status: 304, headers: { etag: '"abc"' } }));
        }
        return Promise.resolve(new Response("full", { status: 200, headers: { etag: '"abc"' } }));
      },
    },
  };
  const res = await call(
    { "if-none-match": '"abc"', "accept-encoding": "gzip" },
    { path: "/dashboard.png", env },
  );
  expect(res.status).toBe(304);
  expect(res.headers.get("etag")).toBe('"abc"');
  expect(res.headers.get("cache-control")).toBe(IMAGE_CACHE);
  expect(await res.text()).toBe("");
});

test("image 304 states no length while the 200 keeps the store's", async () => {
  const env = {
    ASSETS: {
      fetch() {
        return Promise.resolve(
          new Response("x", {
            status: 200,
            headers: { etag: '"abc"', "content-length": "999" },
          }),
        );
      },
    },
  };
  const full = await call({}, { path: "/dashboard.png", env });
  expect(full.headers.get("content-length")).toBe("999");
  const revalidated = {
    ASSETS: {
      fetch() {
        return Promise.resolve(
          new Response(null, {
            status: 304,
            headers: { etag: '"abc"', "content-length": "999" },
          }),
        );
      },
    },
  };
  const res = await call(
    { "if-none-match": '"abc"' },
    { path: "/dashboard.png", env: revalidated },
  );
  expect(res.status).toBe(304);
  expect(res.headers.get("content-length")).toBeNull();
  expect(await res.text()).toBe("");
});

test("image revalidation forwards If-Modified-Since and returns Last-Modified", async () => {
  const stamp = "Wed, 01 Jan 2026 00:00:00 GMT";
  const env = {
    ASSETS: {
      fetch(request) {
        expect(request.headers.get("accept-encoding")).toBeNull();
        if (request.headers.get("if-modified-since") === stamp) {
          return Promise.resolve(
            new Response(null, {
              status: 304,
              headers: { etag: '"abc"', "last-modified": stamp },
            }),
          );
        }
        return Promise.resolve(
          new Response("full", {
            status: 200,
            headers: { etag: '"abc"', "last-modified": stamp },
          }),
        );
      },
    },
  };
  const res = await call(
    { "if-modified-since": stamp, "accept-encoding": "gzip" },
    { path: "/dashboard.png", env },
  );
  expect(res.status).toBe(304);
  expect(res.headers.get("etag")).toBe('"abc"');
  expect(res.headers.get("last-modified")).toBe(stamp);
  expect(res.headers.get("cache-control")).toBe(IMAGE_CACHE);
  expect(await res.text()).toBe("");
  const full = await call({}, { path: "/dashboard.png", env });
  expect(full.status).toBe(200);
  expect(full.headers.get("last-modified")).toBe(stamp);
});

test("image HEAD matches GET headers with no body, POST is 405", async () => {
  const env = assetsEnv({ "/dashboard.webp": "webp-bytes" });
  const get = await call({}, { path: "/dashboard.webp", env });
  const head = await call({}, { path: "/dashboard.webp", method: "HEAD", env });
  expect(head.status).toBe(200);
  expect(head.headers.get("cache-control")).toBe(get.headers.get("cache-control"));
  expect((await head.arrayBuffer()).byteLength).toBe(0);
  const posted = await call({}, { path: "/dashboard.webp", method: "POST", env });
  expect(posted.status).toBe(405);
  expect(posted.headers.get("allow")).toBe("GET, HEAD");
  expect(posted.headers.get("content-type")).toBe("text/plain; charset=utf-8");
  expect(posted.headers.get("cache-control")).toBe("no-store");
});

// Failure paths write one JSON line to console.error (Workers Logs). Captured
// rather than printed so the assertions can read the lines back and the run
// stays quiet.
function captureLogs() {
  const lines = [];
  // biome-ignore lint/suspicious/noConsole: the point of this helper is to intercept those writes.
  const original = console.error;
  console.error = (...args) => lines.push(args.join(" "));
  return {
    parse: () => lines.map((line) => JSON.parse(line)),
    restore: () => {
      console.error = original;
    },
  };
}

test("an unhandled throw answers 500 and logs the request that caused it", async () => {
  const logs = captureLogs();
  try {
    const env = {
      ASSETS: { fetch: () => Promise.reject(new Error("asset store unreachable")) },
    };
    const res = await worker.fetch(
      new Request(`${ORIGIN}/dashboard.png`, {
        headers: { "cf-ray": "9a1b2c3d4e5f-TOK" },
      }),
      env,
    );
    expect(res.status).toBe(500);
    expect(await res.text()).toBe("internal error\n");
    expect(res.headers.get("content-type")).toBe("text/plain; charset=utf-8");
    expect(res.headers.get("cache-control")).toBe("no-store");
    for (const name of SECURITY_HEADER_NAMES) {
      expect(res.headers.get(name)).not.toBeNull();
    }
    const [line] = logs.parse();
    expect(line.event).toBe("unhandled");
    expect(line.ray).toBe("9a1b2c3d4e5f-TOK");
    expect(line.method).toBe("GET");
    expect(line.path).toBe("/dashboard.png");
    expect(line.error).toBe("asset store unreachable");
    expect(line.status).toBe(500);
    expect(typeof line.duration_ms).toBe("number");
    // The stack rides along because nothing else on the line says where the
    // throw came from: the request that caused it belongs to a visitor and the
    // isolate is gone by the time anyone reads the line. Folded onto one line,
    // since a raw stack would split the JSON object Workers Logs reads.
    expect(line.stack).toContain("Error: asset store unreachable");
    expect(line.stack).toContain("worker.js");
    expect(line.stack).not.toContain("\n");
    // The failing request is measurable the same way a served one is, so a
    // visitor's report and the log agree on what it cost.
    expect(res.headers.get("server-timing")).toMatch(DUR_SUFFIX_RE);
  } finally {
    logs.restore();
  }
});

test("a HEAD that throws answers 500 with no body, like every other HEAD", async () => {
  const logs = captureLogs();
  try {
    const env = {
      ASSETS: { fetch: () => Promise.reject(new Error("asset store unreachable")) },
    };
    const res = await worker.fetch(new Request(`${ORIGIN}/dashboard.png`, { method: "HEAD" }), env);
    expect(res.status).toBe(500);
    expect(await res.text()).toBe("");
    expect(res.headers.get("content-type")).toBe("text/plain; charset=utf-8");
    const [line] = logs.parse();
    expect(line.event).toBe("unhandled");
    expect(line.method).toBe("HEAD");
    expect(line.status).toBe(500);
  } finally {
    logs.restore();
  }
});

test("asset failures log their status; served requests log nothing", async () => {
  const logs = captureLogs();
  try {
    // The share card is stocked along with the capture: /health reads it, and
    // a store without it is a degraded one, which is its own line.
    const env = assetsEnv({ "/dashboard.webp": "webp-bytes", "/dashboard-card.png": "card" });
    const served = await call({}, { path: "/dashboard.webp", env });
    expect(served.status).toBe(200);
    expect((await call({ "cf-ray": "healthy-TOK" })).status).toBe(200);
    expect((await call({}, { path: "/health", env })).status).toBe(200);
    expect(logs.parse()).toEqual([]);

    const unbound = await call({}, { path: "/dashboard.avif", env: {} });
    expect(unbound.status).toBe(404);
    const missing = await call(
      {},
      {
        path: "/dashboard.avif",
        env: { ASSETS: { fetch: () => new Response("missing", { status: 404 }) } },
      },
    );
    expect(missing.status).toBe(404);
    const broken = await call(
      {},
      {
        path: "/dashboard.avif",
        env: { ASSETS: { fetch: () => new Response("boom", { status: 502 }) } },
      },
    );
    expect(broken.status).toBe(502);
    expect(logs.parse()).toEqual([
      {
        event: "assets-unbound",
        ray: "",
        method: "GET",
        status: 404,
        path: "/dashboard.avif",
        duration_ms: expect.any(Number),
      },
      {
        event: "asset-missing",
        ray: "",
        method: "GET",
        status: 404,
        path: "/dashboard.avif",
        duration_ms: expect.any(Number),
      },
      {
        event: "asset-store-error",
        ray: "",
        method: "GET",
        status: 502,
        path: "/dashboard.avif",
        duration_ms: expect.any(Number),
      },
    ]);
  } finally {
    logs.restore();
  }
});

test("a rejected method on either surface logs the request behind it", async () => {
  const logs = captureLogs();
  try {
    const env = assetsEnv({ "/dashboard.webp": "webp-bytes" });
    const page = await call({ "cf-ray": "9a1b2c3d4e5f-TOK" }, { method: "POST", env });
    expect(page.status).toBe(405);
    const image = await call({}, { path: "/dashboard.webp", method: "PUT", env });
    expect(image.status).toBe(405);
    expect(logs.parse()).toEqual([
      {
        event: "method-not-allowed",
        ray: "9a1b2c3d4e5f-TOK",
        method: "POST",
        path: "/",
        status: 405,
        duration_ms: expect.any(Number),
      },
      {
        event: "method-not-allowed",
        ray: "",
        method: "PUT",
        path: "/dashboard.webp",
        status: 405,
        duration_ms: expect.any(Number),
      },
    ]);
  } finally {
    logs.restore();
  }
});

// The worker's per-isolate line cap, restated here so the test reads as the
// contract rather than a magic number: REFUSAL_LOG_CAP lines carry the
// request, the next one announces the drop, and everything after that is
// silent.
const REFUSAL_LOG_CAP = 20;
const REFUSALS = 40;

test("a repeated refusal stops writing lines and says so once", async () => {
  // A fresh isolate so the per-isolate cap starts at zero: the counters live
  // in module state, and the tests above have already spent some of it.
  const { default: cappedWorker } = await import("./worker.js?refusal-cap");
  const env = staticAssets();
  const logs = captureLogs();
  try {
    for (let i = 0; i < REFUSALS + 2; i += 1) {
      const res = await cappedWorker.fetch(
        new Request(`${ORIGIN}/`, { method: "POST", headers: { "cf-ray": "cap-TOK" } }),
        env,
      );
      // The answer does not change: the cap is on the log line, not on the
      // refusal. A client repeating it still gets its 405 every time.
      expect(res.status).toBe(405);
    }
    const lines = logs.parse();
    expect(lines).toHaveLength(REFUSAL_LOG_CAP + 1);
    // The first REFUSAL_LOG_CAP lines carry the request, as before.
    expect(lines[0]).toEqual({
      event: "method-not-allowed",
      ray: "cap-TOK",
      method: "POST",
      path: "/",
      status: 405,
      duration_ms: expect.any(Number),
    });
    expect(lines[REFUSAL_LOG_CAP - 1].ray).toBe("cap-TOK");
    // The line past the cap says the rest are dropped and names no request,
    // so a reader cannot mistake it for a failure of its own.
    expect(lines[REFUSAL_LOG_CAP]).toEqual({
      event: "method-not-allowed",
      dropped_after: REFUSAL_LOG_CAP,
    });
  } finally {
    logs.restore();
  }
});

// The cap exists to keep a request flood from burying a line an operator
// reads, so it applies to what a client drives. A deploy that shipped without
// the captures is the opposite: the probe's 503 is the only line such a site
// writes, and it is the line that says why every image is a 404. Capped, it
// spends the whole budget in the first minutes of every isolate and the rest
// of a day-long outage reports nothing. The probe's own interval bounds the
// volume, so this event skips the cap and keeps saying so.
test("a degraded health probe keeps logging past the refusal cap", async () => {
  // A fresh isolate so the per-isolate counters start at zero.
  const { default: cappedWorker } = await import("./worker.js?health-cap");
  const logs = captureLogs();
  const checks = REFUSAL_LOG_CAP * 2;
  try {
    for (let i = 0; i < checks; i += 1) {
      const res = await cappedWorker.fetch(
        new Request(`${ORIGIN}/health`, { headers: { "cf-ray": "health-TOK" } }),
        {},
      );
      // The answer does not change: what is under test is the log line, not
      // the probe. A site in this state keeps answering 503 every time.
      expect(res.status).toBe(503);
    }
    const lines = logs.parse();
    expect(lines).toHaveLength(checks);
    for (const line of lines) {
      expect(line).toEqual({
        event: "health-degraded",
        ray: "health-TOK",
        method: "GET",
        path: "/health",
        status: 503,
        duration_ms: expect.any(Number),
        reason: "no asset binding",
      });
    }
  } finally {
    logs.restore();
  }
});

// docs/openapi-site.yaml is the Worker's machine-readable contract, the
// same role docs/openapi.yaml plays for the ingest port. A path the Worker
// serves but the spec omits (or a status it answers but does not declare)
// means a generated client meets an answer its types do not know, so the
// spec is pinned against the surfaces above: every served path, and the
// statuses each one answers.
test("the site OpenAPI declares every served path and its statuses", () => {
  const spec = repoFile(["docs", "openapi-site.yaml"]);
  const imagePaths = [
    "/dashboard.png",
    "/dashboard-card.png",
    "/dashboard.avif",
    "/dashboard-1280.avif",
    "/dashboard-768.avif",
    "/dashboard.webp",
    "/dashboard-1280.webp",
    "/dashboard-768.webp",
  ];
  for (const path of ["/", "/health", "/favicon.ico", ...imagePaths]) {
    expect(spec).toContain(`\n  ${path}:`);
  }
  // The page: 200, 304, 405, 406, 500. The probe: 200, 503 with no body on
  // HEAD. Captures: 200, 304, 404, 410, 405, 500 and the pass-through default.
  // The 410 is declared on its own rather than left to the default, the way
  // the ingest spec declares every status its handlers give: the store
  // answers it for a capture that was once there, and a generated client
  // that only knows the default cannot tell gone from failed.
  for (const code of [
    '"200"',
    '"304"',
    '"405"',
    '"406"',
    '"500"',
    '"503"',
    '"404"',
    '"410"',
    "default:",
  ]) {
    expect(spec).toContain(code);
  }
  expect(spec).toContain("IfModifiedSince");
  expect(spec).toContain("Last-Modified");
  // HTTP-date headers (If-Modified-Since, Last-Modified) carry IMF-fixdate
  // (RFC 9110), not the RFC 3339 date-time format the ingest spec uses for
  // `ts`. Declaring date-time would tell a codegen client to send and
  // expect RFC 3339 here, which the store answers against the HTTP-date
  // it reads. Every such header is declared http-date instead.
  expect(spec.match(/format: http-date/g)).toHaveLength(5);
  expect(spec).not.toContain("format: date-time");
  // The page's 200 and HEAD carry the coding and the length of the body they
  // send, so a client reading headers directly knows what decoding and
  // byte count to expect; both are declared, with the coding tokens.
  expect(spec).toContain("Content-Encoding:");
  expect(spec).toContain("enum: [br, zstd, gzip]");
  expect(spec).toContain('const: "GET, HEAD"');
  expect(spec).toContain("max-age=86400");
  expect(spec).toContain("max-age=300");
  // Every failure carries the same three headers the wire sends: no-store,
  // the length of the body the GET form carries, and the edge timing. The
  // shared components are declared once and referenced by every failure
  // response (the error envelope and the /health probe alike), so a spec
  // that omitted them would tell a generated client a failure is cacheable
  // and unmeasurable where the Worker says otherwise.
  for (const header of ["NoStore", "ContentLength", "ServerTiming", "RetryAfter"]) {
    expect(spec).toContain(`#/components/headers/${header}`);
  }
  // A HEAD failure withholds the body but not its headers: the HEAD twins
  // declare the same Cache-Control/Content-Length/Server-Timing with no
  // content, the way the capture 404/410 HEAD answers already did. A HEAD
  // operation pointing at the GET (body-carrying) failure would tell a
  // generated client to expect a body the Worker never sends.
  for (const head of ["MethodNotAllowedHead", "NotAcceptableHead", "InternalErrorHead"]) {
    expect(spec).toContain(`#/components/responses/${head}`);
  }
  // A HEAD carries the GET's headers, so the spec's HEAD operations declare
  // the same Cache-Control the GET declares: the icon's 304s, the capture
  // HEAD 304 (the GET's carries the day-long image policy), and the probe's
  // 200/503, whose `no-store` the HEAD-only declaration used to omit. The
  // shared failure responses carry `no-store` too, and the shared 406 the
  // `Vary` the page's inline GET 406 already declared, so a generated client
  // reading headers off any answer knows the caching it was handed. The
  // probe and the shared failures state `no-store` through the NoStore
  // component rather than inline, so those slices are pinned by the
  // reference the component carries, not the literal it expands to.
  const headImage304 = spec.slice(spec.indexOf("operationId: headImage"));
  expect(headImage304).toContain("public, max-age=86400");
  const headFavicon = spec.slice(
    spec.indexOf("operationId: headFavicon"),
    spec.indexOf("/dashboard.png:"),
  );
  expect(headFavicon).toContain("public, max-age=300");
  expect(headFavicon.match(/public, max-age=300/g)).toHaveLength(2);
  const health = spec.slice(
    spec.indexOf("operationId: getHealth"),
    spec.indexOf("operationId: getFavicon"),
  );
  expect(health).toContain("#/components/headers/NoStore");
  expect(health.match(/#\/components\/headers\/NoStore/g).length).toBeGreaterThanOrEqual(4);
  // The capture default forwards the store wait on 429/503, and a non-200/304
  // success or redirect is rewritten to 502 rather than passed through. The
  // 502 is declared beside the default on both capture operations, the way
  // the ingest spec declares every status its handlers give: a generated
  // client that only knows the default cannot tell a rewritten success
  // wearing 502 from a store outage wearing the store's own status.
  expect(spec).toContain("rewritten to");
  expect(spec).toContain("Retry-After");
  expect(spec).toContain('"502":');
  const shared = spec.slice(spec.indexOf("MethodNotAllowed:"));
  expect(shared).toContain("#/components/headers/NoStore");
  expect(shared).toContain("const: Accept-Encoding");
  // Every capture answer carries Server-Timing, the 200/304 pair ahead of
  // the failures included, and every capture 200 states its length: the
  // info description promises Server-Timing on every answer, and the
  // capture block used to omit it on 200/304 (GET) and 200 (HEAD) while
  // declaring it on the failures, so a generated client read those
  // successes as untimed and lengthless where the Worker sends both.
  const image = spec.slice(spec.indexOf("Image:"));
  expect(image.match(/#\/components\/headers\/ServerTiming/g).length).toBeGreaterThanOrEqual(8);
  expect(image.match(/#\/components\/headers\/ContentLength/g).length).toBeGreaterThanOrEqual(5);
  // The icon's GET 200 states its length the way its HEAD twin already did:
  // the bytes are in the Worker, and Content-Length is the header a HEAD
  // carries, so the GET declaring it is the sibling pattern, not a new one.
  const getFavicon = spec.slice(
    spec.indexOf("operationId: getFavicon"),
    spec.indexOf("operationId: headFavicon"),
  );
  expect(getFavicon).toContain("#/components/headers/ContentLength");
  // Every answer carries the security header set, so the info description
  // states it by name the way the ingest spec states its own: a generated
  // client or scanner reading only this spec reads the same set off either
  // operation. The CSP value's script hash is checked against the page in
  // the CSP test above; here the set is pinned by header name and the
  // directives the Worker sets, not the hash.
  for (const header of [
    "X-Content-Type-Options: nosniff",
    "X-Frame-Options: DENY",
    "Strict-Transport-Security: max-age=31536000; includeSubDomains",
    "Referrer-Policy: strict-origin-when-cross-origin",
    "Content-Security-Policy",
  ]) {
    expect(spec).toContain(header);
  }
  // The served bodies are declared, not only the failures: the page's
  // text/html was the one 200 with a content block, so a generated client
  // read the icon and every capture as bodyless. The icon is SVG the
  // Worker writes itself; a capture's type is the store's, by extension.
  for (const type of ["image/svg+xml:", "image/png:", "image/avif:", "image/webp:"]) {
    expect(spec).toContain(type);
  }
  // No path honours Range: the Worker strips it to the store and answers
  // the page, icon and captures whole, so the spec says so where a client
  // reads the surface contract rather than learning it from a 200 to a
  // ranged request.
  expect(spec).toContain("No path honours `Range`");
});
