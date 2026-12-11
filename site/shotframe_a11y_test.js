// The capture frame's edge and its caption divider identify the figure
// the same way the bar and the code block rules identify theirs (WCAG
// 1.4.11): at --line the frame sat at about 1.3:1 on the dark ground it
// re-points to and on the light page it can sit on, so the product image
// read as borderless. The --dim token on the re-pointed dark ground is
// the measured replacement, and forced colors keeps the system canvas
// pair so a single-color system theme cannot collapse the frame away.
import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("./worker.js", import.meta.url), "utf8");
const rel = (hex) => {
  const lin = (c) => {
    const s = c / 255;
    return s <= 0.039_28 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  const rgb = [0, 2, 4].map((i) => lin(Number.parseInt(hex.slice(1 + i, 3 + i), 16)));
  return 0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2];
};
const ratio = (a, b) => {
  const [hi, lo] = [rel(a), rel(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};
const token = (name) => src.match(new RegExp(`${name}: "(#[0-9a-f]{6})"`, "i"))?.[1];
const SHOT_RE = /\.shot \{[^}]*\}/;
const SHOT_CAPTION_RE = /\.shot figcaption \{[^}]*\}/;
const SHOT_FORCED_RE = /@media \(forced-colors: active\) \{\s*\.shot \{[^}]*\}[\s\S]*?\n {2}\}/;

describe("capture frame boundary", () => {
  test("meets the 3:1 floor, forced colors included", () => {
    const frame = src.match(SHOT_RE)?.[0] ?? "";
    expect(frame, ".shot matched no rule").toContain("border: 1px solid var(--dim)");
    expect(frame, ".shot still draws its edge with --line").not.toContain("solid var(--line)");
    const caption = src.match(SHOT_CAPTION_RE)?.[0] ?? "";
    expect(caption, ".shot figcaption matched no rule").toContain(
      "border-bottom: 1px solid var(--dim)",
    );
    for (const bg of [token("bg"), token("panel")]) {
      expect(ratio(token("dim"), bg)).toBeGreaterThanOrEqual(3);
    }
    const forced = src.match(SHOT_FORCED_RE)?.[0] ?? "";
    expect(forced).toContain(".shot { border-color: CanvasText; }");
    expect(forced).toContain(".shot figcaption { border-bottom-color: CanvasText; }");
  });
});
