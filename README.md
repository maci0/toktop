<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo-dark.svg">
    <img src="docs/logo-light.svg" alt="toktop" width="340">
  </picture>
</h1>

`btop` for AI: a terminal dashboard for LLM inference engines and the agents
hammering them.

<img src="docs/images/dashboard.avif" alt="toktop dashboard on a simulated fleet (toktop --demo)" width="900" height="528">

```
toktop --demo            # simulated fleet, zero setup
toktop                   # auto-discovers local engines (ports + processes)
toktop --agents          # also watch the coding agents on this machine
toktop ssh://user@box    # watch engines on another host
```

## Install

```
CGO_ENABLED=0 go install -trimpath -buildvcs=false -buildmode=pie -ldflags "-s -w -buildid= -bindnow" -tags "sqlite timetzdata" github.com/maci0/toktop/cmd/toktop@latest
```

On Windows the leading assignment is POSIX shell syntax and does not run in
`cmd.exe`; PowerShell spells the same command:

```
$env:CGO_ENABLED=0; go install -trimpath -buildvcs=false -buildmode=pie -ldflags "-s -w -buildid= -bindnow" -tags "sqlite timetzdata" github.com/maci0/toktop/cmd/toktop@latest
```

Building from source needs Go 1.27, the version `go.mod` pins. A
downloaded release binary needs nothing but the platform it was built for.

`-tags sqlite` matches the GitHub binaries and `make build`: crush and
opencode session databases cannot be read without it. `timetzdata` is the
other half of what those binaries carry: it embeds the IANA zone database,
so the header clock, the feed timestamps and the text report render
against the same zones a released binary does instead of falling back to
UTC on a host with no zone files. `CGO_ENABLED=0`
matches those artifacts too (pure-Go net resolver, no libc); a host with
gcc would otherwise produce a cgo-linked binary. The `-trimpath`,
`-buildvcs=false`, `-buildmode=pie` and `-ldflags` flags in the install
commands above are the rest of `make build`'s flags (`GO_BUILDFLAGS` and
`LDFLAGS` in the Makefile): without them `go install` ships a non-PIE binary
with debug info and a build ID. Or download a binary
for linux, macOS, and Windows (amd64 + arm64) from the
[releases](https://github.com/maci0/toktop/releases); each release publishes a
`checksums.tar.gz` to verify the download against, a provenance attestation
per file to verify it against GitHub's transparency log, the license text of
every module the binary links, and this project's own LICENSE, and
[docs/RECOVERY.md](docs/RECOVERY.md) spells the verification steps. An
installed binary updates itself in place:

```
toktop update --check    # report the latest release, change nothing
toktop update            # download it and replace the running binary
```


## AI coding agents

toktop also watches the coding agents running on this machine, not just
inference engines. It finds them by process, reads the token counts they
already write to their own session logs, and shows their throughput beside the
engines:

```
AGENTS  local, read from their own session logs
  claude   ▲ 1.1k tok/s   ▲2.4k ▼8.1k   ● live
  codex    ▲ 340 tok/s    ▲18k ▼40k     via 127.0.0.1:11434  ● live
```

`--agents` turns this on. It is off by default because it means scanning this
machine's processes and reading session files nobody pointed toktop at:
watching engines you configured does not imply consent to that. The watch
needs each process's working directory to attribute transcripts; Windows
does not expose that through a documented API, so `--agents` finds no
agents there.

With no engines attached, agents mode is the full dashboard: header rates,
throughput charts and the host strip, all driven from the session logs.
Prompt, output and (when the agent reports it) reasoning tokens are shown
per agent. An agent generating through an engine toktop is already measuring
still appears in the list, labelled `via <engine>`, but those tokens are not
added on top of the engine's own numbers.

Once asked for, nothing else has to be configured and the agent does not have
to cooperate: claude, codex, qwen, copilot, kimi, gemini, grok, agy, pi,
prime-agent, feynman, omp, cursor-agent, clanker, crush, opencode, dsh, and
microagent all keep records
carrying the provider's own counts (JSONL transcripts, except opencode and
crush which keep SQLite stores, and grok which records each turn in
`updates.jsonl`). Gemini CLI chats live under `~/.gemini/tmp`, Grok under
`~/.grok/sessions`, and Antigravity (`agy`) under `~/.gemini/antigravity-cli`.
An agy step that names no tokens contributes nothing. Its workspace comes
from `history.jsonl`, or from `cache/last_conversations.json` when the
history has no line for that conversation. cursor-agent transcripts live
under `~/.cursor/projects`, omp under `~/.omp/agent/sessions`, and dsh also
reads `~/.dsh-native/sessions`. pi, prime-agent, feynman, and omp count
`cacheRead` and `cacheWrite` with the prompt, and a session counts only for
the working directory its header records.
dsh's default log is concatenated zstd frames (`session.v<N>.jsonl.zstd`, or
`session.jsonl.zstd` for generation zero); uncompressed JSONL is read too.
`dsh web` writes every project's sessions from the harness directory, so
that process is read from both session stores rather than from the harness
directory alone. Grok records a turn's tokens when the turn ends, and the tok/s is that
turn's tokens over the time the model spent. microagent writes one session
log per run under `~/.microagent/sessions`, one record per response with that
response's counters, the directory it ran in, and how long the model spent on
it, which is the span its rate is taken over.
Agents that report nothing show no rate rather than a zero.

Two agents keep databases instead of transcripts, and both need the `sqlite`
build tag, which decides whether a driver is compiled in at all (released
binaries and `make build` carry it; `make build TAGS=` leaves it out).

opencode keeps its sessions in a shared database, so it is gated twice:
the tag links the driver, and `--opencode-db` decides whether a binary that has
it opens the operator's database. `--opencode-db` is on by default with
`--agents`; pass `--opencode-db=false` to leave the store alone. A build
without the driver reports nothing for opencode, and asking for it explicitly
says so on stderr rather than reporting a silent zero.
Some OpenCode 2 channels use a channel-specific database. Set `OPENCODE_DB` to
the path reported by `opencode debug paths db` to monitor that store; toktop
reads one OpenCode database per run.
Toktop attributes OpenCode sessions by the server process's working directory.
An external ACP client can request a session in a different directory; that
session is not attributed to the server unless a watched OpenCode process has
the session directory as its working directory. Start the server in the project
directory when that attribution is needed.
For OpenCode 2 events without timestamps, including older events given a zero
timestamp by migration, title and compaction usage is counted from the
per-session baseline taken when monitoring attaches.

crush keeps its database inside the project it is working on
(`.crush/crush.db`, at the project root it resolves), with
`sessions.completion_tokens` as output and `sessions.prompt_tokens` as
prompt. The store is already scoped to that project, so there is no second
gate: with the tag, it is read. The only JSONL crush writes is its log,
which carries no counters.

Reading is done by this repo's own `agentusage` package, which gauntlet also
imports, so both tools report the same numbers. Agents defined in
`~/.gauntlet/agents.json` are picked up here too; a malformed file is reported
at startup rather than silently shrinking the watch to the built-in agents.
The file and each agent entry must be JSON objects, not `null`; use `{}`
for an empty definitions file. Invalid files leave the loaded registry unchanged.
Set `GAUNTLET_HOME` to read that file from somewhere else; a value that is not
an absolute path is ignored and named at startup. Every other store is read
from the home directory, which has to be an absolute path: one that is not
places no store at all rather than one under the working directory, and a run
that read its definitions file from `GAUNTLET_HOME` says so at startup. Only
the `usage` block matters here (launch fields are ignored):

```json
{
  "myagent": {
    "usage": {
      "roots": ["~/.myagent/sessions"]
    }
  }
}
```

A `usage` key this build has no field for (`roots`, `suffix`, `suffixes`,
`cumulative`, `header_cwd`) is reported at startup and skipped, so a typo is
named rather than leaving the agent with nothing to read. The key is not an
error: the file is gauntlet's, and a newer gauntlet can add one.

`roots` are searched directories, `suffix` filters the files under them
(default `.jsonl`, the package's `agentusage.DefaultSuffix`), `suffixes` does
the same for an agent that writes more than one extension, `cumulative` marks
counters that already include everything before them, and `header_cwd` says
the working directory appears once in a session header rather than on every
record. A root may contain
`{dir}`, which stands for the agent process's working directory, for an agent
that keeps its transcripts inside the project it works in:

```json
{
  "myagent": {
    "usage": {
      "roots": ["{dir}/.myagent/sessions"]
    }
  }
}
```

A program that writes that file marshals `agentusage.Definitions`, a map of
agent name to `*Definition` whose `Usage` field is a `*Spec`, the spec shape
above, so what it writes is the file `LoadDefinitions` reads. An entry
carrying fields beside
`usage` survives a round trip, since the same file also describes how to
launch an agent: decoding one keeps those keys in `Definition.Extra` as the
raw JSON the file spelled them with, and writing the value again puts them
back.

### Using the Go package

```
go get github.com/maci0/toktop/agentusage
```

It needs Go 1.27, the version `go.mod` pins, and the `sqlite` build tag if you
want crush and opencode (`go build -tags sqlite`); without it the package still
compiles and `Supported` reports those two unreadable. Reading transcripts
works on every platform, but `Discover` and `Peers` need a process table to
read (procfs on Linux; `ps` plus `lsof` on macOS) and report nothing elsewhere,
so a program that runs on more than one platform should read an empty result as
"no local agents here". Import
`github.com/maci0/toktop/agentusage` to discover agent processes and read the
token counts they already write:

```go
package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/maci0/toktop/agentusage"
)

func main() {
	path := agentusage.DefinitionsPath()
	if err := agentusage.LoadDefinitions(path); err != nil {
		fmt.Println(err) // malformed or unreadable; a missing file is not an error
	}
	if !agentusage.EnableOpenCodeDB(true) {
		fmt.Println("opencode: build without -tags sqlite")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, p := range agentusage.Discover() {
		w := p.Watch(time.Now())
		if w.Err() != nil {
			continue
		}
		wg.Go(func() {
			var prev agentusage.Sample
			w.Run(ctx, agentusage.DefaultPollInterval, func(cur agentusage.Sample) {
				if d, ok := cur.Delta(prev); ok {
					fmt.Printf("%s pid %d: %d output, %d prompt\n", p.Tool, p.PID, d.Output, d.Input)
				}
				prev = cur
			})
		})
	}
	wg.Wait()
}
```

The example watches the discovered processes concurrently for ten seconds.
`Discover` returns one `Process` per agent CLI (pid, agent name, working
directory), in ascending pid order, and `Process.Watch` is the per-process
form of `Watch`.
Only usage written after attachment is reported; existing transcript counts
are skipped. Keep an agent generating during that window to see output.
There is nothing to release afterwards: a `Watcher` opens and closes each
transcript inside the poll that reads it, and `Run` is the only method that
loops, in the goroutine that called it, so a long-lived program keeps one
watcher per agent for the life of the process.

Two rules the example follows, because both are easy to get wrong and neither
is enforced by the types. `Watch` returns a nil `*Watcher` for an agent that
keeps nothing readable, and every method on that nil is safe to call, so the
test is `w.Err()` rather than the pointer: `Err` names the case, `Tool` and
`Dir` return empty strings, and the error is `ErrUnsupportedTool` under
`errors.Is`. And `Run` hands over a running total, not the interval's usage, so
each callback reports `cur.Delta(prev)` and keeps `cur` as the next baseline.
Printing the totals instead bills the same tokens once per poll. A delta that
reports no growth is still the baseline to carry forward: the agent was quiet,
or its transcript was rewritten under the watcher.

`RegisterSpec` teaches the package about an agent it was not compiled to know,
and `UnregisterSpec` takes it back, restoring the adapter it displaced. The
same goes for a definitions file: `LoadDefinitions` adds to the process-wide
registry and `ResetDefinitions` drops everything it added, leaving the
compiled-in ones. A test that loads a definitions file (or registers a fake
agent) needs that undo, since every later test in the same binary inherits it
otherwise; the package's own `ExampleRegisterSpec_fakeAgent` is that pattern
end to end, writing the transcript after the watcher attaches because records
already on disk belong to an earlier run. `errors.Is` matches `ErrEmptyTool`
and `ErrNoRoots` on a rejected spec, `ErrInvalidDefinitions` on a malformed
definitions file, and `ErrCollidingDefinitions` on two agent names in one file
that reduce to the same key; a file that exists but cannot be read
matches `ErrInvalidDefinitions` as well, with the `os` error joined so
`errors.Is` against `fs.ErrPermission` and `errors.As` against `*fs.PathError`
still reach it, and a missing one is not an error. `SpecFor` is the read side: it reports the transcript
location registered for an agent, roots as written, which is how a program
finds out which entries a definitions file registered and which it skipped
(the agents read by a compiled-in adapter are not reported, so a `usage` entry
naming one is skipped on load rather than registered). Use `RegisterSpec` to
read such an agent elsewhere. `UnknownUsageKeys` is the other half of that read
side: one "agent: key" entry per usage key the file named that this build has
no field for, which `UsageKeyNames` names the known set of. A misspelled `root`
leaves an agent with no usable root, and nothing else distinguishes it from an
agent that was never defined. A refused load leaves the previous answer in
place, since the file that named those keys is not the one in force; a path
with no file at it is not a refusal and clears it. A definition does replace a
compiled-in *definition*, pi, prime-agent, feynman and omp. `Supported` covers
every agent.
`Watch` returns a nil `*Watcher` when an agent keeps nothing readable, and
`Watcher.Err` reports that as `ErrUnsupportedTool`. A sample is the total
since the watcher attached, so a program reporting events takes the growth
between two of them from `Sample.Delta`.
`Rate` is output tokens per second between two samples; `InputRate` is the
same for billed prompt tokens, and `ThinkingRate` for the reasoning share.
Each has a method form taking the two samples in the order a caller holds
them, as `cur.RateFrom(prev)`, `cur.InputRateFrom(prev)` and
`cur.ThinkingRateFrom(prev)`, so the pair
cannot be swapped at the call site.
All three divide
by the time the model spent (`Sample.Span`) when the transcript recorded it,
and by the gap between the two readings when it did not, and all three report
whether a rate could be computed at all. None of them extrapolates from one
reading. `Watcher.SetNow` replaces the clock that stamps published
samples, so a program driving a simulated timeline gets samples stamped on
it, and the recency and rescan windows age on that clock rather than on wall
time. Transcript mtimes and `since` stay wall time, because that is the clock
the filesystem and the session stores record in; anchor the injected clock to
the instant the run started and the two agree. `Watcher.SetPacer` replaces
what paces the `Run` loop: `WallPacer` is the wall clock a run uses unless it
is told otherwise, and a `NewVirtualPacer` fires one pass per call instead, so
a test that replays a run reads the same transcripts per step however long
they took to grow. The ticker holds one tick, so a driver that fires again
before the loop has taken the last one loses a pass rather than queueing it. Both halves of a replayed run then come from the driver.
A caller supplying its own `Pacer` implements `New`, which hands back a
`Ticker`: the channel the loop selects on, and the `Stop` that releases
whatever paces it.

`Agents` lists every agent name the package knows (built in, defined, or
registered), and `Supported` says whether one of them can be read here. A
transcript store that cannot be walked is reported rather than read as empty,
on the process logger from `log/slog` unless `SetLogger` is handed the logger
the embedding program already writes to (nil restores the default). A program
that has to decide directory identity itself asks `SameDir` rather than
comparing bytes, since on macOS and Windows two spellings of one directory
differ byte for byte and still name one directory, and `DirKey` is that same
comparison as the key a map is built on. `HomeDir` is the directory every
built-in store is built from, and the empty string when it is not an absolute
path, which is the case the stores drop rather than follow the working
directory.

A
dashboard also needs to know when an agent's tokens are already being counted
by an engine it watches: `Peers` lists the TCP endpoints a process is
connected to, `ConnectedTo` answers that for one process, and
`MatchingEndpoints` maps many processes to the first of a set of endpoints each
holds a connection to, reading the kernel's connection tables once on Linux
and falling back to one query per process elsewhere. An empty
result from any of them means "cannot tell", which reads as "not connected".

## What it shows

- **Engines** - every engine found locally or via ssh, with model, version,
  KV-cache pressure, queue depth and throughput. Fingerprinted kinds:
  Ollama, llama.cpp/llamafile/ramalama, vLLM, SGLang, TRT-LLM/Triton,
  LM Studio, MLX (mlx-lm / LM Studio), KoboldCpp, LocalAI, TGI, LiteLLM,
  GPUStack, Lemonade, OmniRoute (auto-detected via its routing header;
  per-model context windows shown) - plus a generic OpenAI-compatible
  fallback so nothing is left out (text-generation-webui and TabbyAPI are
  discovered by process/port but identified as generic OpenAI).
- **Throughput charts** - aggregate decode + prompt tokens/sec as heat-colored
  area charts; engine-published tok/s gauges are trusted when present.
  Agents with no local engine (or whose engine is not monitored) add their
  own rates; tokens already counted by a watched engine are not added again.
- **Probes** (`p`, `--probe N`) - tiny streaming generations measuring real
  TTFT and decode speed per engine. `p` runs on demand; `--probe N` fires every
  N seconds but still holds each engine to one probe every 10s, so a 1s tick
  does not turn into a per-second generation on an endpoint that bills them.
  A generation the model declined, or that a host-side content filter cut, is
  refused rather than scored: it arrives as an ordinary 200 carrying the shape
  of a completion, and scored as one it would report a speed for text no model
  produced, sitting in the pane beside real measurements. The probe row then
  reads `failed engine refused: <reason>`.
- **Agent feed** - any harness can POST usage events:
  ```
  curl -X POST localhost:8420/v1/events \
    -H "Idempotency-Key: coder-turn-1042" -d \
    '{"agent":"coder","kind":"tool","prompt_tokens":4200,"output_tokens":310,"thinking_tokens":40,"note":"shell(git status)"}'
  ```
  The key names one turn, so a resend after a lost answer is counted once. A
  key built from the clock (`$(date +%s)`) is a different key on every
  attempt, which is a fresh operation to the feed: the retry counts again.
  `--agents` also fills this from local session logs. Per-agent rows show
  output, prompt and reasoning rates; an agent using a monitored engine is
  labelled `via` that engine so its tokens are not added twice.
- **System strip** - RAM/swap/load, CPU model, OS+kernel, GPU driver versions
  (incl. CUDA), NPU enumeration (Intel NPU, AMD XDNA NPU, Qualcomm Cloud
  AI100, Apple Neural Engine with chip generation), GPU temp/util/VRAM/
  power - on Apple Silicon including live wired-memory and
  utilization from IOAccelerator - and a second identity row for sensors.
- **Braille charts** - dot-matrix rendering with btop-style fading bloom;
  timescale compresses leftward (`t` toggles) with faint grid marks showing
  where each doubling begins.
- **Agents view** - `--agents` with no engines found opens on the agents
  themselves instead of the engines setup card, and `a` swaps the panel
  estate between engines and agents on a machine running both; the side not
  in focus keeps the header, the shared throughput chart and the host strip.
- **Hot reload** - on Unix, rebuild the binary while it runs and toktop
  re-execs into the fresh build (`--no-hot-reload` to disable). Windows
  cannot replace a running image: the dashboard exits and asks you to
  start it again.

## Agent feed API

The ingest server runs by default on `127.0.0.1:8420` (`--ingest ADDR` to
move it, `--no-ingest` to turn it off) and speaks plain HTTP/JSON:

| endpoint | purpose |
|---|---|
| `POST /v1/events` | record events; body is one JSON object or a stream of them (NDJSON is the usual form: one per line) |
| `GET`, `HEAD` `/healthz` | liveness probe, answers `ok`; `503` with `Retry-After: 1` naming the in-flight count while every event slot is held. A `HEAD` carries the `GET`'s headers and no body, `Content-Length` included, so a probe reads the same answer either way |

A field sent as `null` is the same as one left out, so a sender assembling a
payload from optional values can send the key either way.
[`docs/openapi.yaml`](docs/openapi.yaml) is the same contract in OpenAPI 3.1,
for a generated client; a test drives the server and fails when a path, a
method or an answer the handlers give is missing from it.

Event fields are all optional; anything omitted gets the default:

| field | type | default | notes |
|---|---|---|---|
| `id` | string | - | caller-chosen key, at most 128 characters; an id past the cap, or one that is nothing but whitespace or control characters, is a `400` naming the field rather than a truncated key, because the id is what the feed deduplicates on and two keys clamped onto one stored id would drop the second event as a duplicate. A repeat of a key recorded within the last 15 minutes is ignored, as long as the feed has taken fewer than 7200 ids in that window: the ledger holds 15 minutes' worth of events at 8 a second, and a fleet pushing faster than that retires the oldest first, so a sender retrying a very old request under a new key is not deduplicated. Sent as `null` or as an empty string, `id` reads as one left out, the rule every other field here follows; when omitted (or blank), a request `Idempotency-Key` header is used: the first eight bytes of its SHA-256 hash, encoded as 16 hexadecimal characters, followed by the 1-based line index (`<hash>:1`, `<hash>:2`, and so on). The handler hashes the received key NFC-normalized, without truncation or whitespace collapsing; hash collisions remain possible |
| `ts` | RFC 3339 string | arrival instant | offset required (`2026-01-02T03:04:05Z`), the separator and offset letters in either case; whitespace around the stamp is ignored, an empty or whitespace-only string takes the arrival instant like an absent one, a leap second (`23:59:60`) is taken as the following second, and anything else unparseable is a `400` naming the field; stamps more than two minutes from arrival in either direction are clamped to the arrival instant |
| `agent` | string | `anonymous` | capped at 64 characters; a name mixing Latin letters with Cyrillic or Greek letters collapses to `anonymous`, so a homoglyph spelling cannot impersonate a real agent |
| `model` | string | - | capped at 128 characters |
| `kind` | string | `turn` | known kinds: `turn`, `tool`, `error`, `note`, matched the same way whatever case they are written in; a custom kind passes through ASCII-lowercased, capped at 24 characters. The fold is ASCII on purpose, so a non-ASCII letter keeps the case the sender wrote (`CAFÉ` is stored as `cafÉ`) and `İ` does not become a kind the sender never wrote |
| `prompt_tokens` / `output_tokens` / `thinking_tokens` | integer | `0` | negative values and values above 2^40 clamp to `0`; a whole JSON number such as `100.0` counts; a count outside the 64-bit integer range is a `400` naming the field instead of a clamp; thinking is the reasoning share of output when the agent says so |
| `via_engine` | string | - | monitored engine already counting this output; aggregates skip the event; capped at 128 characters |
| `span_ms` | integer | `0` | how long the model spent on this event's tokens, in milliseconds. It is the rate denominator, so it beats the gap between events. Negative values and values above 86400000 clamp to `0`, which leaves the gap between events in charge; a whole JSON number such as `2000.0` counts, and a value that is not a number is a `400` naming the field |
| `note` | string | - | free-form, capped at 512 characters; a note that is nothing but a directory is reduced to its last two components, counting the home directory as its first component rather than as `~`, so client and project names above the checkout never reach the feed. A note that is free text keeps the `~` a `$HOME` path is folded to, and is left whole |

Every length cap above counts grapheme clusters, the unit the feed displays
in, not the code points a JSON schema's `maxLength` counts: an id of 129 flags
is past the cap, and 129 bytes of a two-byte rune is not. The caps are not one
rule. `id` is the only field where a value past the cap is a `400`, because it
is the key the feed deduplicates on; every other string field and every token
count past its bound is clamped to it, so a sender that goes over is accepted
and the stored value is the bounded one.

One POST answers `202` with `{"accepted":N,"stored":M}` once every event in
the stream is decoded, where `accepted` is what the wire carried and
`stored` is what the retained feed took. A replayed event (an id already
recorded within the last 15 minutes, and still among the 7200 ids the ledger
holds) decodes fine and stores nothing, so the
two counts differ
on a retry after a lost 202. So does an event stamped behind the whole
retained window: the feed holds the newest 512 events, and one older than all
of them would be dropped before any consumer read it. A sender whose clock
runs behind sees the gap on the same count, and the clamp to the arrival
instant keeps the event in the window rather than refused by it. The same pair is on the POST's log line.

Neither count is a durability receipt. The feed is the running process's
memory, not a store: `stored` means the event was taken for display by the
run that answered, and it is gone when that run exits, is re-exec'd by
`toktop update`, or crashes. An event has to outlive the dashboard it was
posted to, the sender keeps its own copy. See [docs/RECOVERY.md](docs/RECOVERY.md)
for the rest of what toktop holds and what a lost run costs.

Other statuses: `400` for an empty body (`empty body: expected one JSON
object or an NDJSON stream`), a body whose root is an array, string, number,
`true`, `false` or `null` (which names the kind it got), malformed JSON (which
names the body offset it failed at, or `bad json: truncated` when the body
ended early), one field sent twice in one object under any spelling that
binds it (`bad json: duplicate field "agent": send each field once`, naming
the field in its documented spelling and no value, because the later value
would otherwise replace the earlier one silently and a retry that reorders
the pair would store a different event under the same `id`; a repeated
unknown field stays ignored, since nothing reads it), a bad `ts`, a token count outside the
64-bit range, or an `id` that cannot be stored whole, `408` when a stream
stalls mid-body (the body names which bound broke: no bytes for a minute, or
the 10 minute lifetime), `413` past the 1 MiB body cap, and `431` past the
16 KiB header budget. A `431`, and a `400` for a request line the Go runtime
cannot parse, are its own answers rather than this endpoint's: both close the
connection, and their bodies are the runtime's `431 Request Header Fields Too
Large` and `400 Bad Request` rather than a reason naming a field.

A failure partway through a stream keeps every event before the failing line,
and the body says so and says how to recover: `...; 12 earlier events in this
stream were recorded` (or `...; 12 earlier events in this stream were
received, 12 recorded` when a replayed id decoded but the feed did not take
it). The last sentence is the one to act on. Without an `Idempotency-Key` on
the request it reads `resend the remaining events to continue`, which is safe
because the lines that failed carry whatever ids the sender wrote. With one it
reads `resend the whole request with the same Idempotency-Key`, because a
derived id is that key plus the line's 1-based position: a resumed POST
numbers its first line 1 again, lands on ids the feed already holds, and loses
the rest of the stream silently. A single earlier event is named in the
singular.

`503` with `Retry-After: 1` means 64 bodies were already decoding, which is a pile-up
and not a fault: wait the named second and resend the same request, under the
same `Idempotency-Key` if it had one. The reason line names the same second the
header carries (`at most 64 event streams are decoded at once; retry in 1s`), so
a sender reading the body rather than the headers waits what it was told rather
than inventing a delay. A POST carrying an
`Origin` header (browser-driven; scripts and agents never send one) is
refused with `403`, so a web page cannot forge rows into a running
dashboard. When the endpoint is bound to loopback (the default), a request
whose `Host` names anything but the loopback interface, `localhost`, or a
name under `.localhost` is refused with `403` before routing, which also
closes DNS rebinding: a rebound page is same-origin with the endpoint, so
the browser sends no `Origin` at all. An endpoint bound off loopback with
`--ingest` applies no such rule, because its peers reach it under whatever
name they use for the machine. Wrong methods on these paths answer `405` with
`Allow` and a body naming the path and the methods it takes. The one
pathless exception is an asterisk-form `OPTIONS *`, which the Go runtime
answers itself with a bare `200` carrying no `Allow`, `Cache-Control` or
`X-Request-Id`. A handler panic
answers `500` with `internal error` and nothing else, so a sender sees that
there was a fault and no detail of it; the ERROR line on the server names the
panic.
Unknown paths answer `404` naming the two endpoints and the methods each one
takes, as `not found; endpoints: /v1/events (POST); /healthz (GET, HEAD)`, so
a POST to `/events` is not a generic not-found page and a client can split the
list on `; ` and read each path's methods off its own parentheses. Error bodies are
short plain-text reasons
that name the field or expected shape, and a malformed line in a stream also
names the body offset it failed at; unknown fields are ignored, so
harnesses can include their own. The request `Content-Type` header is not
checked: the body is always read as JSON/NDJSON, so plain `curl -d` works
unmodified.
Every POST is logged to stderr as one structured line (`req`, `method`,
`path`, `status`, `accepted`, `stored`, `duration`, `remote`; failures add
`error`). A POST carrying an `Idempotency-Key` adds `event_key`, the hashed
prefix its derived event ids start with, so a request can be matched against
the rows it minted.
Wrong-method and unknown-path requests log the same way, so a harness
posting to `/events` is not silent, and their `error` field carries the reason
the caller was answered with rather than a label for the class of it: the line
names the endpoints the server does serve and the methods each takes, so an
operator reading it can tell a misspelled path from a wrong method without
asking the sender. A healthy `GET /healthz` is not logged. It
answers `503` with `Retry-After: 1` and a one-line reason naming the second
(`degraded: 64/64 event streams in flight; events are being refused; retry in 1s`) while all 64 event
slots are held, because the endpoint is refusing every POST then and `ok` would
describe a service that accepts nothing. Crossing into that state logs one
WARN line and crossing back logs one INFO line, each naming `req`, `method`,
`path`, `status`, `remote` and `duration` beside `in_flight` and `slot_cap`,
with no counts to report, since no body was decoded; the crossings are logged
rather than the state, so a probe on its usual interval stays free. On a box
whose senders have all stopped posting that pair of lines is the only report
the saturation gets. A refused POST audits `in_flight` and
`slot_cap` beside the reason, so a run of them says how close the cap is, not
just that it was hit. Event
bodies are not logged. A handler panic is one ERROR
line with `req` and a single-line `stack`. An accept failure that ends the
endpoint writes one ERROR line naming the bound address and the reason.
Responses carry `Cache-Control: no-store`, set ahead of routing so it rides
every answer a handler gives: an acknowledgement, a `503` naming a full decode
table and a `404` listing the endpoints are all facts about one request, and a
cache holding one of them answers the next sender with this run's state rather
than with its own. The two refusals the Go runtime makes before a handler runs
are the exception there too, since they never reach that chain.
The same chain sets `X-Content-Type-Options: nosniff`, `X-Frame-Options:
DENY`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none';
base-uri 'none'; form-action 'none'`, `Cross-Origin-Resource-Policy:
same-origin` and `Referrer-Policy: no-referrer` on the same answers.
Responses carry `X-Request-Id`, echoed from the request when the sender set
one and minted from a per-server counter when it did not, so every answer a
handler gives is
correlatable to its
audit line either way and a request sequence replayed against a fresh server
mints the same ids twice. The two refusals the Go runtime makes before a
handler runs are the exception, and they carry no id to correlate: a header
block past the 16 KiB budget answers `431`, and a request line it cannot parse
answers `400` with the runtime's own reason, both closing the connection. An
echoed id is single-lined and cut to 64 characters,
so an id longer than that comes back truncated rather than as it was sent, and
a home directory inside it is folded to `~` the way every event field's is, so
what comes back is a correlation handle rather than a copy of the header. The
id is a correlation id only: the `req` on the log
line is the same value, and neither it nor the sender's own key is read as an
event id.

Streams are recorded one event at a time: if a later event fails, the events
before it stay recorded and the error states how many. NDJSON, one object per
line, is the usual way to send a stream, but the decoder is looser than that:
between two objects any JSON whitespace will do, and no separator is required,
so `{...} {...}` and `{...}{...}` are two-event bodies exactly like two lines.
Only a non-whitespace, non-object byte where a separator could go is refused
(a comma between objects is such a byte), and it is refused after the events
before it were recorded. Retrying a stream (or a
successful POST whose 202 was lost) is safe when each event carries a stable
`id`, or when the POST carries `Idempotency-Key` (filled in for events that
omit `id`). Without either, replaying the kept lines would duplicate them.
Such a replay answers `202` with `stored` below `accepted` and logs the
same pair, so a sender can tell the two apart.

Recovery after a mid-stream failure depends on how the events were keyed, and
the error says which one to use. Resume the stream (send the remaining lines)
when the events carry their own `id` or the POST had no `Idempotency-Key`.
Replay the whole request under the same `Idempotency-Key` when its events
omit `id`: a derived id is the key plus the line's position, so a resumed
POST numbers its first line 1 again and the feed would drop it as a
duplicate of an event it never sent.

An `Idempotency-Key` (and an event `id`) names one logical operation and
nothing else: mint it per operation, and namespace it per sender. Two POSTs
under the same key derive the same ids, so the second one's events decode
and store nothing: they show up only as `stored` below `accepted` on that
POST and on its log line, and the agent's token totals silently miss them.
The ids a run has recorded live in that run's memory, so the deduplication
window is a restart: a replay reaching a toktop that has since restarted, or
been re-exec'd by `toktop update`, is stored and counted again. A key is not
a session, a turn counter, or a fixed string, and the server
cannot tell a retry from a second sender that picked the same one.

### Engine health lines

An engine is only shown on the dashboard for the frame it fails on, so the
audit log is the record that outlives the frame. Each engine crosses three
boundaries and each crossing writes one line, however many polls passed in
between: a run of failing polls is a line when the engine goes down and a line
when it returns, not one per second.

| line | level | fields |
|---|---|---|
| `toktop: engine not answering` | WARN | `engine`, `addr`, `reason`, `down_for` |
| `toktop: engine answering again` | INFO | `engine`, `addr`, `down_reason`, `down_for` |
| `toktop: engine poll slow` | WARN | `engine`, `addr`, `duration`, `slow_for` |
| `toktop: engine poll back to normal` | INFO | `engine`, `addr`, `slow_for` |
| `toktop: engine metrics scrape failing` | WARN | `engine`, `addr`, `reason`, `scrape_failed_for` |
| `toktop: engine metrics scrape recovered` | INFO | `engine`, `addr`, `down_reason`, `scrape_failed_for` |

The failure is `reason` on the line that reports it and `down_reason` on the
line that reports the outage ending, so filtering on `reason` returns what is
failing now and not the engines that already came back. `duration` on the slow
line is the poll that tripped the threshold, which no frame carries. A poll
that stops answering clears the slow latch, since the outage is the louder
signal and the next answer is measured fresh.

The scrape pair is a third boundary, and it catches the failure the dashboard
cannot show: an engine that answers its model listing while refusing or timing
out on the Prometheus `/metrics` scrape still polls successfully, so the frame
draws it healthy with every throughput number zero and nothing on it says the
counters never arrived. The reason rides on the poll result rather than as a
poll error, because the engine is answering and reporting it as down would be
an outage the operator cannot reproduce. A poll that stops answering clears
both the slow and the scrape latch, since the outage is the louder signal and
the next answer is measured fresh.

Probes (`--probe`, or `p`) latch the same way and keep the same split:
`probe failed` is WARN and carries `reason`, and `probe answering again` is
INFO, carries `down_for`, and carries the measurement that answered
(`duration`, `ttft_ms`, `tok_per_s`, `tokens`) rather than the failure. A
probe that keeps answering writes nothing above the floor; `probe ok` is a
DEBUG line carrying the same measurements, so a throughput regression is
attributable to a model id without a line per probe tick at the default floor.
The sample itself lives on the dashboard's probe pane and in `--once --json`.

## Zero vendor libraries

Host vitals and engine stats come from procfs/sysfs/sysctl, vendor CLIs it shells out to
(`nvidia-smi`, `rocm-smi`, `xpu-smi`, `system_profiler`, `ioreg` - each the
vendor's documented interface with no in-process alternative) or plain HTTP
from the engines themselves. SSH transport is an embedded pure-Go client, so
remote monitoring needs no ssh binary either. No NVML, no Level Zero, no
cgo: single static binary, trivially cross-compiled.

Linux reads `/proc` + `/sys`; macOS uses sysctls and `system_profiler`;
Windows uses `GlobalMemoryStatusEx`, `RtlGetVersion` and one CIM query for
process command lines.

## Engines: how discovery works

1. Running **processes** matching well-known names (`ollama`, `llama-server`,
   `vllm`, `sglang`, `koboldcpp`, `lm studio`, `lemonade-server`, ...) give
   candidate URLs, honouring `--port` flags.
2. A scan of well-known ports follows (11434, 30000, 8000, 13305, 8001,
   8080, 8081, 1234, 5001, 5000, 4000, 1337, 4891, 7860, 8790, 20128, 80,
   3000).
3. Each candidate is fingerprinted by its HTTP surface; anything unrecognized
   that still speaks OpenAI is shown as such.

Attach anything explicitly:

```
toktop --add http://10.0.0.5:8000        # repeatable
toktop ssh://user@host                   # remote engines + host vitals (no password in the URL)
```

SSH mode is built in (pure Go, no ssh binary needed) and the remote only
needs a POSIX shell - no agent is installed. Discovery reads the remote
procfs where there is one: listening sockets from `/proc/net/tcp(+6)`
(with an active port probe as the fallback, and the only path on a remote
with no `/proc`, such as macOS). The probe dials each candidate port over
the ssh connection itself (direct-tcpip to the peer's loopback), so it
needs no shell tooling on the remote at all — no `nc(1)`, no bash
`/dev/tcp` — which is what a minimal host (Alpine without netcat,
containers, hardened macOS) and a Windows OpenSSH remote have in common.
Plus, on Linux, engine processes with their `--port` flags, so engines on
custom ports are found just like locally there. Engine traffic rides
ssh direct-tcpip channels on that same connection. Each remote engine port is
reached through a loopback listener bound to `127.0.0.1` with an ephemeral
port, so local clients attach the same way they would to a local engine;
those listeners are reachable by any process on this host. Host vitals
stream the same way: load, memory, uptime, CPU model, OS, kernel and GPU
rows (`nvidia-smi`, or `rocm-smi` on AMD boxes).

Auth tries, in order: `--ssh-key PATH`, keys from `~/.ssh/config`
(`HostName`, `User`, `Port`, `IdentityFile` are honored), your default
keys, ssh-agent, and finally a password prompt when stdin is a terminal
(or set `TOKTOP_SSH_PASSWORD` for headless runs). `ssh://user:pass@host`
is rejected: the password would sit in argv, and is not how auth is
configured. A path, query, or fragment on the URL is rejected rather than
ignored. Three values in `~/.ssh/config` are read differently from ssh and
say so in the audit log: `Include` is not followed, so a Host block in an
included file is not applied; `IdentityFile none` turns the default
`~/.ssh` keys off (ssh-agent is still tried); and a relative
`IdentityFile` is resolved against the working directory, not the config's
own directory. A home directory that is not an absolute path names no config
and no default key rather than placing either under the working directory. Host
keys use trust-on-first-use, stored at
`$XDG_CONFIG_HOME/toktop/known_hosts` when that is an absolute path, and
otherwise at `toktop/known_hosts` under the platform's user config directory
(`~/.config` on Linux, `~/Library/Application Support` on macOS,
`%AppData%` on Windows);
a changed key is refused loudly. Every write keeps a copy of the store at
`known_hosts.bak` beside it, and a store that a write failed to put back is
read back from that copy rather than re-pinned from scratch. The copy only
stands in where a write left its marks behind (a staging file, or the
displaced copy `replaceFile` leaves on Windows), so deleting the store to
un-pin a host whose key you have checked re-pins it on the next connect
instead of silently handing the old key back. `SSH_AUTH_SOCK` selects the
agent; on Windows the OpenSSH named pipe is used when that variable is unset.

## Keys

| key | action |
|---|---|
| `q` / `ctrl+c` | quit |
| `esc` | close help / go back to engines / quit (whichever is live) |
| `space` | pause / resume streaming |
| `p` | probe every engine with a real generation |
| `t` | toggle compressed timescale + grid |
| `a` | focus engines or agents (whichever gets the panel estate) |
| `?` / `h` | toggle help |
| `↑` / `↓` / `←` / `→` (also `ctrl+p` / `ctrl+n`) | scroll the help reference when it is taller than the pane (`home` / `end` jump to its ends); with help open, `q` closes help instead of quitting |

## Accessibility

toktop is usable without a mouse, without color vision, and with assistive
technology:

- **Keyboard only** - every action has a key (table above); nothing requires
  pointing or clicking, and `?` always shows the full key map.
- **The window names itself** - the terminal title reads `toktop`, and takes a
  `(demo)`, `(keys)`, `(agents)`, `(paused)`, `(feed down)` or
  `(numbers stopped)` segment when the frame is one of those; the plain
  report alone adds `(probing)` while a probe run is in flight, because
  plain mode has no probing badge to answer a `p` press. A
  screen reader announces that title when focus moves onto the window, and it
  is the only part of the frame read without being pointed at: the alternate
  screen repaints in place, so a reader arriving at the window otherwise lands
  on a wall of braille under whatever the shell last named the terminal. The
  `(keys)` segment is the one that names a full-screen replacement: the `?`
  reference covers the whole frame, so on the alternate screen opening it looks
  exactly like the dashboard repainting. Without that segment a reader met
  nothing but the bare heading `KEYS`, with no indication of which program they
  had arrived in or of when the dashboard came back.
- **Pause holds the frame** - `space` stops the streaming data and the
  header clock, so a still frame can be read at leisure with a screen reader
  or magnifier. A probe that lands while paused still updates the probe
  results, which is the one thing that moves under the pause.
- **Status never rides on color alone** - down engines show `✗` plus their
  error text, probes show `✓`/`✗`, gauges print their percentage, and the
  engine count is spelled out numerically in the header.
- **Non-visual output** - `--once` (or `toktop snapshot`) prints one snapshot
  instead of running the full-screen UI. On a terminal that snapshot is a
  frame; when stdout is not a terminal it is JSON, and `-o text` keeps the
  frame. Pair the frame with `TOKTOP_COLUMNS` / `TOKTOP_LINES` for a fixed
  size. `--plain` replaces the drawn frame with a linear text report:
  no braille chart glyphs (which screen readers announce as endless
  dot-pattern noise or skip entirely), no box-drawing borders, no
  multi-column panels, just the data in reading order. On its own it stays
  live and keeps every key, so the running dashboard is readable without
  giving up the running dashboard; with `--once` it prints that report once
  and exits. Under `TERM=dumb` — the terminal that cannot paint the drawn
  frame — a text run takes the linear report on its own; `--plain=false`
  opts back out, and JSON still replaces the report. The frame below is
  the simulated fleet (`--demo --once --plain`), shown as output, not as
  a measured host:

  ```
  $ toktop --demo --once --plain
  [demo seed 42] toktop v0.30.0

  5/5 engines up · out 2.4k tok/s · in 9.8k tok/s · session 1s

  THROUGHPUT
  peak 2.4k tok/s out, 9.8k tok/s in, over the last 1s

  ENGINES
  up   ollama (ollama)
         llama3.1:8b-instruct-q4_K_M
         out 114 tok/s · in 416 tok/s · kv cache 14% · running 2 · waiting 3 · ttft 104ms
  up   vllm-a100 (vllm)
         Qwen/Qwen2.5-32B-Instruct-AWQ
         out 636 tok/s · in 2.6k tok/s · kv cache 22% · running 4 · waiting 5 · ttft 155ms
  up   sglang-h200 (sglang)
         deepseek-ai/DeepSeek-R1-Distill-Llama-70B-FP8
         out 835 tok/s · in 3.5k tok/s · kv cache 22% · running 5 · waiting 0 · ttft 147ms
  up   trt-llm (trt-llm)
         meta-llama/Llama-3.3-70B-Instruct-engine
         out 663 tok/s · in 2.7k tok/s · kv cache 12% · running 2 · waiting 2 · ttft 94ms
  up   mlx-studio (mlx)
         mlx-community/Qwen2.5-Coder-14B-4bit
         out 145 tok/s · in 574 tok/s · kv cache 3% · running 2 · waiting 5 · ttft 151ms

  SYSTEM
  memory 51% (198G/384G) · swap 14% · load 1.62 1.38 1.13
  gpu nv0 A100-SXM4-80GB 64° high 64% util vram 40G/80G 297W
  gpu nv1 H200-SXM-141GB 64° high 64% util vram 102G/141G 297W
  gpu amd0 MI210 70° high 38% util vram 37G/64G 201W
  Simulated EPYC 9754 (demo)
  temp package 59°
  temp nvme0 41°

  PROBES
  none yet: quit, re-run with --probe N

  AGENT FEED
  no agent activity yet: POST events to http://127.0.0.1:8420/v1/events
  ```

- **The chart is named, not just drawn** - the braille plots are the one
  thing on the frame no assistive technology reads, so each panel title
  carries the peak its plot is scaled against, and `--once --plain` states
  both peaks and the window they were measured over. A key reference taller
  than the pane scrolls with the arrow keys instead of clipping its tail.
- **Tested contrast** - unit tests hold the palette to WCAG 2.2 AA: text
  colors at >= 4.5:1 on the background, and chart marks at >= 3:1 even at
  the deepest point of the age fade (`internal/ui/theme_test.go`).
- **No color** - `NO_COLOR` strips styling as usual; layout and text carry
  the same information without it. A reading over a threshold also says so
  without it: a temperature at or above 80° is prefixed `!!` in the strip and
  spelled `critical` in the plain report, where a screen reader meets the
  whole dashboard. Below the critical step, `!` and `high`. The gauge meters
  keep their bar and their percentage and are left alone.

## Flags

```
toktop update     subcommand: install the latest release (--check to only
                  report it, --repo owner/name for a fork). With --check,
                  stdout is the release URL and nothing else, or nothing at
                  all when the release names no GitHub release page, which
                  stderr then says
toktop help       same as --help (-h); `toktop help update` and `toktop help
                  completion` print their own screens, `toktop help version`
                  the top-level usage again
toktop version    same as --version (-v), which `toktop help`, `toktop version`
                  and `toktop update` all accept
toktop completion <bash|zsh|fish>
                  print a shell completion script on stdout, so installing
                  is one redirect (see Shell completion below)
toktop schema     CLI Spec 0.3 document, one JSON object, no config needed.
                  `toktop schema snapshot` limits `commands` to that command
toktop snapshot   one snapshot and exit (same as --once)
toktop dashboard  full-screen UI (also the run with no subcommand). Needs a
                  terminal; without one it exits 4
--output, -o FORMAT
                  auto, text, or json (default auto). auto is text on a
                  terminal and JSON otherwise. An explicit value wins,
                  including text when piping. Accepted before the subcommand.
                  --json is the same choice as --output json
--demo            simulated fleet, zero setup
--add URL         attach an openai-compatible http(s) endpoint (repeatable,
                  once per endpoint; host required; no userinfo, query or
                  fragment, since the URL is echoed to the log and the
                  reports; use --bearer / $TOKTOP_BEARER)
ssh://user@host   positional; monitor remote hosts (repeatable;
                  ssh://[user@]host[:port] only, no password in the URL;
                  the host and user may not carry a bidi control,
                  zero-width or other format character, tag character
                  or variation selector, and a target that does is
                  refused at startup)
--ssh-key PATH    private key for ssh targets (overrides ~/.ssh/config;
                  ~ is expanded; an empty value aborts at startup, and a
                  missing file aborts only with a non-demo ssh:// target)
--bearer TOKEN    bearer token sent to --add endpoints only; OmniRoute API
                  keys etc. (env: OMNIROUTE_API_KEY, then TOKTOP_BEARER;
                  an explicit --bearer, even empty, wins)
--agents          watch AI coding agents on this machine (session logs)
--opencode-db     with --agents: read opencode's SQLite session database
                  (default on; needs a build with the sqlite tag; pass
                  --opencode-db=false to skip it)
--probe N         auto-probe every N seconds (0=off, max 86400; each engine
                  is probed at most every 10s; with --demo, every N
                  simulated seconds, so the run still replays)
--interval D      poll interval (Go duration such as 1s or 500ms; default 1s;
                  min 50ms, max 1h; nonzero values require a unit)
--ingest ADDR     agent event listen address, host:port
                  (default 127.0.0.1:8420; empty is rejected)
--no-ingest       disable the event endpoint (`--ingest` is then ignored)
--once            render one snapshot and exit (use when piping or redirecting;
                  JSON when stdout is not a terminal, -o text keeps the frame)
--plain           linear text report instead of the dashboard frame
                  (screen-reader friendly; on under TERM=dumb, and
                  --plain=false turns it off); with --once it prints one
                  report and exits, without it the report stays live and
                  keeps the keys. JSON output replaces it
--json            with --once or snapshot: print the snapshot as one JSON
                  object on stdout instead of a frame, for scripts (same as
                  --output json; --plain has no effect alongside it;
                  TOKTOP_COLUMNS / TOKTOP_LINES have no effect with either)
--frames N        with --once: snapshots to accumulate before rendering
                  (max 180, the chart history length; with --plain and
                  --json only the wait before rendering changes)
--seed N          demo RNG seed; the demo frame shows the seed it ran
                  with, and the same seed replays the run
--origin TIME     with --demo: pin the instant the simulated timeline
                  starts at (RFC3339 or Unix seconds), so a seed and an
                  origin replay a run byte for byte; without it the timeline
                  starts at the wall clock, and the JSON report carries that
                  start instant as `demo_origin`
--no-hot-reload   disable restart-on-rebuild while running
--no-color        strip terminal styling (same as NO_COLOR=1)
--version         print version and exit
--help, -h        show usage, examples and environment fallbacks
```

Password auth for ssh targets: interactive prompt, or `TOKTOP_SSH_PASSWORD`.

Flags come before the positional `ssh://` targets; a flag written after one is
a usage error that says so. Results (the rendered frame, the JSON report, the
version, the release URL) go to stdout and progress, warnings and errors to
stderr, so `toktop -o text --once >frame.txt` and `toktop version` stay
pipeable. A pipe with no `-o` gets JSON from `--once` and from `snapshot`.
The full-screen UI needs a terminal.
Exit codes: `0`
success, `1` runtime failure, `2` usage error, `4` the full-screen UI was
started without a terminal (`tty_required`), `130` interrupted (`--once`,
`toktop update`, and the live dashboard when SIGINT or SIGTERM stops it; the
dashboard's own `q` and Ctrl+C are a clean `0`). In JSON mode the last line
on stderr is `{"error":{"kind","message","hint"}}`.

## Scripting

`toktop --once --json` (or `toktop snapshot`, which prints JSON on its own
when stdout is not a terminal) prints the last snapshot as one JSON object:
the aggregate throughput, every engine with its rates, queue depths and models,
the agent feed and per-agent rates, the probe samples and the host vitals.
It is the machine-readable counterpart of `--once --plain`, for a script that
wants the numbers rather than a report. `-o text` keeps the frame when the
pipe would otherwise get JSON. `toktop schema` describes the commands without
reading a config.

```sh
toktop --demo --once --json | jq -r '.engines[] | select(.ok) | .label'
```

The chart histories are not in it: they are the frame's own buffer, sized by
how long the process ran, so a consumer wanting a series should sample
`--once --json` at a steady `--interval` instead.

`schema` is the report's own revision and `version` is the toktop that wrote
it. Pin to `schema`: it moves when a published field is removed, renamed, or
changes meaning or unit, and it does not move when the report merely gains
one, so a consumer reading named fields keeps working across an addition.

An agent event carries `span_ms`, how long the model spent on its tokens, under
the same name and unit `POST /v1/events` takes. It is the denominator of
`agent_rates[].tok_per_s` when every event in the window reports one, so a
consumer can check the rate against the token counts beside it; an event that
reports none omits the field, and the rate falls back to the gap between
events. `system.drivers` holds the host's accelerator driver versions, the ones
the dashboard strip and `--plain` also print.

A demo run reproduces from its seed and its origin, the two inputs a replay
needs. With both, two runs render the same bytes:

```sh
toktop --demo --seed 7 --origin 2026-01-01T00:00:00Z --once --json --frames 5 \
  >run-a.json
toktop --demo --seed 7 --origin 2026-01-01T00:00:00Z --once --json --frames 5 \
  >run-b.json
cmp run-a.json run-b.json
```

Without `--origin` the timeline starts at the wall clock, so the values repeat
and the timestamps do not; the JSON report then carries the instant the run
actually started at as `demo_origin`, so the captured report still replays itself
with `--seed` and `--origin` read from its own fields. A one-shot (`--once` or
`snapshot`) run that names `--seed` without `--origin` is refused instead: a seed
alone never pins the stamps, so such a report could not be reproduced, and the
flags are named together before anything renders. The interactive dashboard
keeps its wall-clock start — it renders a live header, not bytes to diff.

`--probe` keeps that promise under `--demo`: the auto-probe cadence is
simulated too, so how many probe waves ran and the instant each is stamped
follow the run rather than how long the process took.

## Shell completion

`toktop completion <bash|zsh|fish>` prints a completion script on stdout and
nothing else, so installing it is one redirect:

```sh
toktop completion bash > /etc/bash_completion.d/toktop     # or ~/.local/share/bash-completion/completions/toktop
toktop completion zsh  > "${fpath[1]}/_toktop"             # a directory on your $fpath
toktop completion fish > ~/.config/fish/completions/toktop.fish
```

Those paths are the directories the shells read on a POSIX system. On Windows
the same three scripts run under whatever bash, zsh or fish you installed
(Git Bash, WSL, MSYS2), but none of the example paths exists there: redirect
to the directory that shell's completion setup reads.

The script is generated from the flags this build actually defines, so a new
flag is completed the day it lands and the completion never goes stale. It
completes the subcommands and their own flags (`toktop update --<TAB>` offers
that subcommand's own, `--check` and `--repo`, not the top-level flags),
completes the shell names after `toktop completion`, offers a file list only
where a flag takes a path (`--ssh-key`), and answers nothing at all in the
position after a flag that takes a value, so a duration being typed is never
completed into a subcommand name.

## Environment variables

| variable | what it does |
|---|---|
| `OMNIROUTE_API_KEY` | bearer token fallback for `--bearer` (checked first unless `--bearer` is passed). Surrounding whitespace and a leading BOM are trimmed, and a value that is empty or blank only (a BOM alone counts) is skipped rather than used as a token |
| `TOKTOP_BEARER` | bearer token fallback for `--bearer` (checked after `OMNIROUTE_API_KEY`). Same trimming and skip-a-blank-value rule |
| `TOKTOP_SSH_PASSWORD` | ssh password for headless runs; otherwise an interactive prompt. A trailing newline (from `$(cat file)`) is stripped, everything else is sent as typed. Set but empty is named rather than passed over: a headless run fails saying so, and a terminal run says it is prompting instead |
| `TOKTOP_COLUMNS` / `TOKTOP_LINES` | fixed frame size for `--once` output (screenshots, capture); must be 41-1024 / 21-512, and a set-but-invalid value aborts with exit code 2. One in force is reported on the startup line as `columns=` / `lines=`, so a capture is reproducible from the log. `--once --plain` renders no sized frame, so both are named as unused and never validated |
| `TOKTOP_LOG_LEVEL` | audit log floor for every subsystem that writes one (ingest, engine collector, host vitals, ssh, `--add` attach, agent watch): `debug`, `info` (default), `warn` (or `warning`), or `error`, case-insensitive; `warn` and `error` records always pass, so a store backup that could not be written is reported even at an `error` floor; a set-but-invalid value aborts with exit code 2 |
| `TOKTOP_SCREENSHOT_FONT` | used only by `scripts/screenshot.py` (path to a regular-weight `.ttf`); the `toktop` binary ignores it, and only the renderer reports a path it cannot open. Surrounding whitespace is trimmed, the rule the other variables follow, so `export TOKTOP_SCREENSHOT_FONT=$(cat font.path)` works |
| `GITHUB_TOKEN` / `GH_TOKEN` | optional; authenticates `toktop update`'s GitHub API calls past the anonymous rate limit. `GITHUB_TOKEN` wins; `GH_TOKEN` (the name `gh` reads) is the fallback, so an export made for `gh` authenticates. Surrounding whitespace (including a trailing newline from `$(cat file)`) and a leading BOM are stripped, so a BOM-only value falls through to the fallback; a line break anywhere else is refused by name, since it cannot be sent as a header, and a set-but-blank value is named before the request (as ignored when the other variable supplies the token), since the rate-limit error otherwise advises setting a variable that is already set |
| `GAUNTLET_HOME` | directory holding `agents.json` (default `~/.gauntlet`); a relative value is ignored and named at startup, matching the XDG rows, and so is an absolute one with no `agents.json` under it |
| `XDG_DATA_HOME` | with `--opencode-db` (on by default with `--agents`): directory under which `opencode/opencode.db` is read (default `~/.local/share` on Linux/macOS, `%LOCALAPPDATA%` on Windows); a relative value resolves from each watched agent's working directory and is named at startup |
| `OPENCODE_DB` | with `--opencode-db`: OpenCode's database path (default `opencode.db` under the data directory); relative paths are resolved under its data directory, `:memory:` cannot be read by toktop, and a set-but-empty or blank value reads as the default |
| `XDG_CONFIG_HOME` | directory for the ssh trust-on-first-use host-key store (`toktop/known_hosts`; default is the platform user config directory, `~/.config` on Linux, `~/Library/Application Support` on macOS, `%AppData%` on Windows); a relative value is ignored rather than placing the store under the working directory, and is named at startup with a non-demo `ssh://` target; a run on Linux with one fails at connect |
| `KIMI_CODE_HOME` | with `--agents`: directory under which kimi's `sessions` are read (default `~/.kimi-code`); a relative value is ignored and named at startup, and so is an absolute one with no `sessions` directory under it |
| `SSH_AUTH_SOCK` | ssh-agent socket for `ssh://` targets; on Windows the OpenSSH named pipe is used when unset. Surrounding whitespace and a trailing newline (from `$(...)`) are stripped, the rule the other secret variables follow, since a socket named with one does not exist and the run would fall back to keys and then to a password prompt |
| `USER` / `USERNAME` | login name for an `ssh://` target with no user, in that order; the account database is the fallback. A set value that is not a usable login name (whitespace, a control character, or a leading `-`) is ignored and named at startup when a target without a user would otherwise fall through to the account name |
| `LOCALAPPDATA` / `APPDATA` | on Windows with `--opencode-db` and no `XDG_DATA_HOME`: data directory under which `opencode/opencode.db` is read (`LOCALAPPDATA` first, then `APPDATA`, then `~/.local/share`); a relative value is ignored and named at startup |
| `NO_COLOR` | strips terminal styling when set to a non-empty value (honored by the terminal renderer, as usual) |
| `HTTP_PROXY` / `HTTPS_PROXY` (and `NO_PROXY`) | environment proxy for `toktop update`'s GitHub fetches only (https to `github.com`, `api.github.com`, `*.githubusercontent.com`); engine polls go direct, so a LAN or cleartext `--add` endpoint (bearer included) is never handed to a proxy the environment names |
| `TERM` | `dumb` selects the linear `--plain` text report for a text run (the drawn frame cannot paint there); `--plain=false` opts out and JSON still replaces the report |
| `LC_ALL` / `LANG` / `LC_NUMERIC` / `LC_COLLATE` / `LC_TIME` | display locale for number formatting (decimal separator, percent placement, count digits), agent-name ordering, and clock stamps; `LC_NUMERIC` wins for numbers, `LC_COLLATE` for ordering and `LC_TIME` for clock digits, then `LC_ALL`, then `LANG`; an unparsable value falls back to the root locale rather than failing |

An explicit `--bearer`, even empty, wins over its env fallbacks; otherwise
the environment is used. Prefer an env var over `--bearer` for tokens:
command-line arguments are visible in process listings to every user on
the host, and passing `--bearer` prints a reminder of that. The token
travels only to endpoints named with `--add`; engines found by port scanning
receive no credentials, so a hostile listener on a probed port cannot
collect your gateway key. `--add` URLs must be `http://` or `https://` with
a host and must not embed userinfo (`user:pass@`); the same endpoint may not
be named twice, because two polls of it read as twice the tokens. An endpoint
that needs the key is attached as `toktop --add http://127.0.0.1:20128` with
the token in the environment. `--ingest` must be `host:port` (an empty address
would bind every interface on an ephemeral port and is rejected). A bind that
is not loopback is not rejected, because a relay on another host is a
legitimate setup, but it is named at startup: the endpoint authenticates
nothing, so every reachable peer can post events. Unknown `TOKTOP_*` variables
are reported at startup, so a typo fails loudly instead of doing nothing
(`TOKTOP_SCREENSHOT_FONT` is recognized so a developer export is not reported
as a typo). A name outside that prefix is reported the same way when it is
within two edits of one this build reads, naming the variable it was meant to
be: `GAUNTLET_HOM` is a definitions file in a directory nobody reads, and
`OMNIROUTE_API_KY` is a gateway queried with no token, both with nothing in
the output until now. The names checked are the table's non-`TOKTOP_*` operator exports
(GAUNTLET_HOME, KIMI_CODE_HOME, XDG_DATA_HOME, OPENCODE_DB, XDG_CONFIG_HOME,
GITHUB_TOKEN, GH_TOKEN, SSH_AUTH_SOCK, OMNIROUTE_API_KEY, LOCALAPPDATA), plus the `TOKTOP_*` ones; a name closer to two of them
than to either alone is left alone rather than guessed at. `$TOKTOP_BEARER` / `$OMNIROUTE_API_KEY` without `--add` (or set to a
blank value, which is named as ignored where another source supplies the
token and as sending no token at all where none does),
`$TOKTOP_SSH_PASSWORD` without an `ssh://` target, and `$TOKTOP_LOG_LEVEL` with
`--demo --no-ingest` (and no `--agents`) are named as unused, matching the flag
warnings. Startup also names an unusable `GAUNTLET_HOME` or `KIMI_CODE_HOME`
under `--agents`, explains a relative `XDG_DATA_HOME` while reading OpenCode's
database, names a relative `XDG_CONFIG_HOME` with an `ssh://` target outside
`--demo`, names an unusable `USER`/`USERNAME` for a target without a user, and
names a relative Windows `LOCALAPPDATA`/`APPDATA` while reading OpenCode's
database. Out-of-range flag values (`--interval 0`, `--interval`
below 50ms or above 1h, negative `--probe`, `--probe` above 86400, `--frames`
below 1 or above 180 with `--once`, an empty `--repo`, a malformed or duplicated
`--add` or `--ingest`, an `ssh://` URL with a password, a path other than the
root `/`, a query, or a fragment) abort with exit code 2 instead of being
silently adjusted; so do out-of-range `TOKTOP_COLUMNS` / `TOKTOP_LINES` when
`--once` renders, and a set-but-invalid `TOKTOP_LOG_LEVEL`. A bare
`--interval 1` is rejected because it has no unit; use `1s` or `500ms`. A
`--add` endpoint reached over plain `http://` on a host that is not this
machine is named at startup: the bearer token would cross the network in
cleartext. Startup prints one line of the knobs that apply (`interval`,
`ingest`, mode flags, `add=<URL>` per `--add` endpoint, and `columns` / `lines`
for a `TOKTOP_COLUMNS` / `TOKTOP_LINES` frame override in force); bearer
tokens appear only as
`bearer=set`, or
`bearer=refused` when the token carries a line break and is therefore turned
down, leaving the `--add` endpoints queried unauthenticated. An `--add` URL
reaching the line is one `validateAddURL` already cleared of userinfo, query
and fragment, so the startup record names the engine a run measures without
being able to carry a credential of its own.

## Build & test

```
make help                          # every task, one line each
make prereqs                       # check go, a C compiler, bun, uv, shellcheck, zsh, fish against the pins
make build                         # host binary; stamped with VERSION, `dev` unless set
make demo                          # build, then run the simulated fleet
make test                          # all tests, -race -shuffle=on
make test RACE=0                   # full suite, no race detector
make pr                            # every PR merge gate except the OS matrix
make test-pkg PKG=./internal/ui    # one package while iterating
make test-pkg PKG=./internal/core RUN=TestSanitizeTextPreservesUTF8
make test-pkg PKG=./agentusage     # both halves of the sqlite tag gate
make test-pkg PKG=./internal/ui RACE=0   # faster loop, no race detector
make cover PKG=./internal/ui RACE=0      # one package's coverage (omit PKG for ./...)
make bench PKG=./internal/ui BENCH=BenchmarkStaticFrame   # benchmarks, shipped mode (no -race)
make install                    # install into PREFIX/bin (default ~/.local/bin, or %USERPROFILE%\.local\bin on windows)
make uninstall                  # remove it again
```

`make install` builds first, so the installed binary carries whatever
`VERSION` says: `dev` unless it is set, which is what `--version` then reports
and what `toktop update` replaces on the first run. A build that answers with a
real version is `make install VERSION=x.y.z`.

`PREFIX` is derived from the environment rather than named outright: `$HOME` on
POSIX, `$USERPROFILE` on Windows (which leaves `HOME` unset), and `$HOME` first
where both are set, so a Git Bash or MSYS2 shell keeps the path it had. With
neither set — `make` under `sudo`, a systemd unit, a CI container — `PREFIX` is
empty and both recipes refuse rather than creating `/.local/bin` as root; pass
`PREFIX=<dir>` to install somewhere else.

Cross-compiles (no cgo anywhere); `make test-dist` is the same flags the
release uses (`-trimpath -buildvcs=false -mod=readonly -buildmode=pie`, plus
`-s -w -buildid= -bindnow` in `-ldflags`, so the ELF binaries carry full
RELRO):

```
make test-dist VERSION=x.y.z    # every release platform into dist/
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for prerequisites, the edit-test loop,
and what CI runs, [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the
package map, the tier rule every import follows, and where new code goes,
[docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) for the
attack surface, what toktop trusts, and the mitigations already in place,
[docs/RECOVERY.md](docs/RECOVERY.md) for the state toktop keeps on disk and
how to get it back,
[docs/DEPENDENCIES.md](docs/DEPENDENCIES.md) for every external package and
the reason it is here, and [docs/PRIVACY.md](docs/PRIVACY.md) for what it
reads, sends and stores.

Releases: push a tag `v*` and GitHub Actions attaches binaries for
linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 and
windows/arm64, plus a CycloneDX SBOM of every dependency (`make sbom`), the
license text of every module the binary links and this project's own LICENSE
(`make licenses`, `make license`), and a buildinfo manifest naming the commit,
toolchain, and flags behind those bytes.
Versions are 0.x: the CLI, the ingest `/v1/events` body, and the
`agentusage` Go API may change without a major bump. Consumer-facing notes
live in [CHANGELOG.md](CHANGELOG.md). CI
runs `govulncheck` on every push to `main` and on every pull request;
Dependabot keeps go modules, workflow
actions, and `scripts/` pip pins current.
