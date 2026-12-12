#!/usr/bin/env python3
# Copyright (C) 2026 Marcel W. Wysocki
# SPDX-License-Identifier: MIT
"""Render a tmux ANSI capture (SGR truecolor/256/8) to a PNG screenshot.

Usage: screenshot.py <capture.txt> <out.png> [scale] [cols] [rows]
       screenshot.py -h|--help

scale defaults to 2; cols and rows default to 0, which measures the capture
instead of taking the pane geometry from the caller.

Dependencies are declared in scripts/requirements.txt (pyte, wcwidth,
pillow) and installed --no-deps, so all three are required, not just the two
this file imports directly.

The capture must come from `tmux capture-pane -e -p` (one line per row,
escape sequences preserved). Rendering uses Meslo (LG Nerd Font where it is
installed), the family the shipped capture was made with, on the toktop.ai
dark base the TUI paints, and falls back per character to any installed
Noto Sans Mono face, so a model id or agent name written in CJK, Cyrillic,
Greek, Arabic, Hebrew, Devanagari or Thai is drawn as itself rather than as
the .notdef box a Latin-only face draws for every character outside it. Set
TOKTOP_SCREENSHOT_FONT to a regular-weight
.ttf when no Meslo build
is installed where the script looks.

Exit codes: 0 the image was written, 1 a runtime failure (unreadable
capture, missing dependency, no usable font), 2 a usage error (unknown
option, missing or extra argument, a value that is not a non-negative
integer). The written path and its size go to stdout; everything else
goes to stderr.
"""

from __future__ import annotations

import contextlib
import fnmatch
import os
import re
import string
import sys
from pathlib import Path
from typing import TYPE_CHECKING, TextIO

if TYPE_CHECKING:
    from PIL import Image as PILImage
    from PIL.ImageDraw import ImageDraw
    from PIL.ImageFont import FreeTypeFont
    from pyte import Screen
    from pyte.screens import Char

RGB = tuple[int, int, int]
# (rows, cols, cell width, cell height): the geometry _draw_cells walks.
_CellGrid = tuple[int, int, int, int]

ANSI_RE = re.compile(
    rb"\x1b(?:\[[0-9;?]*[a-zA-Z]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[()][A-Z0-9])",
)

BG: RGB = (13, 17, 23)  # #0d1117, matches internal/ui/theme.go cBase
FG_DEFAULT: RGB = (215, 221, 229)  # #d7dde5


# Font roots cover the common layouts; exact subdirectories vary by distro.
# Each root is offered only on the platform that installs there: an ungated
# "/usr/share/fonts" on Windows (or a "C:\Windows\Fonts" on Linux) is a
# glob over a path that cannot exist, useless at best and, on a
# case-insensitive filesystem, a hit on an unrelated directory that merely
# shares the name. Path.home() is resolved with the same gating, so a home
# that resolves to a non-user path contributes no root rather than a
# filesystem-root-relative one.
def _append_home_root(roots: list[str], *parts: str) -> None:
    with contextlib.suppress(RuntimeError, OSError):
        roots.append(str(Path.home().joinpath(*parts)))


def _font_roots() -> tuple[str, ...]:
    roots: list[str] = []
    if sys.platform.startswith("linux"):
        roots += ["/usr/share/fonts", "/usr/local/share/fonts"]
        _append_home_root(roots, ".local", "share", "fonts")
    elif sys.platform == "darwin":
        roots += ["/Library/Fonts"]
        _append_home_root(roots, "Library", "Fonts")
    elif sys.platform == "win32":
        # Absolute only, the rule the Go XDG readers apply: a relative
        # WINDIR/LOCALAPPDATA would search fonts under the working directory
        # and could pick up an unrelated tree that shares the name.
        # ASCII whitespace only, the rule a path carrying a Unicode space
        # follows everywhere else in this tree: str.strip() with no argument
        # would eat a leading U+00A0 that is part of the directory name.
        windir = os.environ.get("WINDIR", "").strip(string.whitespace)
        if not windir or not Path(windir).is_absolute():
            windir = "C:\\Windows"
        roots.append(str(Path(windir) / "Fonts"))
        local = os.environ.get("LOCALAPPDATA", "").strip(string.whitespace)
        if local and Path(local).is_absolute():
            roots.append(str(Path(local) / "Microsoft" / "Windows" / "Fonts"))
        else:
            _append_home_root(
                roots, "AppData", "Local", "Microsoft", "Windows", "Fonts"
            )
    return tuple(roots)


FONT_ROOTS: tuple[str, ...] = _font_roots()

# The 16 ANSI colors as SGR 30-37/90-97, tuned to the dashboard's palette.
ANSI16: dict[int, RGB] = {
    0: (95, 107, 122),  # black-ish (cBorder)
    1: (227, 109, 109),  # red
    2: (76, 195, 138),  # green / accent
    3: (227, 179, 65),  # yellow / warm
    4: (122, 162, 212),  # blue
    5: (201, 149, 108),  # unused ANSI magenta; sand, not purple
    6: (94, 200, 216),  # cyan
    7: (215, 221, 229),  # white / fg
}

# Positional arguments are src out [scale] [cols] [rows]; scale, cols and rows
# are optional and default to 2x, autodetected. 0 is a valid cols or rows, so
# autodetect is spelled as 0 rather than as an absent argument.
MIN_ARGS = 2
OPTIONAL_ARGS: tuple[tuple[str, int], ...] = (
    ("scale", 2),
    ("cols", 0),
    ("rows", 0),
)
MAX_ARGS = MIN_ARGS + len(OPTIONAL_ARGS)

# Bounds on the render geometry. Image size is cols*cell_w by rows*cell_h
# pixels at scale, so an unbounded scale/cols/rows multiplies straight into
# the Pillow allocation: scale 100000 on a real capture asks for terabytes
# and dies in the allocator instead of with a usage error. A dashboard
# capture is a few hundred columns by a few dozen rows at scale 2; the caps
# sit orders of magnitude past that and only refuse the overflow shape.
MAX_SCALE = 16
MAX_COLS = 4096
MAX_ROWS = 4096
MAX_CAPTURE_BYTES = 64 << 20

# The two help spellings Go's flag package also accepts, so the two CLIs in
# this repo answer 'script --help' the same way.
HELP_FLAGS: frozenset[str] = frozenset({"-h", "--help"})

# A truecolor SGR payload is #rrggbb.
HEX_DIGITS = 6

# A Unicode noncharacter no font holds a glyph for, so drawing it yields the
# face's .notdef box. _covers compares a character's mask against this one to
# tell a glyph the face has from the box it draws in its place.
UNMAPPED = "\U0010fffe"


def _glob_variants(pattern: str) -> list[str]:
    # Path.glob is case-sensitive where the filesystem is (Linux), so a
    # lowercase-only pattern misses the .TTF/.OTF shipping there while
    # matching on Windows/macOS. Try the uppercased extension and the fully
    # lowercased pattern too; on a case-insensitive filesystem the extra
    # globs return the same hits, so the caller dedupes.
    patterns = [pattern]
    lowered = pattern.lower()
    if lowered.endswith((".ttf", ".otf", ".ttc")):
        patterns.append(
            pattern[: -len(lowered.rsplit(".", 1)[-1]) - 1]
            + "."
            + lowered.rsplit(".", 1)[-1].upper()
        )
    if lowered not in patterns:
        patterns.append(lowered)
    return patterns


def _search(pattern: str) -> list[str]:
    hits: list[str] = []
    # The stem casing varies the same way on Linux: the Nerd Font Meslo is
    # shipped MESLO-...-REGULAR.TTF by some distro packages while the caller
    # asks for "Meslo...", and a case-sensitive glob then finds nothing
    # where Windows/macOS (case-insensitive filesystems) match. The exact
    # glob variants cover the common casings; _search_folded covers the
    # rest. Both dedupe against the hits already collected.
    for root in FONT_ROOTS:
        for pat in _glob_variants(pattern):
            for p in sorted(Path(root).glob(f"**/{pat}")):
                s = str(p)
                if s not in hits:
                    hits.append(s)
        hits.extend(_search_folded(root, pattern, hits))
    return hits


def _search_folded(root: str, pattern: str, seen: list[str]) -> list[str]:
    """Return files under root whose name matches pattern ignoring case.

    A case-sensitive Path.glob cannot express that match, so the walk
    enumerates the tree once per root per pattern; the font roots hold at
    most a few thousand files, and this runs only beside the exact glob,
    so the walk is the cheap half of finding a differently-cased Meslo.
    """
    out: list[str] = []
    base = Path(root)
    if not base.is_dir():
        return out
    for p in sorted(base.rglob("*")):
        if not p.is_file():
            continue
        if fnmatch.fnmatchcase(p.name.lower(), pattern.lower()):
            s = str(p)
            if s not in seen and s not in out:
                out.append(s)
    return out


def display_width(text: str) -> int:
    """Return the terminal columns text occupies.

    Characters a terminal gives two cells to -- the East Asian Wide and
    Fullwidth classes, which is where every CJK ideograph, kana, Hangul
    syllable and fullwidth form sits -- count two, and the combining marks
    and zero-width joiners inside one grapheme cluster count zero. len()
    counts all three as one character, so it under-measures a row of Japanese
    model names by a third and over-measures a row of emoji by however many
    joiners the sequences carry.

    wcwidth is the same table pyte lays the screen out with, so measuring
    here and laying out there cannot disagree; both read the same Unicode
    data from the same installed pin.
    """
    from wcwidth import wcswidth  # ruff: ignore[import-outside-top-level]

    # wcswidth returns -1 for a control character, which a sanitized capture
    # cannot hold but a hand-written one can. A row of them measures as one
    # column each, which is the widest a control ever draws.
    return max(int(wcswidth(text)), 0)


# Nerd Font build of Meslo carries Latin, box drawing and the Powerline
# glyphs and nothing else, so every CJK, Cyrillic, Greek, Arabic, Hebrew,
# Devanagari or Thai character the TUI renders -- a model id, an agent name,
# an engine's own error string -- came out of one Latin face as .notdef.
#
# The list is the site's --mono stack (site/worker.js) translated to faces
# rather than family names: whatever the reader's terminal falls back to, the
# renderer picks up from the same list. A name the reader's platform does not
# install is skipped, and the last entry is whatever monospace the platform
# resolves, so a machine with none of the named faces still renders through
# its own default rather than through nothing.
#
# Order is by how much of the dashboard a script covers, not alphabetically:
# a CJK face also carries the Han kana and Hangul, so it goes first and
# covers three of the entries below it.
FALLBACK_PATTERNS: tuple[str, ...] = (
    "NotoSansMonoCJK*.ttc",
    "NotoSansMonoCJK*.otf",
    "NotoSansCJK*.ttc",
    "NotoSansMonoDevanagari*.ttf",
    "NotoSansMonoArabic*.ttf",
    "NotoSansMonoHebrew*.ttf",
    "NotoSansMonoThai*.ttf",
    "NotoSansMono*.ttf",
    "*Mono*.ttf",
    "*Mono*.otf",
    "*Mono*.ttc",
)


def resolve_fallback_fonts() -> tuple[str, ...]:
    """Return the fallback face paths, in the order a glyph is tried.

    Empty when no installed face is a candidate, which is not a failure: the
    primary face still draws Latin and box drawing, and the renderer falls
    back to it for everything it cannot find elsewhere rather than skipping
    the glyph.
    """
    found: list[str] = []
    for pattern in FALLBACK_PATTERNS:
        for path in _search(pattern):
            if path not in found:
                found.append(path)
    return tuple(found)


def _covers(font: FreeTypeFont, ch: str) -> bool:
    """Whether font draws ch, rather than its .notdef box.

    pillow's getmask on a face with no glyph for ch returns the face's
    .notdef rectangle, which is a real bitmap and so cannot be told from a
    drawn character by size alone. U+10FFFE is a noncharacter: no font holds a
    glyph for one, so its mask is always .notdef, and a character whose mask
    differs from that one is a character the face draws. Reading the cmap
    would be exact, and pillow exposes no reader for one.
    """
    try:
        drawn = font.getmask(ch).getbbox() != font.getmask(UNMAPPED).getbbox()
    except (OSError, ValueError):
        return False
    return bool(drawn)


def resolve_fonts() -> tuple[str, str]:
    """Return (regular, bold) ttf paths for the dashboard's font family.

    TOKTOP_SCREENSHOT_FONT pins an explicit regular-weight face; its Bold
    sibling is used when present. Otherwise the standard font roots are
    searched, preferring a Nerd Font build of Meslo.

    Raises:
        SystemExit: no usable regular-weight face was found.
    """
    # ASCII-stripped only, the rule $TOKTOP_SSH_PASSWORD and $GITHUB_TOKEN
    # follow on the Go side: `export TOKTOP_SCREENSHOT_FONT=$(cat font.path)`
    # keeps the newline, and a path carrying one names no file, so the check
    # below reports a file the operator can see does exist. str.strip() with
    # no argument also removes Unicode spaces — U+00A0, U+3000 — which a font
    # file name may legitimately start or end with, and would then look for
    # the bare name instead of the file on disk.
    if override := os.environ.get("TOKTOP_SCREENSHOT_FONT", "").strip(
        string.whitespace
    ):
        pinned = Path(override)
        if not pinned.is_file():
            print(
                f"screenshot.py: TOKTOP_SCREENSHOT_FONT: no such file: {override}",
                file=sys.stderr,
            )
            raise SystemExit(1)
        # Only the file name is rewritten: a directory whose own name carries
        # "Regular" would otherwise be turned into a path that does not exist,
        # and the check below would fall back to the regular face for the bold
        # one, silently rendering every bold glyph in the wrong weight.
        bold_name = pinned.name.replace("Regular", "Bold")
        sibling = pinned.with_name(bold_name)
        return override, str(sibling) if sibling.is_file() else override
    regular = _search("Meslo*Nerd*[Rr]egular*.ttf") or _search("Meslo*.ttf")
    if not regular:
        print(
            "screenshot.py: no Meslo Nerd Font found; install one or set "
            "TOKTOP_SCREENSHOT_FONT to a regular-weight .ttf",
            file=sys.stderr,
        )
        raise SystemExit(1)
    bold = _search("Meslo*Nerd*[Bb]old*.ttf") or regular
    return regular[0], bold[0]


def load_fonts(regular: str, bold: str, size: int) -> tuple[FreeTypeFont, FreeTypeFont]:
    """Open both faces at size, naming the path a face fails to load from.

    Existence is all resolve_fonts can check, so a pinned file that is not a
    face, a Bold sibling that is a truncated download, and a file the caller
    cannot read all fail here. Uncaught they are a traceback out of a
    renderer, naming neither the variable nor the path. pillow's own message
    names no path either, so the role and the path are printed here.

    Raises:
        SystemExit: a face could not be opened.
    """
    # Imported here for the same reason render imports pillow: the module has
    # to answer --help with no dependency installed.
    from PIL import ImageFont  # ruff: ignore[import-outside-top-level]

    loaded: list[FreeTypeFont] = []
    for role, path in (("regular", regular), ("bold", bold)):
        try:
            loaded.append(ImageFont.truetype(path, size))
        except OSError as e:
            print(f"screenshot.py: {role} font {path}: {e}", file=sys.stderr)
            raise SystemExit(1) from e
    return loaded[0], loaded[1]


def load_fallback_fonts(paths: tuple[str, ...], size: int) -> tuple[FreeTypeFont, ...]:
    """Open every usable fallback face at size, skipping the rest.

    Unlike the primary pair, a fallback that cannot be opened is dropped
    rather than fatal: the list is one entry per script the reader's platform
    may or may not have installed, and the renderer draws through the primary
    face whatever this returns empty. A path here that names a directory or a
    truncated download would otherwise cost the whole screenshot.
    """
    from PIL import ImageFont  # ruff: ignore[import-outside-top-level]

    faces: list[FreeTypeFont] = []
    for path in paths:
        try:
            faces.append(ImageFont.truetype(path, size))
        except OSError as e:
            print(f"screenshot.py: fallback font {path}: {e}", file=sys.stderr)
    return tuple(faces)


def select_faces(
    screen: Screen,
    rows: int,
    cols: int,
    primary: tuple[FreeTypeFont, ...],
    fallbacks: tuple[FreeTypeFont, ...],
) -> dict[str, FreeTypeFont]:
    """Map each character on screen to a face that has a glyph for it.

    A Nerd Font build of Meslo carries Latin, box drawing and the Powerline
    glyphs and nothing else, so drawing every cell through it puts the face's
    .notdef box wherever the dashboard holds anything outside Latin -- and the
    dashboard holds a model id, an agent name and an engine's own error string
    in whatever script the engine and the user wrote them in.

    The table is built from the characters actually on screen, not from the
    whole Unicode range, and built once for the frame rather than per cell: a
    coverage probe rasterizes a face twice, and doing it inside the draw loop
    would rasterize every cell of the dashboard twice over.

    A character no installed face covers is absent from the table and is drawn
    from the primary face, which is the .notdef box. That is what a machine
    with no font for the script in its capture can show.
    """
    faces: dict[str, FreeTypeFont] = {}
    onscreen = {screen.buffer[y][x].data for y in range(rows) for x in range(cols)}
    for ch in onscreen:
        if ch in {" ", ""}:
            continue
        for face in (*primary, *fallbacks):
            if _covers(face, ch):
                faces[ch] = face
                break
    return faces


def usage(out: TextIO) -> None:
    """Write the module docstring, the usage text, to out."""
    print((__doc__ or "screenshot.py").strip(), file=out)


def parse_int(name: str, raw: str) -> int:
    """Parse raw as an integer, naming the argument in any failure."""
    try:
        return int(raw)
    except ValueError:
        print(f"screenshot.py: {name} must be an integer, got {raw!r}", file=sys.stderr)
        raise SystemExit(2) from None


def parse_optional(args: list[str]) -> tuple[int, int, int]:
    """Parse the optional scale, cols and rows, falling back to their defaults.

    The values are positional and may be omitted only from the right, so the
    count of what was passed decides which default each missing one gets.
    """
    parsed = [
        parse_int(name, args[MIN_ARGS + i]) if len(args) > MIN_ARGS + i else default
        for i, (name, default) in enumerate(OPTIONAL_ARGS)
    ]
    scale, cols, rows = parsed
    return scale, cols, rows


def _require_between(name: str, value: int, low: int, high: int) -> None:
    """Exit 2 unless value is within [low, high], naming the argument."""
    if value < low:
        print(f"screenshot.py: {name} must be >= {low}, got {value}", file=sys.stderr)
        raise SystemExit(2)
    if value > high:
        print(f"screenshot.py: {name} must be <= {high}, got {value}", file=sys.stderr)
        raise SystemExit(2)


def _validate_geometry(scale: int, cols: int, rows: int) -> None:
    """Refuse geometry the image allocation or the parser cannot take."""
    _require_between("scale", scale, 1, MAX_SCALE)
    _require_between("cols", cols, 0, MAX_COLS)
    _require_between("rows", rows, 0, MAX_ROWS)


def _read_capture(src: str) -> bytes:
    """Read the capture at src, refusing a file past the size cap."""
    try:
        with Path(src).open("rb") as fh:
            data = fh.read(MAX_CAPTURE_BYTES + 1)
    except OSError as e:
        print(f"screenshot.py: {src}: {e}", file=sys.stderr)
        raise SystemExit(1) from e
    if len(data) > MAX_CAPTURE_BYTES:
        print(
            f"screenshot.py: {src}: capture exceeds {MAX_CAPTURE_BYTES} bytes",
            file=sys.stderr,
        )
        raise SystemExit(1)
    return data.rstrip(b"\r\n")


def _measure_geometry(
    src: str, lines: list[bytes], cols: int, rows: int
) -> tuple[int, int]:
    """Measure autodetected geometry and refuse it past the same caps."""
    if cols <= 0:
        # Count display columns after stripping escapes: braille dots are 3
        # UTF-8 bytes, and a CJK, Hangul or fullwidth glyph is one character
        # occupying two terminal cells. len() of the decoded line counted
        # both as one, so a row of Japanese model names measured a third
        # short, pyte truncated it at that width, and every cell past the
        # cut was dropped from the image -- a screenshot that silently lost
        # the right-hand part of the dashboard it was made to show.
        cols = max(
            display_width(ANSI_RE.sub(b"", ln).decode("utf-8", "replace"))
            for ln in lines
        )
    if rows <= 0:
        rows = len(lines)
    # Measured geometry lands in the same caps: a capture wider or taller
    # than any terminal multiplies into the image just as an explicit
    # cols/rows past the cap would.
    if cols > MAX_COLS or rows > MAX_ROWS:
        print(
            f"screenshot.py: {src}: capture is {cols}x{rows} cells, "
            f"past the {MAX_COLS}x{MAX_ROWS} bound",
            file=sys.stderr,
        )
        raise SystemExit(1)
    return cols, rows


def main() -> None:
    """Validate the command line and render the capture."""
    args = sys.argv[1:]
    # Options are named before the help flag is answered and before the arity
    # is judged: a lone mistyped flag is one argument, so the count check ran
    # first and answered it with the whole usage screen, which says nothing
    # about the flag that was wrong. The help spellings are exempt here and
    # read below, so 'screenshot.py --help --bogus' still exits 2, the way
    # 'toktop --help --bogus' does, instead of printing help and exiting 0
    # over a flag the parser never looked at.
    for a in args:
        if a.startswith("-") and a not in HELP_FLAGS:
            print(
                f"screenshot.py: unknown option {a!r} (see 'screenshot.py --help')",
                file=sys.stderr,
            )
            raise SystemExit(2)
    if any(a in HELP_FLAGS for a in args):
        usage(sys.stdout)
        raise SystemExit(0)
    if len(args) < MIN_ARGS:
        usage(sys.stderr)
        raise SystemExit(2)
    if len(args) > MAX_ARGS:
        print(
            f"screenshot.py: unexpected argument {args[MAX_ARGS]!r} "
            "(see 'screenshot.py --help')",
            file=sys.stderr,
        )
        raise SystemExit(2)
    src, out = args[0], args[1]
    # Exact pane geometry keeps pyte from wrapping or scrolling; pass the
    # values of #{pane_width} #{pane_height} from the capturing tmux session.
    # 0 in either means autodetect from the capture, so zero stays valid.
    scale, cols, rows = parse_optional(args)
    _validate_geometry(scale, cols, rows)
    render(src, out, scale, cols, rows)


def render(src: str, out: str, scale: int, cols: int, rows: int) -> None:
    """Draw the capture in src as a PNG at out, one cell per terminal cell.

    A cols or rows of 0 measures the capture instead of taking the pane
    geometry from the caller.
    """
    try:
        # Imported here, not at module scope, so `screenshot.py --help` works
        # without pyte/pillow and the except branch below reports them by name.
        import pyte  # ruff: ignore[import-outside-top-level]
        from PIL import Image, ImageDraw  # ruff: ignore[import-outside-top-level]
    except ImportError as e:
        print(f"screenshot.py: missing dependency ({e})", file=sys.stderr)
        print(
            "install with: make scripts-env, then run: "
            "make screenshot CAPTURE=<file> OUT=<file>",
            file=sys.stderr,
        )
        raise SystemExit(1) from e

    # Bounded read: a capture is one terminal screen (kilobytes), so a file
    # past the cap is not a capture and reading it whole only spends memory
    # the render would then fail on anyway.
    data = _read_capture(src)

    lines = [ln.rstrip(b"\r") for ln in data.split(b"\n")]
    cols, rows = _measure_geometry(src, lines, cols, rows)
    # Rejoin with CRLF: capture-pane trims trailing spaces, so bare \n would
    # start each row at the previous row's final column instead of col 0.
    text = b"\r\n".join(lines).decode("utf-8", errors="replace")
    screen = pyte.Screen(cols, rows)
    stream = pyte.Stream(screen)
    stream.feed(text)
    # feed() leaves the cursor on a final empty line when the capture ends in
    # a newline; rstrip above prevents that, so screen rows map 1:1. Cells
    # holding "" are the trailing half of a double-width glyph, drawn from
    # its leading cell, so they render as nothing.

    cell_w = 9 * scale
    cell_h = 19 * scale
    font_size = 16 * scale
    font_path, font_bold_path = resolve_fonts()
    font, font_bold = load_fonts(font_path, font_bold_path, font_size)
    fallback_paths = resolve_fallback_fonts()
    fallbacks = load_fallback_fonts(fallback_paths, font_size)
    faces = select_faces(screen, rows, cols, (font, font_bold), fallbacks)

    img = Image.new("RGB", (cols * cell_w, rows * cell_h), BG)
    draw = ImageDraw.Draw(img)
    _draw_cells(screen, (rows, cols, cell_w, cell_h), draw, faces, (font, font_bold))

    _save_image(img, out)
    print(f"{out}: {img.width}x{img.height} from {cols}x{rows} cells")
    record_faces(font_path, font_bold_path, faces, fallback_paths, fallbacks)


def _save_image(img: PILImage.Image, out: str) -> None:
    try:
        img.save(out)
    except OSError as e:
        print(f"screenshot.py: {out}: {e}", file=sys.stderr)
        raise SystemExit(1) from e


def _is_blank(cell: Char) -> bool:
    # pyte spells the default colour "default", never None, so a blank cell
    # with no colour of its own is the one that draws nothing: checking
    # `is None` here never matched, and every blank space fell through to a
    # no-op draw.text below.
    return cell.data == " " and cell.bg == "default" and cell.fg == "default"


def _draw_cells(
    screen: Screen,
    grid: _CellGrid,
    draw: ImageDraw,
    faces: dict[str, FreeTypeFont],
    primary: tuple[FreeTypeFont, FreeTypeFont],
) -> None:
    """Draw every screen cell onto draw, one cell per terminal cell."""
    rows, cols, cell_w, cell_h = grid
    font, font_bold = primary
    for y in range(rows):
        line = screen.buffer[y]
        x = 0
        while x < cols:
            cell = line[x]
            if _is_blank(cell):
                x += 1
                continue
            fg = ansi_or_truecolor(cell.fg) or FG_DEFAULT
            bg = ansi_or_truecolor(cell.bg)
            bold = cell.bold
            if bg is not None:
                draw.rectangle(
                    [
                        x * cell_w,
                        y * cell_h,
                        (x + 1) * cell_w - 1,
                        (y + 1) * cell_h - 1,
                    ],
                    fill=bg,
                )
            face = faces.get(cell.data) or (font_bold if bold else font)
            draw.text(
                (x * cell_w + cell_w // 2, y * cell_h + cell_h // 2),
                cell.data,
                font=face,
                fill=fg,
                anchor="mm",
            )
            x += 1


def record_faces(
    font_path: str,
    font_bold_path: str,
    faces: dict[str, FreeTypeFont],
    fallback_paths: tuple[str, ...],
    fallbacks: tuple[FreeTypeFont, ...],
) -> None:
    """Print the faces the pixels were drawn with.

    The image is a build output, and the font files are inputs the operator
    installs rather than pins declare, so a recapture on a machine with a
    different Meslo build (or a different fallback face winning the glob)
    produces different pixels with nothing saying which face made them. The
    lines are the record, the way the Go binary's buildinfo names its
    toolchain: a second render with the same lines is the same inputs. Only
    the faces actually drawn are named, so the record stays the handful of
    files that made the pixels rather than every mono face the glob found.
    """
    print(f"font: {font_path}")
    print(f"font-bold: {font_bold_path}")
    drawn = {id(face) for face in faces.values()}
    for fallback_path, face in zip(fallback_paths, fallbacks, strict=True):
        if id(face) in drawn:
            print(f"font-fallback: {fallback_path}")


def ansi_or_truecolor(color: str | None) -> RGB | None:
    """Map pyte color names to RGB tuples.

    Returns:
        An RGB tuple, or None when the name is unknown or default.
    """
    if color is None:
        return None
    v = color.lstrip("#")
    if len(v) == HEX_DIGITS and all(c in string.hexdigits for c in v):
        return (int(v[0:2], 16), int(v[2:4], 16), int(v[4:6], 16))
    named: dict[str, int | None] = {
        "black": 0,
        "red": 1,
        "green": 2,
        "brown": 3,
        "blue": 4,
        "magenta": 5,
        "cyan": 6,
        "white": 7,
        "brightblack": 8,
        "brightred": 9,
        "brightgreen": 10,
        "brightbrown": 11,
        "brightyellow": 11,
        "brightblue": 12,
        "brightmagenta": 13,
        "brightcyan": 14,
        "brightwhite": 15,
        "default": None,
    }
    key = color.lower().replace("light", "bright")
    idx = named.get(key)
    if idx is None:
        return None
    if idx < len(ANSI16):
        return ANSI16[idx]
    # bright variants reuse the palette
    return ANSI16[idx - len(ANSI16)]


if __name__ == "__main__":
    main()
