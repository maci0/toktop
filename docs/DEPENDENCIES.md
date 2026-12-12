# Dependencies

Every external package this repository ships or runs on, and the reason it is
here. A dependency that cannot answer "what replaced writing it" does not land,
and `internal/repogate/deps_test.go` fails the build when a module in go.mod's
direct require block is neither imported nor listed below.

Pins live in one place per ecosystem: go.mod plus go.sum for Go, the
requirements files under scripts/ for Python, the Makefile for the tools that
run from a `go run` or `bunx` pin. No floating ranges anywhere. There is no
`uv.lock`: pyproject.toml declares no project, nothing in the tree runs
`uv sync`, and a lock file beside a project-less pyproject records a
`requires-python` no recipe here honors. `uv` installs the two requirements
files and nothing else.

## Go, linked into the binary

| Module | License | Why it is here |
| --- | --- | --- |
| github.com/charmbracelet/bubbletea | MIT | TUI event loop, alt-screen handling, and the key decoding that every interactive control needs. |
| github.com/charmbracelet/lipgloss | MIT | Style, layout, and color profile detection for the theme in internal/ui. |
| github.com/klauspost/compress | BSD-3-Clause | zstd decode for dsh session stores. stdlib has no zstd, and the zstd payloads there are large enough to matter. The module LICENSE also carries an Apache-2.0 section, but scoped to `gzhttp/*`, which this tree never links; the linked `zstd` package is BSD-3-Clause under the module LICENSE head. |
| github.com/rivo/uniseg | MIT | Grapheme cluster iteration, so truncation and width never split an emoji or a combining sequence. |
| golang.org/x/crypto | BSD-3-Clause | SSH client, agent, and known-hosts handling for the remote collector. |
| golang.org/x/sys | BSD-3-Clause | The host vitals syscalls stdlib does not expose: sysctl, uname and clock reads on Unix, the named-pipe error codes and lazy system DLLs on Windows. |
| golang.org/x/term | BSD-3-Clause | Raw-mode terminal control and window size. |
| golang.org/x/text | BSD-3-Clause | Unicode normalization (NFC) and case folding for agent names and paths, which are compared across filesystems that disagree about form. |
| modernc.org/sqlite | BSD-3-Clause, SQLite public domain | Pure-Go SQLite driver for the crush and opencode session databases, behind the sqlite build tag. CGO stays off so cross-compilation and reproducible builds are unaffected. |

modernc.org/sqlite ships the SQLite sources in the public domain, and its
own code is BSD-3-Clause. No linked module here carries an Apache-2.0 patent
grant in the code the binary links: klauspost/compress's Apache-2.0 section
covers only its unlinked `gzhttp` package. Both are compatible with this
repository's MIT license; the release SBOM records them per release
(`make sbom`), though its license detection reports a single identifier per
module and mislabels these two multi-license modules, so this table, read
off each module's LICENSE file, is the record to trust for the grant.

The SBOM records a license identifier per module and nothing else, and MIT
and BSD-3-Clause each require the notice or the license itself to
travel with redistributed bytes. So the texts ship too: `make licenses` copies
every license file each linked module ships out of the module cache into
`dist/toktop_<version>_licenses.txt`, one section per such file, and
`make release` publishes and checksums it like every other asset. Every file,
not only the first match: `modernc.org/sqlite` grants its own code in
`LICENSE`, the linked SQLite C code in `LICENSE-SQLITE`, and embedded code
such as musl in `LICENSE-3RD-PARTY.md`, and `modernc.org/memory` carries
Go-derived code in `LICENSE-GO` beside its own `LICENSE`; shipping only the
first would drop notices for code in the binary.
The list is read from the build tags the binaries carry, so a module only the
sqlite half links is covered, and a module whose directory holds no license
file fails the target instead of shipping a section that says nothing.

The project's own grant travels the same way. The repository `LICENSE` is
copied to `dist/toktop_<version>_LICENSE.txt` by `make license` and published
and checksummed beside the third-party texts, so a downloaded binary carries
the notice covering it rather than pointing at a repository the downloader may
never open.

## Go, direct for tests, linked through lipgloss

| Module | License | Why it is here |
| --- | --- | --- |
| github.com/muesli/termenv | MIT | Terminal capability detection. `internal/ui`'s tests read it to pin a color profile (`internal/ui/theme_test.go`, `internal/ui/perf_bench_test.go`); lipgloss also imports it, so the module is linked into the binary as lipgloss's dependency and its license ships in the licenses asset like every other linked module. Direct so those tests measure one pinned version rather than whatever lipgloss resolves. |

## Go, tooling only

`honnef.co/go/tools` is pinned by the `tool` directive and run with `go tool`, so
no analyzer lands in the binary.

## Fetched by a recipe

These are dependencies too: each is resolved through a registry while a target
runs, and a Makefile target that reaches for one without a row here is a package
this tree took a dependency on with no record of why. The pin lives in the named
Makefile variable, and `TestToolPinsAreExact` and `TestFetchedToolsAreDocumented`
hold both halves of it: the version and the reason.

| Makefile pin | Tool | License | Why it is here |
| --- | --- | --- | --- |
| `GOVULNCHECK` | `golang.org/x/vuln/cmd/govulncheck` | BSD-3-Clause | Reachable-call-graph advisory scan for the standard library and every module above. |
| `SBOM_TOOL` | `github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod` | Apache-2.0 | Writes the CycloneDX inventory a release ships, licenses included. |
| `BIOME_VERSION` | `@biomejs/biome` | MIT OR Apache-2.0 | Formats and lints the Worker, installed from `site/bun.lock` with `--frozen-lockfile` like wrangler, so the tree the gate runs is the tree the lockfile records. |
| `WRANGLER` | `wrangler` | MIT OR Apache-2.0 | Publishes and rolls back the Worker. The only thing here that talks to Cloudflare. |

## Actions run by a workflow

An action is a package too: it runs with the job's token and its network. Every
`uses:` in `.github/workflows/` is pinned to a 40-character commit id, and
`TestWorkflowActionsAreCommitPinned` is what holds that line. All seven are MIT.

- `actions/checkout` fetches the tree every job builds from.
- `actions/setup-go` resolves the Go version from go.mod and restores the module cache.
- `oven-sh/setup-bun` installs the pinned bun for the Worker lint.
- `actions/cache` restores bun's global cache in the site job, so `make site-lint`'s
  `--frozen-lockfile` biome install is not paid on every cold runner.
- `astral-sh/setup-uv` installs the uv the Python tool env is built with.
- `softprops/action-gh-release` uploads the release assets.
- `actions/attest-build-provenance` writes one SLSA provenance entry per published
  file into the transparency log, from the `attest` job in release.yml.

The two `go run` tools are pinned outside the module graph on purpose: their x/tools
requirement is newer than the shipped build's, so joining the module graph would drag
every released binary up with them.

## Python, scripts/ only

`scripts/screenshot.py` runs on a developer's machine and is never linked into
a release artifact. `make check-yaml` is here for the same reason: it lints
`.github/workflows/`, `.github/dependabot.yml` and `docs/openapi.yaml`, which
nothing else in the tree parses. The interpreter is pinned exactly in `.python-version` and
the Makefile passes it to `uv venv` as `--python`, so the pins below fix both
what is installed and what it is installed into. The pins are exact, and
every pin carries sha256 hashes (a registry swap of any wheel fails the
install). Per-platform wheels list every hash for the interpreter the pin
names, the universal wheel included where one exists, so a wheel with no
listed hash refuses to install instead of being taken unchecked. The
install runs with `--no-deps --require-hashes`, so the two files are the
entire closure: nothing is resolved out
of the index to satisfy a dependency the files do not name, and a tool that
grows one fails its first run rather than pulling an unpinned package. That
includes the analyzers' own requirements: yamllint used to run through `uvx`,
which pinned the linter and left pyyaml and pathspec to be resolved out of the
index on every run, so a linter's behavior could change under a gate that
nothing in the tree could reproduce.

Every pin, with the license its installed `.dist-info/METADATA` records, read
off the env `make scripts-env` builds rather than off the index.
`make scripts-check` runs `scripts/check_python_licenses.py` against that
env, so a row here that drifts from the installed metadata fails the gate:

| Pin | License | Why it is here |
| --- | --- | --- |
| pyte | LGPL-3.0 | Lays the captured ANSI out into a screen the renderer draws. |
| wcwidth | MIT | Display-column measurement, from the same table pyte lays out with. |
| pillow | MIT-CMU | Rasterizes the laid-out screen to a PNG. |
| black | MIT | Formats scripts/. |
| ruff | MIT | Lints scripts/. |
| ty | MIT | Type-checks scripts/. |
| yamllint | GPL-3.0-or-later | The one linter reading the workflow YAML. |
| click | BSD-3-Clause | black's argument parser. |
| packaging | Apache-2.0 OR BSD-2-Clause | black's version parsing. |
| pathspec | MPL-2.0 | The gitignore matcher black applies, and yamllint's. |
| platformdirs | MIT | Where black looks for a project config. |
| mypy-extensions | MIT | Black's compatibility helpers. |
| pytokens | MIT | Black's token set. |
| pyyaml | MIT | yamllint's parser. |

Three of those are copyleft: pyte (LGPL-3.0), yamllint (GPL-3.0-or-later) and
pathspec (MPL-2.0). All three reach the tree only through a developer running
a linter or rendering a capture, never through a released artifact:
`scripts/screenshot.py` is not linked into any binary or published file, and
neither is the linter. The licenses are recorded because the grant travels
with the code and a reader checking a supply chain asks before the install,
not after.

`yamllint` is GPL-3.0-or-later, not the LGPL-2.1 this table used to claim. The
installed metadata says so (`License-Expression: GPL-3.0-or-later`), and a
weaker identifier recorded against a copyleft dependency is the one kind of
error here a reader cannot catch by reading the file.

## JavaScript, site/ only

The Cloudflare Worker has no dependencies. `site/package.json` exists for
one reason: to pin wrangler, whose tree is dozens of packages, in
`site/bun.lock` with a sha512 integrity hash per package. The deploy
recipes install it with `bun install --frozen-lockfile` and run the local
bin (`bun run wrangler deploy`), because `bun x wrangler@<version>` resolves
its own tree in a temp project and would ignore the lockfile entirely: the
version pin alone recorded nothing about which transitive packages ran.
Biome needs no manifest: its package is a single native binary with no
dependencies, so its Makefile pin is the whole closure. Both pins live in
the Makefile (`make site-lint`, `make site-deploy`) and
`check-wrangler-doc` holds the manifest's version and the Makefile's
together. `site/wrangler.jsonc` names the compatibility date the Worker is
written against.

## Shell, the completion scripts only

`toktop completion <shell>` prints a script a user's shell sources, one per
shell, and no other shell code ships from this tree. `make check-shell` is the
only analyzer that reads them: each script is generated from the flag set,
handed to an analyzer, and the generated files stay under `dist/`. The bash
script goes to shellcheck; the zsh and fish scripts go to `zsh -n` and
`fish --no-execute`, which parse without executing. shellcheck has no mode for
either of the other two, and the shell that will source the file is the only
reader that knows the grammar, so a script that would not load fails the gate.

shellcheck, zsh and fish are system packages rather than fetched pins, so the
Makefile carries a floor (`SHELLCHECK_MIN`, `ZSH_MIN`, `FISH_MIN`) instead of an
exact version: CI's ubuntu runner and a contributor's package manager are
different distributions, and a script that clears the floor gains nothing from
being pinned to one release. CI installs zsh and fish rather than depending on
the runner image carrying them.

## System tools, recapture and deploy only

`magick` (ImageMagick 7) and `avifenc` (libavif) encode the site and README
captures in `make site-assets` and `make readme-assets`; `tmux` captures the
live frame the README screenshot recipe renders (`make screenshot` consumes
its `capture-pane -e -p` output; see CONTRIBUTING.md); `curl` polls the
Worker's `/health` endpoint in `make site-deploy` and `make site-rollback`.
None is fetched by a recipe or linked into a release: each is taken from the
operator's machine, and a machine without them still passes the merge gates.
They are recorded here so the tree's external surface is complete in one
place. The encoder builds that produced the committed captures are pinned by
record in `site/encoders.txt`: `make require-encoders` refuses a recapture
whose `magick -version` and `avifenc --version` first lines disagree with
that record, so a recapture cannot silently rewrite every committed capture
with a different encoder's bytes. `curl` is checked for presence (not a
version) before the deploy lock, because a missing `curl` would otherwise
report a good deploy as broken.

## Gates that keep this honest

- `go mod tidy -diff` in CI: the manifest matches the imports. Every build
  runs with `-mod=readonly`, so a module missing from go.sum or a manifest out
  of step with the source fails the build rather than resolving around it.
- `make govulncheck`, both sqlite tag halves: no reachable vulnerability in the
  standard library or the modules above.
- `make scripts-check`: the Python license rows above match each pin's
  installed `.dist-info/METADATA`, checked by
  `scripts/check_python_licenses.py` against the env `make scripts-env`
  builds.
- `make sbom` on every release: a CycloneDX inventory with per-module licenses
  ships next to the binaries.
- `make licenses` on every release: every license file a linked module ships
  (see `LICENSE_FILES` in the Makefile) is copied into the published
  licenses asset, and a linked module with none fails the target. A new
  grant file name needs a name on that list in the same change, or the
  module's grant for that code does not travel with the binary.
- `internal/repogate/deps_test.go`: a direct require that nothing imports, or
  that has no entry in this file, fails the test run. The same file requires an
  entry here for every `tool` directive and every pin in the requirements
  files, a version on every `go run`/`bunx`/`uvx`/`npx`/`pip install`
  invocation the Makefile or a workflow step fetches with, and an entry here
  for the tool that invocation names.
- `TestPythonPinsAreExactAndHashed`, same file: every pin in the two
  requirements files is `name==version`, so a range cannot arrive by editing
  one character of a pin, and every pin carries a sha256 hash line. The
  install runs with `--require-hashes`, so an unhashed pin fails there too;
  the test names it at review time.
- `TestPythonRuntimePinsAreUsed`, same file: every pin in
  `scripts/requirements.txt` is either imported by a file under `scripts/` or
  named in `pythonClosure` as a requirement of a pin that is. The install runs
  `--no-deps`, so a pin nothing reaches for is a package fetched from PyPI on
  every developer run and every `make scripts-check`. `pythonImportNames` holds
  the pins whose distribution name is not the module name a file writes
  (pillow is `PIL`), and both maps fail the test when they name a pin that is
  gone.
- `TestWorkflowActionsAreCommitPinned`, same file: every third-party `uses:`
  in `.github/workflows/` is a 40-character commit id. A tag or a branch is a
  name the publisher can move, and the action runs with the job's token and
  network, so a moved ref changes what CI executes with no review in the tree.

A release ships `checksums.txt`, the SBOM, and one SLSA provenance entry per
published file. The `attest` job in release.yml downloads what the release job
published and hands those exact bytes to `actions/attest-build-provenance`, so
`gh attestation verify` checks a downloaded binary against a transparency-log
entry rather than against a checksum file sitting on the same page as the
bytes. It runs as its own job because `id-token: write` mints an OIDC token for
every step it is granted to, and the job that builds the bytes runs `go run`
against the module proxy. `internal/selfupdate` still verifies `checksums.txt`
and does not read the attestation.
