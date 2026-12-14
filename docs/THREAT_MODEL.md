# toktop threat model

Living document for the security owner: the whole attack surface on one screen,
with file references so each claim can be re-verified against code. Individual
vulnerabilities and their fixes belong to sec-review; this file records where
they live and what already stands in their way.

- **Last reviewed:** 2026-12-11, against this commit. This pass records the
  18 commits since the bench-probe cleanup (`cb73904`, `198feec`, `c9ca5d9`,
  `ff6dae6`, `141553e`, `764f95a`, `5724801`, `a0f2459`, `764f5be`, `ffffa71`,
  `691c3f9`, `90c75e4`, `6bdfcaa`, `cb3cc84`, `85251e6`, `5e11b45`, `a4ba41b`,
  `cc859cc`) and corrects the living cells they moved, including the stale
  lock-registry names the eviction pass (`a4ba41b`) left behind in B8, risk 6
  and M52. No risk changed rank, no entry point, boundary or credential path
  moved, `SECURITY.md` needed no correction (its claims rechecked below).
  The two per-path in-process registries are now reference-counted and evict
  an entry when its last user lets go, so a caller minting a fresh path per
  operation (and every test tempdir) no longer grows the table for the life
  of the process (`a4ba41b`; `acquireInProcess` over `inProcessLocks` in
  internal/lockfile/lockfile.go, `acquireStoreMutex` over `storeMuTable` in
  internal/remote/knownhosts.go; `TestInProcessTableEvictsIdlePaths` in
  internal/lockfile/evict_test.go, `TestStoreTableEvictsIdlePaths` in
  internal/remote/storeevict_test.go; M52, B3/B4, B8, risk 6), and the
  three unbounded ssh-side file reads are capped (`cc859cc`):
  `loadSigner` refuses a private key past `maxPrivateKeyBytes` 1 MiB
  (internal/remote/auth.go), every pin-store read goes through
  `readBoundedStore` under `maxKnownHostsBytes` 4 MiB and refuses an
  over-cap store rather than reading it as holding no pins
  (internal/remote/knownhosts.go; `TestReadKnownHostsRefusesOverCapStore`
  in internal/remote/knownhosts_copy_fallback_test.go), and the ssh config
  read is capped at `maxSSHConfigBytes` 4 MiB in `configReader` with the
  refusal spelled in `lookupSSHConfig` (internal/remote/target.go) -- a
  padded key, store or config is no longer read whole into memory on every
  connect and reconnect (M12, M17, M32). Background-loop panics are now
  recovered and audited on four more loops (`ff6dae6`; `Watcher.Run` in
  internal/agentwatch/agentwatch.go, `Source.Run` in internal/demo/demo.go,
  `Stats.poll` in internal/remote/stats.go, `Watch` in
  internal/selfreload/selfreload.go, each re-panicking
  `http.ErrAbortHandler`; tests internal/agentwatch/runpanic_test.go,
  internal/remote/pollpanic_test.go, internal/selfreload/watchpanic_test.go;
  M60), and a `Client` with no connection now fails `openSession` as
  `net.ErrClosed` instead of dereferencing a nil ssh client on its
  goroutine (`openSession` in internal/remote/session.go, `ff6dae6`;
  same test). Every CI/release job now carries a `timeout-minutes` bound
  and every checkout `persist-credentials: false` under a top-level
  `permissions:` block, pinned by `TestWorkflowJobsAreBounded` in
  internal/repogate/workflow_hardening_gate_test.go (`141553e`; M20), and
  the release `attest` job refuses an empty asset download before it
  attests nothing (`.github/workflows/release.yml`, the `attest` job;
  M18, M20). The remote scripts `toktop` sends over ssh are gated as
  POSIX sh (`shellcheck -s sh` and `sh -n` in
  `TestRemoteScriptsArePOSIXShell`, internal/remote/remoteshell_test.go,
  `cb73904`; M16), the lockfile put-back flushes its restored name through
  `core.SyncDir` like the claim it answers (`198feec`; `putBack` in
  internal/lockfile/unlink.go; M52, M59), and the RECOVERY.md backup example
  now copies the backup and displaced copies to a directory outside the
  home directory (`198feec`; docs/RECOVERY.md; M12, response readiness). A bare embedding
  or rerank family id (`bge`, `e5`, `gte`, or the first separator-delimited
  token headed by one) is refused from probing as surely as a dashed
  spelling (`764f5be`; `skipProbeModel` in internal/probe/model.go, fuzzed
  in internal/probe/model_fuzz_test.go; M10, M34), and a chart window whose
  span would wrap a `time.Duration` is refused rather than drawn wrapped
  (`a0f2459`; `windowStart` in internal/ui/ui.go, pinned by
  internal/ui/windowstart_test.go; B7). Unicode line and paragraph
  separators fold to a space in `SanitizeText` and the JSON report composes
  identity and display names to NFC through `jsonText` (`ffffa71`;
  internal/core/sanitize.go, `jsonText` in internal/ui/json.go; M2), and
  the AMD parsers require an exact `cardN` key (`691c3f9`; `amdCardIndex`
  in internal/gpu/gpu_linux.go, the digit check in `ParseRocmSMI` in
  internal/gpu/parse.go; M9, M50). The site spec now declares its HTTP-date
  headers as `http-date` (`6bdfcaa`; docs/openapi-site.yaml, pinned in
  site/worker.test.js; M54, entry point 13), the three JSON stream readers
  share one BOM skip (`cb3cc84`; `core.SkipUTF8BOM` in internal/core/bom.go
  over provider poll, provider discovery and the ingest POST; M2, M8), the
  help overlay ignores a held `?`/`h` repeat and the site stop-blink button
  keeps focus by toggling `aria-pressed` instead of disabling itself
  (`5724801`; `updateHelpKey` in internal/ui/ui.go, site/worker.js; M54),
  and the preview/lint pass (`c9ca5d9`) and the changelog-only pass
  (`764f95a`) moved no boundary. The earlier same-day pass note below is
  superseded by this one; its history -- the 28 commits since the
  `bc8a6b5` refresh (`83ecf71`, `3b374bf`, `2ab86aa`,
  `17426bd`, `9c074b6`, `6eb1f00`, `2624e5d`, `87d4f06`, `aadbf30`, `42684e7`,
  `2790227`, `2865104`, `e2f34ae`, `99ee760`, `85de1e7`, `ed73436`, `2575f7b`,
  `916b932`, `0a2da94`, `b27a14d`, `a4ecb9a`, `a95003f`, `d7eacbc`, `e9475d4`,
  `d531025`, `d69ded2`, `705b3eb`, `cbda94a`), the bench-probe repair and
  dead-helper deletion, the pin-store settle on the update path, the
  ASCII-only trims, the NFC pin and home folds, the fuzzed trust gates,
  the grapheme-cap, sqlite-eviction, gateway-auth, firmware-marking and
  stat-range fixes, and that pass's `SECURITY.md` recheck -- is kept in
  the superseded note below, corrected only where the commits above moved
  the same cells; the decomposed-home sentence that pass left hanging
  across the seam finishes here (`e2f34ae`; `RedactUserHome`/
  `RedactAnyUserHome` in internal/core/redact.go composing to NFC
  unconditionally; M35, M49), as does its bench repair: `85251e6` deleted
  the always-skipping probe fixture again after it reappeared, and this
  pass deleted its sub-benchmark twin (`141553e` committed it permanently;
  it made every `make bench` over `internal/ui` refuse and failed the
  empty-parent bench-gate test with its own skip line), so
  `make bench PKG=./internal/ui` passes again with the planted probes
  still covering the refusal (M20). Two unfuzzed trust gates are fuzzed
  (`2790227`; `FuzzTrustedReleaseURL` in
  internal/selfupdate/trustedurl_fuzz_test.go over `TrustedReleaseURL`,
  `FuzzParseRetryAfter` in internal/probe/retryafter_fuzz_test.go over the
  `Retry-After` parser; M10, M18, B5). Ingest field caps stop counting at
  the cap instead of counting a megabyte line to learn it is over one
  (`0a2da94`; `overClusterCap` in internal/ingest/event.go, walking at most
  cap+1 clusters; `TestOverClusterCap` in internal/ingest/clustercap_test.go;
  M5). The sqlite handle eviction drops the least-recently-read store, not
  the first opened (`2865104`; the claim touch in `openStore`,
  agentusage/sqlite.go; `TestOpenStoreEvictionDropsLeastRecentlyRead` in
  agentusage/sqlite_store_test.go; M24). Same-clock expiry gates compare
  elapsed time, not wall readings (`85de1e7`; `Sub` in `forgetAgedAgentSkews`,
  internal/collector/agents.go, and the probe-landing check in
  internal/ui/ui.go; M3, M39). AMD firmware product names mark ill-formed
  bytes instead of dropping them (`e2f34ae`, `a4ecb9a`;
  `strings.ToValidUTF8` in `scanAmdSysfs`, internal/gpu/gpu_linux.go; M50),
  and `/proc` stat fields that fail to parse contribute zero while an
  out-of-range value still saturates (`b27a14d`; `procStatCPUAndRSS` in
  internal/procs/procs_linux.go through `parse`; M50). The bench-mode and
  alloc-budget gates close their quoted-spelling and retag holes
  (`99ee760`; `check-benchmark-modes` and `ALLOC_BUDGET_TESTS` in the
  Makefile), the history gates refuse a silent skip on an unreadable log
  and `ci.yml` times its long steps (`42684e7`; `owedToChangelog` in
  internal/repogate/changelog_test.go and twins in json_report_test.go and
  openapi_test.go, the timing wrappers in .github/workflows/ci.yml), and
  the deploy/install paths name `perl` before the lock (`ed73436`;
  `check-site-tools` and `make install` in the Makefile; M20, M59). A
  malformed locale value now falls through to the next variable instead of
  pinning the category to the root (`2624e5d`; `displayTagFromEnvLookup` in
  internal/core/locale.go; `C`/`POSIX` still pin; M19). A failed site
  deploy's marker clear is flushed in both failure arms (`705b3eb`;
  `rm -rf $(SITE_DEPLOYED) && sync_path $(SITE_STATE)` in Makefile
  `site-deploy`, pinned by `make check-durable-markers` counting two
  flushed clears in internal/repogate/durable_markers_test.go; M59, M20),
  and `make verify-restore` unpacks a pin-store backup into a scratch dir
  and parses every copy a restore reads, restoring nothing (`705b3eb`;
  Makefile, docs/RECOVERY.md, pinned by
  internal/repogate/verify_restore_gate_test.go; response readiness), and
  the RECOVERY.md backup example now copies the backup and displaced copies
  to a directory outside `$HOME` and the store's credential domain instead
  of `~/backups/` (`198feec`; docs/RECOVERY.md), so following the runbook
  cannot leave the only surviving pins inside the directory a same-user
  attacker or a home-directory restore already controls (M12, response
  readiness).
  Throttled answers spell their `Retry-After` wait in the error text
  (`d69ded2`; `StatusError` in internal/bearer/body.go, the GitHub
  rate-limit answer in internal/selfupdate/release.go; M8, M18), and the
  documented ingest answer now names the runtime's asterisk-form
  `OPTIONS *` bare 200 (`d7eacbc`; docs/openapi.yaml, pinned by
  internal/ingest/openapi_runtime400_test.go; B1). `SECURITY.md` was
  rechecked against this tree and holds as written: no disclosure contact
  and no supported-version matrix are published (SECURITY.md lines 3-4),
  `toktop update` still fetches the latest GitHub release of `maci0/toktop`
  by default (`DefaultRepo` in internal/selfupdate/release.go), `--repo`
  still redirects only within a validated `owner/name`
  (`ValidateRepo`), the downloaded asset must still match the checksums
  file in that same release with no signature independent of the release
  pipeline, and the release workflow still publishes a SLSA provenance
  entry per file into a transparency log (`.github/workflows/release.yml`,
  the `attest` job, `actions/attest-build-provenance`) which
  `internal/selfupdate` still does not read (M18).
  The earlier same-day pass note below is superseded by this one.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  commits since the `4564407` refresh (`8464806`, `209a1e5`, `21c3759`,
  `c97231a`, `c82ba83`, `65f9a80`, `e44f1ad`, `ba9c8ae`, `2f622cc`, `43dc290`,
  `fbfca10`, `228320f`, `3985949`, `8a4ce81`, `1add742`) and the four commits
  since that refresh (`cad0dfa`, `d90f54d`, `2521f20`, `7e7d1c3`), and
  corrects the living cells they moved; `SECURITY.md` needed no correction
  (its no-contact, no-support-matrix, latest-release, checksum-only-updater
  and `attest` claims still hold against `internal/selfupdate` and
  `.github/workflows/release.yml`, M18), and the tree was repaired so it
  builds and benches again (below). The Makefile now flushes what it renames
  (`cad0dfa`; `sync_path`/`SYNC_PATH_FN` in the Makefile, the twin of
  `core.SyncDir`: the site markers `.toktop-site/site.deployed/` and
  `.toktop-site/site.rolled-back/` are flushed on create, clear and move and
  `make install` flushes the staged and installed binary, each before the
  recipe reports the step done, with `make check-durable-markers` in `make
  check` and as a Linux-only CI step refusing a recipe that drops a flush;
  M59, M20, docs/RECOVERY.md), so a crash can no longer lose the new marker
  entry and leave the previous record beside a deploy or rollback the run
  already reported. Ingest audit durations ride the server clock
  (`d90f54d`; `s.instant()` in internal/ingest/middleware.go `wrap`,
  internal/ingest/post.go `handlePost` and internal/ingest/health.go
  `handleHealth`, each `s.instant().Sub(start)`; the write and body deadlines
  stay wall-clock), so a demo-mode harness POST replays with its timeline
  duration instead of process wall time; pinned by the audit-duration cases
  in internal/ingest/server_test.go (M4, M25, M39). The two core splits
  behind untrusted text are fuzzed (`2521f20`; `FuzzSplitASCIIWS` in
  internal/core/asciisplit_fuzz_test.go over the ps/`/proc` scans and
  `FuzzTailClusters` in internal/core/tail_fuzz_test.go over the remote
  stderr tail, nil/negative caps and ill-formed bytes included; M17, M50).
  `lockfile.With` now serializes same-process callers per path before the
  file lock (`7e7d1c3`; `acquireInProcess` over `inProcessLocks` in
  internal/lockfile/lockfile.go, reference-counted and evicting idle entries
  since `a4ba41b`), because the file lock's stale break cannot
  tell a live peer goroutine from debris when both name this pid; the
  release and the stale break are rename-claims (`removeIfStillLockedTo` and
  `removeIfStale` in internal/lockfile/unlink.go, taking whichever inode the
  name points at in one rename and putting a mismatched claim back only
  while the name is still free, pinned by `FuzzLockTokenRead` in
  internal/lockfile/lock_fuzz_test.go), so the token check and the removal
  are one directory operation rather than a read followed by a remove
  (M52). The same commit trims the frame overrides the ASCII way
  (`core.TrimASCIIWS(os.Getenv(name))` in `frameEnv`,
  cmd/toktop/validate.go, where `strings.TrimSpace` also stripped a
  Unicode-space padding the Atoi-and-bound oracle does not, silently
  accepting an em-space-padded width as set; M19). `bearer.CorrelationID`
  is exported again with a package-private forwarder (`7e7d1c3`;
  `correlationID` in internal/bearer/bearer.go delegating to the exported
  `CorrelationID`, read by `StatusError` in internal/bearer/body.go over
  `resp.Request`; the selfupdate non-200 paths spell `RequestID(req)`,
  internal/selfupdate/release.go, so no production file outside bearer
  names `CorrelationID` -- the allowlist row in
  internal/repogate/deps_test.go says so; M8, M25). Demo's `cloneDrivers`
  helper was deleted again as dead code (`a95003f`; `maps.Clone` over
  `sys.Drivers` in `cloneSnapshot`, internal/demo/demo.go, is the only
  clone left; the `cad0dfa` restoration this note recorded is superseded);
  no cap,
  eviction or key set moved. The tree did not bench when this pass began:
  the always-skipping probe benchmark committed at `d067d91`
  (`BenchmarkZZGateProbeSkip` in internal/ui/zzgateprobe_bench_test.go)
  lived permanently in `internal/ui`, so every `make bench` over that
  package -- and the repogate pass-probe that plants an empty-parent
  benchmark beside it -- refused on its `--- SKIP: Benchmark` line; the
  fixture is deleted, the planted probes in
  internal/repogate/benchmark_modes_gate_test.go (`TestBenchGateRefusesAlwaysSkippingBenchmark`,
  `TestBenchGateRefusesSubBenchmarkSkip`, `TestBenchGatePassesEmptySubBenchmarkParent`)
  still cover the skip refusal, and the M20/headnote citations to the
  permanent file are corrected to those probes (M20).
  The lock's release and stale break
  are now one rename-claim instead of a read followed by a remove
  (`21c3759`; `removeIfStillLockedTo`/`removeIfStale`/`claimAside` in
  internal/lockfile/unlink.go, pinned by `TestWithExcludesUnderConcurrentReleaseAndBreak`
  in internal/lockfile/exclude_test.go; M52, B8, risk 6). The plain report's
  one-line heads fold newlines too, so an engine- or host-supplied label
  carrying a newline cannot forge a second engine row the report never had
  (`65f9a80`; `core.SingleLine` in internal/ui/plain.go `writeEnginesPlain`
  and `hostSegments` in internal/ui/system.go, pinned by
  `TestPlainFrameFoldsNewlinesInSingleLineFields` in internal/ui/plain_test.go;
  M2). A file-close failure is a failed read, audited like one, in the agy
  indexes and the update checksum (`43dc290`; `loadAgyHistory`/`loadAgyLast`
  in agentusage/agy.go audited through `auditIndexRead`, `fileChecksum` in
  internal/selfupdate/checksum.go failing on close; M24, M35, response
  readiness). Config and login values trim ASCII whitespace only, so a
  Unicode-space-padded `LOCALAPPDATA`/`USER` is named ignored rather than
  silently skipped or accepted (`ba9c8ae`; `core.TrimASCIIWS` in
  agentusage/datadirenv_windows.go `IgnoredDataDirEnv`,
  internal/remote/client.go `IgnoredUserEnv`, cmd/toktop/validate.go
  `warnIgnoredXDGHome`/`warnUnusedEnv`; M19). Two fuzzers pin untrusted-input
  paths the model did not name (`c82ba83`; `FuzzTCPTableFields` in
  agentusage/peers_linux_fuzz_test.go over `tcpField`/`readTCPTable`,
  `FuzzPatternMatch` in internal/remote/fuzz_test.go over `patternMatch` in
  internal/remote/target.go beside `FuzzParseVitals`/`FuzzParseDiscoveryOutput`/
  `FuzzParseTarget`/`FuzzParseSSHConfig`; B1, B4). The bench-mode gate now
  refuses the flag package's double-dash and `-test.` spellings too
  (`228320f`; `check-benchmark-modes` in the Makefile,
  `TestBenchmarkModesGuardRefusesWrongModeSpellings` in
  internal/repogate/benchmark_modes_gate_test.go; M20). The site's documented
  image answers now state the 502 a store's undocumented 2xx/3xx becomes
  (`e44f1ad`; docs/openapi-site.yaml beside the `asset.status !== 200 &&
  asset.status !== 304` branch in site/worker.js `handle`; M54, B9). Ruff's
  T20 print selector is on with per-file carve-outs for the two CLI scripts
  (`fbfca10`; pyproject.toml `[tool.ruff.lint]`, per-file-ignores for
  scripts/screenshot.py and scripts/check_python_licenses.py; M20). A
  screenshot render whose save was already named on failure (`43dc290`;
  scripts/screenshot.py `_save_image`) had pushed `render` past the tree's own
  mccabe cap (6, pyproject.toml `[tool.ruff.lint.mccabe]`), failing
  `make scripts-check` on a clean tree; the save now sits in that helper and
  the cap is unchanged.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  commits since the `4564407` refresh and the unrecorded commits before it
  (`1247588`, `427c1da`, `ed0c9eb`, `97fcd8a`, `25ba485`, `d067d91`, `913eadf`,
  `3fc462c`, `eed9cd7`, `7467adb`, `f6288fc`, `8ea37a5`, `eab474c`, `74bf38f`,
  `b9d527b`, `ede5fac`, `8464806`) and corrects the living cells they moved;
  no risk changed rank, no entry point, boundary or credential path moved,
  `SECURITY.md` needed no correction (its no-contact, no-support-matrix,
  checksum-only-updater and `attest` claims still hold against
  `internal/selfupdate` and `.github/workflows/release.yml`, M18), and the
  tree was repaired so it builds again (below). Engine-reported context
  lengths are bounded at a sane ceiling (`eab474c`; `core.SatCtxMax` over
  `core.MaxSaneCtxMax` 100000000 in internal/core/limits.go, applied at the
  three listing arms in internal/provider/openai.go): a past-ceiling count
  collapses to zero, the absent sentinel every renderer drops, so one
  engine cannot claim a 2^63-token window as fact in the dashboard or the
  JSON report (M9). Runtime stderr from a failed run folds terminal
  controls at the print (`913eadf`; `outputStatus` in cmd/toktop/main.go
  sanitizes through `core.SanitizeText`, pinned by
  `TestRuntimeStderrStripsTerminalControl` in
  cmd/toktop/stderr_control_test.go), joining the usage-error fold already
  recorded (M2). Engine transport failures now spell the minted
  `X-Request-Id` (`427c1da`; `bearer.RequestID` spelled through
  `bearer.RequestSuffix` in internal/bearer/bearer.go, on the wrapped
  transport errors in internal/provider/provider.go,
  internal/probe/probe.go and internal/selfupdate/release.go): a
  connection refusal, timeout or reset answers with no response, so the
  join key is spelled off the request before dialing in the same
  `(request %s)` form a non-200 answer already took through
  `StatusError` (M8, M25, response readiness). The tree did not build
  when this pass began: `f6288fc` unexported `bearer.CorrelationID` to
  `correlationID` inside `internal/bearer` while `internal/selfupdate`
  still spelled the exported name on its non-200 paths, so
  `internal/selfupdate` never compiled; `CorrelationID` is exported again
  (internal/bearer/bearer.go, `StatusError` in internal/bearer/body.go
  reading it over `resp.Request`, the selfupdate spelling its reason,
  `RequestID` the pre-response read), and `internal/core.MaxSaneCtxMax`
  (`eab474c`) was exported with no production reader outside `core` and
  no allowlist row; `internal/repogate/deps_test.go` allowlists
  `MaxSaneCtxMax` beside the other sane-bound ceilings it cannot read
  (M25). The release binaries' hardening flags are now verified on the
  shipped bytes (`74bf38f`; `TestReleaseBinariesCarryHardeningFlags` in
  internal/repogate/hardening_gate_test.go drives the release build and
  reads back PIE/full-RELRO/non-executable-stack on linux, ASLR/DEP on
  windows and PIE on darwin), so dropping `-buildmode=pie` or `-bindnow`
  from the flag strings fails instead of publishing a plain binary under
  the same asset names, and the repro-check staging tar no longer applies
  the checksums archive's `--mode=0644` to the source tree it packs (M20).
  History gates refuse an unreadable history instead of skipping past it
  (`97fcd8a`; `check-silent-skips` in the Makefile and the repogate history
  tests fail naming the cause, with a source export keeping its named
  skip), and the bench gate extends the same refusal to a partial skip
  (`8464806`; `check-benchmark-modes` in the Makefile refuses any
  `SKIP: Benchmark` line and any measured line naming an always-skipping
  benchmark, `BenchmarkZZGateProbeSkip` planted by `TestBenchGateRefusesAlwaysSkippingBenchmark` in internal/repogate/benchmark_modes_gate_test.go, the permanent fixture committed at `d067d91` and deleted by this pass -- it made every `make bench` over `internal/ui` refuse on its own skip line; M20). The site login
  path is lockfile-pinned now (`ede5fac`; `bun install
  --frozen-lockfile && bun run wrangler login` in CONTRIBUTING.md and
  docs/RECOVERY.md, with `check-wrangler-doc` refusing a documented
  `bun x wrangler@<version>` in any of the four docs, and the Python
  license rows verified against installed dist-info by
  `scripts/check_python_licenses.py` under `scripts-check`; M19/B9, M20).
  Transcript and attribution file-close failures audit through the
  `auditRead`/`auditOwns` paths instead of vanishing (`25ba485`;
  agentusage/transcript.go, `seedBaseline` in agentusage/watcher.go; M24,
  response readiness). A first-use pin that had named only its backup now
  names the displaced copy too (`8ea37a5`; `backupPath` and
  `displacedPath` in `tofu`, internal/remote/knownhosts.go, pinned by
  `TestTOFUPinNamesItsBackupOnFirstUse`): a restore reads the freshest
  copy that parses, so the fresher displaced copy is the one holding the
  newest pin on some hosts (M12; the earlier pass note below that names
  only the backup is superseded by this one). The shared `/proc` decode
  moved to the one core helper (`eed9cd7`; `core.DropIllFormedBytes` in
  internal/core/truncate.go, called from `procText` in
  agentusage/discover_linux.go): the ill-formed bytes are dropped, not
  folded, so a kernel-cut name keys identically at every reader and a
  valid `Ã` survives whole (M50).
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  thirty-three commits since the `8f58699` refresh (`16456ac`, `7fec226`,
  `a2a99fe`, `ac0d30f`, `0ea3efc`, `706f8af`, `053ad97`, `9a1f1d2`, `30e9e91`,
  `629b86c`, `538cc01`, `71827ac`, `699f6a8`, `9078401`, `b705599`, `3cbff28`,
  `b99f547`, `2d8fc0a`, `7c4dcdd`, `b6bd44d`, `05ef08a`, `e91b5f1`, `b4401a9`,
  `6aab012`, `e79ea98`, `c22adf8`, `d964d2b`, `7227421`, `5d3ebce`, `fa98a3a`,
  `3d00c33`, `1ffc727`, `e85c589`) and corrects the living cells they moved;
  no risk changed rank, no entry point, boundary or credential path moved,
  `SECURITY.md` needed no correction (its no-contact, no-support-matrix,
  checksum-only-updater and `attest` claims still hold against
  `internal/selfupdate` and `.github/workflows/release.yml`, M18), and the
  tree was repaired so it builds again (below). A second concurrent ingest
  serve is refused rather than double-accepting: `Server.Serve` takes the
  `serving` latch under `serveMu` before `http.Server.Serve` and returns
  `errServeInProgress` on a second call, leaving the first serve untouched
  (`3d00c33`; M4, M39; `serveMu`/`serving`/`errServeInProgress` in
  internal/ingest/server.go, pinned by
  `TestServeRefusesSecondServeWhileFirstServes`). The shared engine transport
  now lives in `internal/bearer/transport.go` (`EngineTransport`,
  `proxyEligible`, `engineProxy`, split from `body.go` by `30e9e91`), and the
  proxy gate folds the host the way every other trust gate folds one -- NFC,
  ASCII, trailing root dot dropped (`05ef08a`; M1, M8) -- so `api.github.com.`
  and the NFD spelling take the same proxy decision as the bare host and
  `github.com.evil.example.` takes none. `core.TrimASCIIWS` in
  internal/core/fold.go trims only ASCII whitespace at the config and IDN
  gates, and `core.FoldCase` folds IDN hosts by Unicode case before the ASCII
  comparison while `core.FoldASCII` stays the comparison fold for the names it
  already decided (`fa98a3a`; M1, M24, M44, M57). `TERM=dumb` now selects the
  linear plain report for a text run (`3cbff28`; entry 3 env, M2): toktop's
  own code reads `TERM` (trimmed, exactly `dumb`) when neither `--json` nor an
  explicit `--plain` spelling is in force, so the row that said only the
  renderer reads it is corrected. A set-but-unusable `USER`/`USERNAME` and a
  relative Windows `LOCALAPPDATA`/`APPDATA` are now named at startup instead
  of silently skipped (`e79ea98`; `remote.IgnoredUserEnv` in
  internal/remote/client.go, `agentusage.IgnoredDataDirEnv` in
  agentusage/datadirenv_windows.go, named from cmd/toktop/validate.go; M19,
  M32). Probe POSTs back off on transient 5xx and on redirects as well as the
  statuses already recorded (`9a1f1d2`; M10): a 3xx on the generation endpoint
  surfaces through the client's `ErrUseLastResponse` and now takes the same
  `retryAfterNotFound` floor, and 500/502/504 take the `retryAfterAuth`-class
  floor rather than re-POSTing a counted generation every `ProbeBackendGap`. A
  cancelled remote port sweep no longer parks on the semaphore (`053ad97`;
  internal/remote/discover.go, `probeListeningE`): the candidate acquire
  selects on the caller's context, a cancellation abandons unspawned
  candidates, joins only what is running, and reports the cancellation beside
  what the spawned probers found (M13, B3). Engine failures now spell the
  `X-Request-Id` `StampCorrelation` minted (`b99f547`; the package-private
  `correlationID` in internal/bearer/bearer.go, named in `bearer.StatusError`
  in internal/bearer/body.go): the failure line joins the engine's own log on
  that id instead of by timestamp, and an unstamped response spells nothing
  (M8, response readiness). One leading UTF-8 BOM is stripped at the text
  boundaries that already needed it: vendor JSON (`unmarshalJSON` in
  internal/gpu/parse.go), the probe stream head (`trimStreamSpace` in
  internal/probe/probe.go, `utf8BOM`), the discovery scan's first bytes
  (internal/provider/discover.go, `decodeScanJSON`), and the ssh-config first
  line (internal/remote/target.go, `parseSSHConfig`, B6/M32), and a decomposed
  `HostName` is NFC-folded there so it dedups and pins as the host the URL
  fold names. A future stamp is stale, not fresh, in the caches and rate
  windows it used to pin (`b4401a9`; internal/gpu/run.go `lookup`,
  internal/gpu/gpu_linux.go `amdCardDirs`, internal/procs/procs.go
  `SnapshotAt`, agentusage/kimi.go `kimiStoreDirs`, agentusage/transcript.go
  `sameDir`, internal/core/agents.go `Summarize`, internal/remote/stats.go,
  internal/collector/health.go `ringFor`; M9, M24, M39, M58). Demo replay is
  deterministic from seed and origin together (`a2a99fe`, `9078401`,
  `699f6a8`, `d964d2b`): `Origin()` no longer pins from the wall clock on read
  (`originPinned` in internal/demo/demo.go), the launch instant is pinned
  before the run goroutine starts (`demoSrc.Now()` in cmd/toktop/main.go),
  `agentusage.SetNow` puts the outage latches on the simulated timeline
  (agentusage/candidates.go, `pkgClock`), and the snapshot clone detaches the
  driver map (`cloneSnapshot`, `maps.Clone` over `sys.Drivers`), superseding
  the older pass note below that said `demo_origin` was read back through the
  source clock (M58). Hot-reload is not armed in a demo run (`!f.noReload &&
  !f.demo` at the `runTUI` call, cmd/toktop/main.go): a demo dashboard that
  rebuilt under itself no longer restarted into the new image mid-replay
  (entry 10, M58). The JSON error envelope deduplicates its hint the way text
  mode does (`b705599`; `reportError`/`usageFail` in cmd/toktop/output.go): a
  caller spelling `(see 'toktop --help')` in the message and passing the same
  advice as `hint` keeps it in the `hint` field alone, and an explicit
  `--output json` dashboard failure reports as the envelope on stderr,
  home-folded, instead of a raw line (`runTUI`, `jsonOut` parameter). The
  schema's snapshot description now states the retained-tail caps it already
  enforced (`core.AgentHistoryLen`/ `core.ProbeHistoryLen` through
  `core.FormatInt`, cmd/toktop/schema.go), and CLI integer bounds render
  through the numeric locale (`e91b5f1`; `core.FormatInt` in
  cmd/toktop/validate.go and cmd/toktop/help.go) -- display only, no bound
  moved. Process-list splits are the one `core.SplitASCIIWS`
  (internal/core/asciisplit.go, `629b86c`): the darwin `ps` listing and the
  remote `/proc` scan split on ASCII space/tab through it, agentusage keeps
  its own space-only `FieldsFunc` split (agentusage/discover.go), and neither
  splits on a Unicode space a path may contain (M50). The exported sane-bound
  constants are unexported (`30e9e91`;
  `maxSaneLoad`/`maxSaneMilliC`/`minSaneMilliC` in internal/core/limits.go --
  `SatLoad`/`SatMilliC` are the surface now). One-use clock and clone wrappers
  were deleted for their bodies: the probe and version stamps read their
  injected clocks inline, and the demo snapshot clone detaches through
  `maps.Clone` over `sys.Drivers` in `cloneSnapshot` with no separate clone
  helper (`629b86c`, `9078401`, `e85c589`; M10, M39; internal/probe/probe.go,
  internal/demo/demo.go -- the `e85c589` deletion left the clone call
  undefined and `maps` unused, so `internal/demo` did not build at HEAD, and
  `sys.Drivers = maps.Clone(sys.Drivers)` restores the detaching clone).
  Identification gained the LiteLLM liveliness tell (`16456ac`;
  `probeContains` on `/health/liveliness` for `i'm alive` in
  internal/provider/discover.go, `identify`): the bare word at that path is
  the proxy's alone, vLLM's bare `/health` never reaches that branch, and the
  hit is lowercase-folded before the compare. The toolchain pin moved together
  in go.mod and both workflows (`706f8af`, `71827ac`: `go1.27.5`,
  `golang.org/x/crypto` v0.61.0); no security claim in M20 names the old pin,
  and none needed moving. Temp close failures surface joined rather than
  swallowed (`c22adf8`: `closed` latch in internal/selfupdate/install.go
  `applyTo` and internal/remote/knownhosts.go `atomicWriteFile`, joined
  through `core.DiscardStaged`; agentusage/watcher.go `seedBaseline` audits
  its close the same way) -- a staged file whose close failed is reported, not
  silently kept. The bench gate refuses an always-skipping benchmark run
  (`538cc01`; M20; `check-benchmark-modes` in the Makefile), the reproduction
  check hardened and the download pins recorded (`ac0d30f`; M20; Makefile,
  scripts/), lock-token and frame-env fuzz coverage landed and duplicate
  declarations dropped (`5d3ebce`, `0ea3efc`, `629b86c`; M52, M39;
  internal/lockfile/, internal/provider/provider.go), and analyzer gates
  closed: shellcheck gained `add-default-case` and the generated completion's
  word-dispatch case spells its empty default (`1ffc727`; M20;
  `SHELLCHECK_ENABLE` in the Makefile, cmd/toktop/completion.go). The
  screenshot font roots take absolute `WINDIR`/ `LOCALAPPDATA` only
  (`scripts/screenshot.py`, `_font_roots`): a relative value would search
  fonts under the working directory. A capture `304` no longer forwards the
  store's `Content-Length` (`7c4dcdd`; site/worker.js deletes it on the 304
  arm) -- a cache is not told the fresh copy is the size of a body it did not
  receive (M54, B9; the OpenAPI already declared the lengths on 200 answers).
  Earlier passes stand as written below, except where this pass corrects them.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  twelve commits since the `dde442c` refresh (`e8705f2`, `ba44c10`,
  `eb7f84f`, `b3806c8`, `b7b649c`, `63f3425`, `886208e`, `8557b76`,
  `936f763`, `c708289`, `aac7dee`, `8a63fdd`) and corrects the living cells
  they moved; no risk changed rank, no entry point, boundary or credential
  path moved, and `SECURITY.md` needed no correction, as below. Elapsed
  gates measure monotonic distance, not wall position: `core.Age` and
  explicit `Sub` on same-clock stamps replace `Before`/`After` in the
  collector probe backoff and cadence, the agent-id ledger horizon, the
  provider version cache, the lock stale-break, the darwin GPU throttle,
  the session-source listing stamps and `WaitFor` (`eb7f84f`, `886208e`;
  M10, M24, M39, M52, M58), so a forward clock step cannot end a
  `Retry-After` hold or expire a window early and a backward step cannot
  hold it for the step. A probe wave and a version fetch again stamp off
  the injected clocks (`probeClock.Now()` in `Run`, `versionClock.Now()`
  in `fetch`): the one-use wrappers `probeInstant()`/`versionInstant()`
  are deleted and their last call sites moved to the clocks directly
  (`c708289`; M10, M58; `internal/probe/probe.go`, `internal/provider/provider.go`).
  Bounded spans saturate through the one `core.SatAddSpan`
  (M43/M58): the sample/walk and transcript rollups already folded
  through it, and `eb7f84f` converted the collector's slow-poll and
  probe-wave gap additions onto it (`slowPollThresholdValue`/
  `probeWaveGapValue` deleted), so an over-ceiling leg cannot wrap a span
  negative at any of those call sites either. `fastFloat` scales by
  `math.Pow10` instead of its hand-rolled `pow10` table (`c708289`; M9;
  `internal/provider/provider.go`): the same mantissa-past-2^53 handoff to
  `ParseFloat` and the same finite/bound rules stand. Process-list
  splitting uses the stdlib ASCII folds (`c708289`; M50): agentusage
  `splitASCIISpace` and procs/remote `splitASCIIWS` are now
  `strings.FieldsFunc` over space (resp. space/tab), the same bytes a
  hand loop cut on, and the darwin listing is coerced with
  `strings.ToValidUTF8` before the split. The sqlite handle table keys
  directly on `DirKey(path)` (`c708289`; M24; `storeKey` deleted,
  `agentusage/sqlite.go`): the NFC/NFD handle rule is unchanged. The demo
  snapshot clone uses the stdlib (`c708289`): demo's own `cloneDrivers`
  helper is deleted for `maps.Clone` over `sys.Drivers` (restored by `cad0dfa`, deleted again by `a95003f` as dead code -- `maps.Clone` over `sys.Drivers` in `cloneSnapshot`, internal/demo/demo.go, is the only clone left; the newest headnote above supersedes this sentence) and its one-use
  `addAgent` forwarder is inlined into `genEvent` (`internal/demo/demo.go`);
  no cap, eviction or key set moved. The triton
  engine id is unified with the trt-llm kind (`936f763`; M34/B2):
  `engineMatchers` names the Triton host `trt-llm` (`core.KindTRTLLM`)
  instead of a separate `triton` id no consumer recognized, so a local
  tritonserver process and a remote one are one provider key and one
  rate series; `TestEngineMatchersCoverCoreKinds` pins every matcher to a
  `core.Kind` or a named local variant. Opencode session times tolerate
  a NULL event `seq` (`8a63fdd`; M24): `sessionsTxTotals`/
  `sessionsTxRetries` read `seq` as `sql.NullInt64` and skip a NULL row
  rather than failing the whole bounded read on a store that holds one.
  SSH forward bind and relay failures audit instead of discarding
  (`aac7dee`; M13/B3b): `Forward`'s bind failure is `ssh forward bind
  failed` through `auditForwardFailure`, the relay loop routes a second
  `pipe` failure alongside the first, and the cap arm audits the relay
  cap by name, so a port that stays unreachable indoors leaves the
  rate-limited line the dial path already had. The misspelled-environment
  gate counts runes (`e8705f2`; M19/M47): `warnMisspelledEnv` requires
  `utf8.RuneCountInString(name) >= nearMissMinLen` where a byte count
  admitted a short multibyte name the eight-character gate exists to keep
  out, and the site Worker's error lines cap at whole grapheme clusters
  (`capCodePoints` over `Intl.Segmenter` `graphemeSegmenter`, `e8705f2`;
  M54/B9; `site/worker.js`): a cut that split a flag, a joined emoji or a
  decomposed accent no longer lands mid-cluster in a `reasonLine`/
  `stackLine`, where the no-segmenter fallback drops the strandable tail.
  Release inputs refuse command-line overrides (`ba44c10`; M20):
  `PINNED_FROM_CMDLINE` lists the build variables `CHECK_PINNED` refuses
  when spelled on the make command line (the Makefile clears an ambient
  value but not a command-line one, which would reach the compiler while
  `buildinfo` recorded the pinned values), and `check-install-set`/
  `check-orphan-tags` join the guard set, with `RUN_TOP` refusing a
  `-run` pattern that names no package's top-level test. Gate runs refuse
  cached verdicts (`8557b76`; M20): Makefile and workflow `go test` lines
  carry `-count=1` under `check-test-flags`/`check-ci-tags`, pinned by
  `TestGateRunsRefuseCachedVerdicts` (`internal/repogate/test_cache_gate_test.go`),
  and the screenshot legs refuse a silent skip instead of reading a skip
  as a pass. `make demo`/`make run` print one static `--once -o text`
  frame where stdout is not a terminal (`63f3425`; entry point 2/M19):
  the `[ -t 1 ]` fallback is the same test the binary's `tty_required`
  refusal makes, so the documented first run shows the fleet in a pipe
  instead of failing it. The probe-index cap's test races (`b3806c8`)
  drive the real body; no control moved. `SECURITY.md` was re-read: its
  no-contact, no-support-matrix and no-independent-signature claims still
  hold (M18; no commit since `dde442c` touches `internal/selfupdate` or
  the `attest` job). The earlier same-day pass note below is superseded
  by this one.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  nine commits since the `8bdbd42` refresh (`3f7dbe4`, `7d3d74f`, `3326dd5`,
  `fa61876`, `99fd7cd`, `223811a`, `3d51b3d`, `fa47370`, `4a33862`) and
  corrects the living cells they moved; no risk changed rank, no entry
  point, boundary or credential path moved, and `SECURITY.md` needed no
  correction, as below. Text-mode usage and failure prose is terminal-bound
  and now stripped at the last hop: `reportError` sanitizes message and hint
  with `core.SanitizeText` in text mode only -- runtime failures too
  since `913eadf` (`reportRuntimeErr` in cmd/toktop/main.go,
  the self-reload exec refusal in internal/selfreload/exec_notwindows.go;
  M2) -- (JSON keeps the message
  verbatim, `encoding/json` escaping controls for pipe consumers), and the
  direct stderr writers for flag, help, completion, bearer-refusal, ssh-
  attach and update errors fold argv/engine-shaped text through
  `SanitizeText` or `operatorText` before it reaches the terminal
  (`7d3d74f`; M2; `reportError` in cmd/toktop/output.go, pinned by
  `TestTextUsageErrorsStripTerminalControl` in
  cmd/toktop/terminal_control_test.go). Probe samples are stamped on the
  injected clock now, not the wall clock: `Run` takes `ProbeSample.At` from
  `probeClock.Now()` and both dialects measure TTFT from the monotonic
  `start`, so a seeded replay's stamps land on the timeline its gates used
  (`223811a`; M10; `probeClock`/`SetNow` in internal/probe/probe.go, pinned
  by `TestRunStampsSampleOnInjectedClock`). The first-use pin line names
  its backup and says to copy it out of the store's directory, the one
  moment the operator can still do so (`99fd7cd`; M12; `backupPath` in
  `tofu`, internal/remote/knownhosts.go, docs/RECOVERY.md). The site health
  probe accepts only the 200/304 a capture path actually serves, where any
  status under 400 passed before, and the site OpenAPI now states the
  security-header set every answer already carried (`3326dd5`; M54, B9;
  `captureUnavailable` in site/worker.js, docs/openapi-site.yaml). The
  Prometheus fast float hands a mantissa past 2^53 to `ParseFloat` instead
  of double-rounding it 1 ULP high (`fa61876`; M9; `fastFloat` in
  internal/provider/provider.go, `FuzzFastFloat`/`FuzzSplitMetric`). A
  transcript listing stamped ahead of a caller's clock is expired rather
  than perpetually fresh (`3f7dbe4`; M24; agentusage/candidates.go). Remote
  discovery's shell-probe fallback gained a ruby `TCPSocket` arm for images
  with no `nc` at all (`3d51b3d`; M22; internal/remote/discover.go; the
  crush dir-symlink arm in the same commit is test-only). Windows resolves
  its PowerShell per throttled sweep until a lookup succeeds, instead of
  caching a miss for the life of the process (`fa47370`; M33, entry point
  11; `windowsShell` in internal/procs/procs_windows.go). The probe panel,
  the plain report and the compact strip name what their row caps hide
  instead of reading as 'only two probes ran' (`4a33862`; M2; `probesBody`
  in internal/ui/panels.go, `maxProbeRows` in internal/ui/plain.go,
  `renderMinimal` in internal/ui/footer.go, pinned in
  internal/ui/ux_caps_test.go). `SECURITY.md` was re-read: its no-contact
  and no-support-matrix statements still hold, `toktop update` still
  fetches the latest release of the named repo (default `maci0/toktop`;
  `DefaultRepo` in internal/selfupdate/release.go, `--repo` in
  cmd/toktop/update.go) and still verifies the asset against that same
  release's checksums alone, with the `attest` job's SLSA provenance entry
  (.github/workflows/release.yml) still unread by `internal/selfupdate`
  (no `attest` read in internal/selfupdate or cmd/toktop/update.go; M18);
  no commit since `8bdbd42` touches `internal/selfupdate`. The earlier
  same-day pass note below is superseded by this one.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  two commits since the `cb1e555` refresh (`3033199`, `b84c342`) and folds
  in `b8c5520`'s site-deploy digest preflight, health-poll diagnostics, CI
  cache step and release-verify sweep, which `cb1e555` counted among its
  59-commit range but left undescribed in the living cells; no risk
  changed rank, and `SECURITY.md` needed no correction, as below. A probe
  stream now drains whole: the OpenAI and Ollama scanners read the body
  itself with no `io.LimitReader` in front of them, and the deferred
  `bearer.DrainAndCloseCtx` carries `probeStreamMax` alone, so a stream
  between the old scan cap and the old same-size drain budget no longer
  leaves its tail past the drain budget undrainable (`b84c342`; M8, M10;
  `probeOpenAI` in internal/probe/openai.go, `probeOllama` in
  internal/probe/ollama.go, pinned by `TestProbeEarlyExitReusesConnection`
  and `TestOllamaProbeEarlyExitReusesConnection` in
  internal/probe/drain_reuse_test.go). The budgets that hang up are
  unchanged -- token, content-byte and frame caps in `overBudget`
  (internal/probe/probe.go), the 16 KiB line cap, and `probeLineMax+1` on
  the whole-body JSON read (`readOpenAIJSON` in internal/probe/openai.go)
  -- and past `probeStreamMax` the drain still stops and the connection
  is not reused. The shipped marks and favicon are one drawing now: the
  logos render one accent word with its cursor underscore and the
  Worker's favicon (inline `data:image/svg+xml;base64,...` and the
  `/favicon.ico` answer alike) is `docs/icon.svg` at favicon scale
  (`FAVICON_SVG`/`FAVICON` in site/worker.js, `3033199`; M20, B9) -- the
  same embedded bytes, the same `SECURITY_HEADERS`, no new route and no
  caller control over them. The site deploy preflight now also refuses,
  before the deploy lock, a machine with neither `sha256sum` nor
  `shasum`, because `SITE_DEPLOYINFO` hashes the Worker and its captures
  into the manifest after wrangler has uploaded (`b8c5520`; entry point
  13, M20; `SITE_GUARD`/`check-site-tools` in the Makefile), and each
  health-poll attempt names its failure -- curl's own error, the HTTP
  status on a non-200, or the answering body -- instead of a bare retry
  line (`wait_for_site` in the Makefile; the gate still requires HTTP
  200 with body `ok`). The site job's biome install rides an
  `actions/cache` step keyed on the Makefile and biome config hashes
  (`actions/cache@caa2961...` in ci.yml, `b8c5520`; M20), and the release
  job sweeps `dist/release-verify` on every exit path (`if: always()`
  step in release.yml, `b8c5520`; M20). `SECURITY.md` was re-read: its
  no-contact and no-support-matrix statements still hold, `toktop update`
  still fetches the latest release of the named repo (default
  `maci0/toktop`; `releases/latest` and `DefaultRepo` in
  internal/selfupdate/release.go, `--repo` in cmd/toktop/update.go) and
  still verifies the asset against that same release's checksums alone,
  with the `attest` job's SLSA provenance entry (.github/workflows/release.yml)
  still unread by `internal/selfupdate` (M18); no commit since `cb1e555`
  touches `internal/selfupdate`. The earlier same-day pass note below
  is superseded by this one.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  59 commits since the `342c2dd` refresh and corrects the living cells they
  moved; no risk changed rank, and `SECURITY.md` needed no correction: its
  no-contact and no-support-matrix statements still hold, `toktop update`
  still fetches the latest release of the named repo (default
  `maci0/toktop`; `releases/latest` and `DefaultRepo` in
  internal/selfupdate/release.go, `--repo` in cmd/toktop/update.go) and
  still verifies the asset against that same release's checksums alone,
  with the `attest` job's SLSA provenance entry (.github/workflows/release.yml)
  still unread by `internal/selfupdate` (M18); the only updater change
  since the last pass is the `GH_TOKEN` fallback beside `GITHUB_TOKEN`
  (`TokenFallbackEnv`/`TokenEnvVars` in internal/selfupdate/release.go,
  `e3f3e5d`), which widens which environment variable can authenticate the
  same release fetch and changes no verification claim. The number folds
  are one helper now on every identity key: `core.CanonicalPort`
  (internal/core/limits.go) renders a port spelling in its one numeric
  form, so `http://example.com:080/v1` is the default port and
  `http://example.com:011434/v1` is port 11434, applied inside
  `core.EndpointKey` itself (`93abcb9`, closing the wrapper-only fold
  `595c03d` left in `addKey`/`endpointKey`), in `originOf`/`effectivePort`
  (internal/bearer/bearer.go) and in `httpsPort`
  (internal/selfupdate/release.go), so a leading-zero spelling cannot
  split one engine, one bearer origin or one trusted download host into
  two (M1, M18, M57, M58); a negative GPU device index is corrupt vendor
  text and is refused at the parsers (`ParseNvidiaSMI`, `ParseRocmSMI` and
  `parseXpuDiscovery` in internal/gpu/parse.go, `93abcb9`; M9). A probe
  generation is one draw now, not only a pinned seed: `probeTemp` 0.0
  (`const probeTemp = 0.0`, internal/probe/probe.go, `d0796ce`) rides every
  shape that sends sampling values and is dropped with the seed on the
  reasoning shape, so a seed-ignoring engine no longer draws fresh samples
  each wave whose tok/s noise reads as a regression (M10); a 401/403 now
  backs off at the same floor as a dead model id (`retryAfterAuth`,
  `4ad4b48`, already in M10). The ingest `Idempotency-Key` is capped at
  the `id` field's own 128 graphemes (`clientEventKey`,
  `core.AgentIDMax`, internal/ingest/post.go, `aa91e04`): a longer key is
  a `400` naming the field before the body is decoded rather than a hash
  of an unbounded header (`aa91e04`; M5), and the site OpenAPI now
  declares the `Server-Timing`/`Content-Length` the Worker already sends
  on capture answers (docs/openapi-site.yaml, same commit; B9). A dash-led
  ssh host or user is refused as option injection (`validTargetField`,
  internal/remote/target.go, `a01276b`): the dashboard renders an
  `ssh user@host` retry hint, and `-oProxyCommand=...` handed to a real
  ssh argv is execution, not a destination (M32). On Windows a timed-out
  vendor or listing child now loses its whole tree, not only the direct
  child: `internal/core/procattr_windows.go` puts the command in a Job
  Object with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`
  (`groupJobs`/`assignToJob`, `511b303`), so a hanging wrapper's
  grandchildren no longer survive per poll the way the unix process-group
  kill (`procattr_unix.go`, `core.GroupKill`) already prevented off Windows; a platform
  with neither (`procattr_other.go`, `!unix && !windows`) keeps the
  documented direct-child-only no-op, and the windows process lister
  shares the deferred terminate (`internal/procs/procs_windows.go`,
  `511b303`; M33, gap 6); since `9c074b6` a refused assign is returned
  (`assignToJob` in internal/core/procattr_windows.go) and the deadline
  `Cancel` falls back to the direct-child kill rather than terminating an
  empty Job and reporting the deadline handled while the wrapper tree
  lives (the deferred-terminate caller, which has no error to return,
  discards the named result). Every engine drain is bounded in time as well
  as bytes now, with no synchronous exception left: `getJSON`'s
  post-decode tail drains through `bearer.DrainReaderAndCloseCtx`
  (`drainReader` over `dec.Buffered()` plus the body, internal/bearer/body.go,
  `86b7c65`) under the same `drainDeadline` 1s as every other discard
  path, so an engine that answers one JSON value then pauses mid-body no
  longer costs every poll the shared client's full timeout (M8); the
  discovery scan's successful decode drains its buffered tail the same
  bounded way (`decodeScanJSON`, internal/provider/discover.go, `511b303`;
  M8), and poll, scan, probe and update share the one transport pool
  (`bearer.EngineTransport()`, internal/bearer/transport.go, reached from
  `scanClient`, the probe `client` and the selfupdate `client`,
  `b5f8844`; M8), so no client keeps its own idle pool holding a
  half-dead connection a dead engine already closed. Darwin `lsof`
  failures that are not the ordinary miss are audited once per distinct
  error (`lsofOrdinaryMiss`/`auditLsofFailure`, agentusage/lsof_darwin.go,
  `86b7c65`): a missing or wedged `lsof` previously dropped every agent
  silently, reading as "no agents running" (response readiness). File
  ages no longer read a forward clock step as age: `core.SweepStaleTemps`
  keeps a future-stamped staging file for a later sweep instead of
  unlinking it under a live peer's rename, and the lockfile stale break
  requires an mtime not after now as well as the age and dead-pid rules
  (`4fc0178`; M52, M59). The session baselines a long-lived dashboard
  retains are bounded (`sourceBaseCap` = `stateCap`, `pruneSourceBase`
  with `sourceBaseSeen`/`sourceBasePoll` in agentusage/watcher.go,
  `b5f8844`): a store starting sessions for the life of the run no longer
  keeps one baseline per session forever, the stalest unnamed first
  (M24). The poll, forward and pin blind spots are audit lines now
  (`47e7fd5`; M60, response readiness): the default `slog` logger is the
  audit handler (`slog.SetDefault(logcfg.Logger())`, cmd/toktop/main.go,
  so a `TickWith` panic recovered through `slog.Default` reaches the
  audit log instead of a fresh stderr line under the alt screen), a
  panicking provider `Poll` is recovered per engine in `emit`
  (internal/collector/collector.go, "engine poll panic", audited with
  engine/addr/error/stack and reported down so the other engines still
  ship the frame; M60), a relay-cap refusal rides the same
  `auditForwardFailure` line as a dial failure (`errRelayCap`,
  internal/remote/forward.go), and a first-use TOFU pin is audited with
  host and fingerprint beside its stderr line (internal/remote/knownhosts.go,
  `tofu`); the probe panic audit is joined before the wave signals done
  (`probeWG.Done` deferred first in `probeWave`, internal/collector/probe.go,
  `05a82de`; M60), and the held-key and pause guards are render-only
  (the toggle repeat window and alt-chord refusal plus notices held
  through pause, internal/ui/ui.go, `fe2ecac`; M2). A seeded one-shot
  demo run must name its origin (`requireSeededOrigin`, cmd/toktop/main.go,
  `38c1bdf`): a seed alone never pins the stamps, so a report that could
  not replay itself is refused naming `--origin` together, and an
  unpinned live report now carries the instant it started at as
  `demo_origin`, so `--seed` plus `--origin` read from its own fields
  still replay it byte for byte (since `a2a99fe` the origin is pinned
  before the run goroutine starts and `Origin()` no longer pins from the
  wall clock on read -- `originPinned`/`demoSrc.Now()` in
  internal/demo/demo.go/cmd/toktop/main.go, M58);
  an undocumented image-store status on a capture answer is rewritten
  to the error envelope (internal/ui/json.go, `f86141e`), and the
  sender home is folded in the health audit path logs (`5e639e8`; M27).
  `make install` on Windows installs the `toktop.exe` build wrote and
  displaces a running image to `.old` before renaming in, restoring it
  on failure (`INSTALL_WIN`/`INSTALL_NAME.old` in the Makefile,
  `7451e5b`, `c35e98e`; M20), the documented store backup is built
  under a staging name and renamed into place with a `test -s` refusal
  of a missing or empty archive before it lists anything
  (docs/RECOVERY.md, `420e964`; M12), remote discovery names a missing
  `/proc` separately from an unreadable one (`noProcMarker` beside
  `noProcNetTCPMarker`, internal/remote/discover.go, `c35e98e`; B3),
  the nil-pacer/zero-tick/zero-jitter guards close the literal-constructed
  owners `ea7e169` names (M60), and wrangler's tree is the lockfile's
  now: `site/package.json` pins `wrangler` 4.126.0, `bun install
  --frozen-lockfile` installs the tree `site/bun.lock` records and the
  recipes run the local bin (`bun run wrangler deploy`, Makefile
  `WRANGLER` pin and `check-wrangler-doc`, `929ed6b`/`68a208d`), so the
  deploy no longer fetches an unpinned tree the lockfile never saw
  (M20, gap 7 corrected in place). The tails of the same commits
  narrow bounds the model already recorded without new surface: the
  version probe reads at most `versionBodyMax` 4 KiB where it kept the
  first 128 graphemes of an 8 MiB scrape on every probe (`ee15e5f`; M8);
  engine throughput and TTFT means saturate at `core.MaxSaneTokPS`
  100M tok/s and `core.MaxSaneTTFTms` one day where `finite()` alone
  admitted `1e300` to the rendering and the JSON report (`f73aa28`; M9);
  the ssh teardown runs once under `sync.Once` so a concurrent second
  `Close` waits for listeners and the keepalive goroutine instead of
  returning over a half-torn client (`a86fe69`; M13, M61); an
  agent-watch failure with no error sink installed is audited rather
  than dropped, and a successful directory sync whose close then fails
  is reported joined rather than swallowed (`c9e0c72`; M39, M59,
  response readiness); four CI guards refuse an empty workflow set
  instead of comparing nothing and passing (`bb814ad`; M20), and the
  history gates widen the shallow checkout once before any guard reads
  it and refuse one that cannot be widened (`29a52c5`, `bb814ad`; M20,
  M48); the documented known-hosts backup is built under a staging name
  and renamed into place with a timestamped archive name, and its verify
  runs to the end or fails (`420e964`; RECOVERY.md, assets), beside the
  `test -s` refusal above; and the audit-logger vars this file named as
  bare func values (`var audit`, `var attachLog`, `var configLog`) are
  `SwapLogger`s read under a mutex since `f6172d8`, so a swap from
  another goroutine cannot tear a two-word func value against a reader
  still logging; the living cells and the response-readiness list name
  them as they stand now (M35). The earlier same-day pass note below
  is superseded by this one.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  seven commits since the `0e07717` refresh (`f615b03`, `d30376b`, `0bcb94e`,
  `67f96a6`, `c5c547d`, `bdc2180`, `6d654df`) and corrects the claims they
  moved: every spelling of a version answer now runs the host-key store's
  integrity pass before printing (`versionStatus`/`settleStoreOnVersion` over
  `remote.CheckStore`, cmd/toktop/main.go, reached from `runVersionMode` in
  cmd/toktop/help.go and both `update` spellings in cmd/toktop/update.go;
  `0bcb94e`; M12, M56), so the RECOVERY.md runbook step ending in
  `toktop --version` settles as written -- a store an interrupted write left
  missing is put back, an operator's `cp` is finished (marks spent, copy
  brought current) -- where before the version exits returned before the
  dashboard path's `CheckStore` and settled nothing while the output read as
  success; `schema --version` and `completion --version` stay store-free with
  the help, completion and schema subcommands, as they promise no config is
  read, and a healthy store stays silent on the version answer
  (`TestVersionSettlesThePinStore`, cmd/toktop/version_settle_test.go).
  The drain and endpoint folds are single helpers now: `drain` merges
  `drainUpTo`/`drainCtx` (internal/bearer/body.go) and `core.EndpointKey`
  (internal/core/endpointkey.go) is the one fold `endpointKey`
  (internal/collector/health.go) and `addKey` (cmd/toktop/endpoints.go) both
  delegate to (`c5c547d`; M1, M8, M57, M58) -- no answer changed, and the
  stale `drainUpTo` references in the living M8 cell and changes list below
  are corrected (the superseded pass notes keep the name as it stood then).
  Vendor and host readings that overflowed their display are bounded at the
  same boundaries as M9's existing clamps: GPU board power saturates at
  `MaxSanePowerW` 100 kW (`core.SatPower`, internal/core/limits.go; call
  sites `ParseNvidiaSMI` and `parseXpuMetrics` in internal/gpu/parse.go,
  `scanAmdHwmon` in internal/gpu/gpu_linux.go, over `flexF`/`posFinite`),
  `UsedPct` clamps over-total through `SatPct`, the Darwin `ps` `%cpu`
  lifetime average passes `core.ClampPct` on the `cpuPercent` arm
  (`SnapshotAt` in internal/procs/procs.go), and the Windows tick uptime
  saturates at `MaxInt64` instead of wrapping negative past ~292 years
  (`durationFromTicksMs`, internal/sysmon/sysmon_windows_host.go; `d30376b`;
  M9). A crush session whose `updated_at` is NULL is counted by bounded
  polls again, but only where the store permits NULL: `readCrushSessions`
  probes `pragma_table_info` and joins the `IS NULL` branch
  (`crushSessionsUndatedSinceQuery`) only on a nullable column, so a
  `NOT NULL` store keeps the indexed dated statement (`67f96a6`; M24), and
  the sqlite handle table now keys on `DirKey(path)`
  (agentusage/sqlite.go) so NFC/NFD spellings of one accented store share
  one handle on a folding filesystem while staying distinct where spellings
  are distinct files -- the stat still decides reuse, and the handle keeps
  the path it was opened on (`bdc2180`; M24). Three folds stop agreeing
  with a fuller Unicode fold than the filesystem or ssh applies: the
  reserved-device-stem test folds ASCII-only (`core.FoldASCII`,
  `isReservedDeviceStem` in agentusage/dsh.go, so a long-s U+017F or
  dotless-i U+0131 stem gains no spurious dash and names the directory as
  written; M29), and `validTargetField` rejects Unicode whitespace
  (`unicode.IsSpace`, internal/remote/target.go) where ASCII-only let an
  NBSP/em/ideographic-spaced host miss its `foldHost` config match or reach
  ssh as one unresolvable argv element (M32, M57). The shipped marks are
  redrawn in the terminal palette and the palette gate now decodes the
  master PNG's pixels (`pngFlatHexes` over `inflateSync` in
  site/worker.test.js) instead of trusting the SVG hexes beside it -- the
  file the `.ico`/`.icns` are packed from, which is how a violet trace
  previously shipped in all three while every hex test stayed green -- and
  refuses a gradient or rounded corner in the marks (`6d654df`; M20). The
  narrow-pane help text grades to whole words (`helpWordCut`/
  `helpShortDesc`/`helpDescWidth`/`helpScrollLabelW` in
  internal/ui/footer.go, `f615b03`; M2), the `canTimescale` gate drops the
  throughput title's hint in internal/ui/charts.go, and the warming-up
  frame names the way out in internal/ui/ui.go -- render-only over static
  strings. No risk changed rank: none adds a listener, a credential path,
  or a privilege transition; the version settle widens the store's startup
  pass to the earliest exit, and help/completion/schema remain the
  store-free answers. `SECURITY.md` was re-read: its no-contact,
  no-support-matrix, checksum-only-updater
  (`releases/latest` path and `DefaultRepo`, internal/selfupdate/release.go;
  no `attest` read anywhere in `internal/selfupdate` or `cmd/toktop`) and
  `attest` claims still hold (M18). Earlier passes stand as written below,
  except where this pass corrects them.
- **Last reviewed (superseded):** 2026-12-11, against this commit. This pass records the
  52 commits since the 2026-12-08 pass and corrects the claims they moved.
  A huge fractional token count that rounds to a whole float is refused
  rather than clamped into a storable count, and a clamped `float64`
  spelling integer agrees with the stored count (`exactWholeInt` over
  `fractionalFloatRange`/`exactFloatRange` in `parseTokenJSON`,
  internal/ingest/event.go; M5); the
  same pass drops an over-ceiling leg from the collector summary instead
  of carrying it into a stored total (`core.ClampEventTokens` in
  `Summarize`, internal/core/agents.go; M7). A failed process-discovery
  read now audits once per outage and a refused loss notice puts its
  count back (`auditDiscoverFailure`/`noteDiscoverOK`, agentusage/discover.go;
  `restoreLoss`, internal/logcfg/logcfg.go): neither failure reads as an
  empty machine or a vanished audit count again (response readiness).
  The cursor-store slug is now one component on every filesystem —
  Windows-invalid bytes folded, trailing dots/spaces trimmed, reserved
  device stems dashed (`isReservedDeviceStem`, agentusage/dsh.go; M29) —
  so a POSIX-spelled project does not read as another project's store
  where the Windows build looks it up (B7). Probe, poll and log clocks
  route through injected seams, so a replay is deterministic without a
  host clock move: the date-form Retry-After is measured against
  `probeClock`/`SetNow` (internal/probe/probe.go; the generation's own
  elapsed time stays on the wall clock) and `stampHandler` rewrites the
  log stamp without folding the record (internal/logcfg/logcfg.go;
  response readiness).
  The demo replay dedupes a probe wave stamped at one instant
  (`lastUIProbe` in `ProbeAll`, internal/demo/demo.go; M8), and the
  bench gate refuses a run that measured less work than it claims
  (`check-benchmark-modes`, Makefile; M20). The site deploy record is
  cleared when wrangler reports failure (`rm -rf` of the record in the
  reported-failure arms, Makefile; entry point 13, M20), so a failed
  deploy cannot be undone by a rollback acting on a record for a deploy
  that never landed. The health answer on a
  degraded serve spells out its retry delay (`retry in %ds` in
  `handleHealth`, internal/ingest/health.go; M6). `--origin` refuses a
  years value JSON cannot marshal (`parseOrigin` year range,
  cmd/toktop/validate.go; M48). Both OpenAPI documents now stamp `0.29.0`
  (v0.29.0, `4eab478`),
  pinned against the CHANGELOG by `internal/repogate/openapi_test.go`
  (M54; the earlier `0.28.0` figures below are superseded). The Makefile
  unexports `POSIXLY_CORRECT` rather than setting it empty (`386375b`,
  Makefile; M20), and the sqlite-tag tests run in both tagged packages
  (`SQLITE_PKGS`, Makefile; M33). `go.mod` moves
  klauspost/compress to v1.20.5, modernc.org/sqlite to v1.64.0 and
  x/term/x/text across their dependabot bumps (deps-review owns their
  CVE inventory); the Python dev gate moves its type check to `ty`
  (`2a5adb1`, pyproject.toml) and `parseUptimeBytes` is gated to linux
  (`3ad63ba`, internal/sysmon/sysmon_linux.go; M33). No risk changed rank:
  none of these adds a listener, a credential path, or a privilege
  transition. `SECURITY.md` was re-read: its no-contact,
  no-support-matrix, checksum-only-updater and `attest` claims still
  hold (M18; `DefaultRepo`, internal/selfupdate/release.go, and the
  `attest` job, .github/workflows/release.yml). Earlier passes stand as
  written below, except where this pass corrects them.
- **Last reviewed (superseded):** 2026-12-08, against this commit. This pass records the
  sixteen commits landed after the refresh at `e5d3b90` (`b804133`,
  `f47daef`, `2308e1b`, `915e7fb`, `4db9d2b`, `ae395c4`, `8721b23`,
  `3eb06c2`, `50707b5`, `8349d5c`, `333e198`, `3c413c6`, `c4b835c`,
  `fb27146`, `deb8946`, `0d0f5ff`), plus `bdc5dde`'s locale-documentation
  half, and corrects the claims they moved: every HTTP discard drain is
  now bounded in time as well as bytes (`drainUpTo` in
  internal/bearer/body.go runs the bounded copy in the background and
  closes the body at `drainDeadline` 1s, so a peer that answered headers
  then paused mid-body no longer pins its poll goroutine until the client
  timeout; `b804133`; M8, widening the earlier `bac32e57` bound from the
  streaming probe readers to `DrainAndClose` itself); one logical probe
  generation carries one `Idempotency-Key` across its shape walk and
  every retry (`newProbeKey`/`postJSONKeyed` in internal/probe/probe.go,
  threaded through `postOpenAI` in internal/probe/openai.go and
  `probeOllama` in internal/probe/ollama.go; `8721b23`; M10), a 404 from
  the generation endpoint backs off at `retryAfterNotFound` (the
  `retryAfterDefault` floor) instead of re-POSTing a dead model id every
  `ProbeBackendGap` tick (`deb8946`; M10), and a date-form `Retry-After`
  rounds its remaining wait up to the next whole second so the truncated
  IMF-fixdate instant cannot be crossed early by every client together
  (`parseRetryAfter` in internal/probe/probe.go; `2308e1b`; M10); the
  trailing-dot and explicit-default-port fold widens past `foldHost` to
  every identity key that names an endpoint: `core.EndpointKey`
  (NFC, ASCII host fold, trailing dot and `:80`/`:443` dropped, path
  slashes trimmed), reached from internal/collector/health.go's
  `endpointKey` and cmd/toktop/endpoints.go's `addKey`, `originOf` in
  internal/bearer/bearer.go, `foldHost` in internal/remote/target.go,
  and `githubDownloadHost` in internal/selfupdate/release.go
  (`915e7fb`; M1, M18, M57, M58), so `http://EXAMPLE.com:80/v1`,
  `http://example.com./v1/` and `http://example.com/v1` are one engine,
  one bearer origin and one trusted download host rather than two
  baselines summed twice, a token withheld behind a 401, or a redirect
  refused over case; a same-tick or equal-mtime pin-store copy is stale
  by pin content, not mtime (`staleStoreCopy` in
  internal/remote/knownhosts.go compares parsed pins by `pinKey`;
  `fb27146`; M12, the host-key pin-store asset); the Makefile unexports
  the ambient toolchain and repository names and holds them by absence
  in CI (`unexport GOROOT GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
  GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_NAMESPACE GIT_PREFIX`,
  `CI_ENV_ABSENT` and the `check-ci-env` absence loop, `env -u` on the
  `SOURCE_DATE_EPOCH` and `buildinfo` git captures and on
  `check-release-source`'s dirty check; `50707b5`; M20, M37, entry
  point 13), so a runner- or wrapper-exported `GIT_DIR` cannot point a
  release gate at another repository while the binaries carry this tree,
  and a bogus one cannot silently zero the epoch; `pruneStaleKeys` now
  also drops `probeInflight` keys for providers no longer live
  (`internal/collector/collector.go`; `0d0f5ff`; M58), and the ssh
  forward-failure warn latch is bounded by the live forward set — a
  port `Forward` never bound latches nothing (`auditForwardFailure` in
  internal/remote/forward.go; `0d0f5ff`; response readiness, B3b); an
  Ollama `size_vram` past `maxSizeVRAM` 16 TiB is clamped at the listing
  boundary (`capSizeVRAM` in internal/provider/ollama.go; `deb8946`;
  M9); `sysmon` copies every vendor's driver, not only Nvidia's
  (`internal/sysmon/sysmon.go`; `3c413c6`; no boundary moved); `--origin`
  accepts the RFC 3339 lowercase `t`/`z` spellings the ingest parser
  already accepts (`parseOrigin` in cmd/toktop/validate.go; `2308e1b`;
  M5's stamp fold, now operator-side too) and the Linux boot instant is
  stored in UTC (`linuxBootTime` in agentusage/discover_linux.go;
  `2308e1b`; entry point 3, no comparison changed); the single-caller
  wrappers are gone (`methodNotAllowedMessage` inlined at
  internal/ingest/middleware.go, `updateErr` inlined to `updateErrMode`
  in cmd/toktop/update.go; `c4b835c`; no answer changed); fuzz targets
  gained for `scanTemps` and `ParseLogLevel` (`8349d5c`; M9, response
  readiness) and the bearer trim boundary is pinned
  (`TestUsableAndSetAgreeOnTrimBoundary` in internal/bearer/usable_test.go;
  `333e198`; M1); the Python screenshot env is scoped to repogate runs
  (`NEEDS_SCRIPTS_ENV` in the Makefile; `3eb06c2`; M20, entry point 3);
  `klauspost/compress` is v1.20.5 (`f47daef`; no `SupportedAlgorithms`
  or zstd surface change, DEPENDENCIES.md's license table corrected
  there). No risk changed rank: none adds a listener, a credential
  path, or a privilege transition — the idempotency key collapses a
  retry the operator already billed for onto one generation, the
  host folds collapse spellings of one engine the collector already
  polled once, and the ambient-environment unexports narrow a build
  that already ran. `SECURITY.md` was re-read: its no-contact,
  checksums-only-updater and `attest` claims still hold (M18); the
  `githubDownloadHost` trailing-dot fold widens the trusted-host set by
  the DNS-root spelling of the same two hosts and nothing else.
- **Last reviewed (superseded):** 2026-12-08, against this commit. This pass records the
  nineteen commits landed after the previous pass below (`17a88ff`,
  `dfaa844`, `107520a`, `b57f1cd`, `0d3a39e`, `e95ca50`, `5ad6cf9`, `bead5f9`,
  `7a9d5a4`, `762022f`, `669f998`, `5bad22f`, `db87af2`, `16df3b6`, `239fda1`,
  `78e819f`, `0206c2a`, `819fc09`, `ff210b4`) and corrects the claims they
  moved: an engine model listing is capped at `core.ModelsMax` 1024 entries
  (`core.ModelsMax` in internal/core/truncate.go, enforced in the OpenAI and
  Ollama provider listings and the LM Studio/Lemonade enrichments;
  internal/provider/openai.go, internal/provider/ollama.go; `16df3b6`; M34)
  and probe sampling is pinned at `probeSeed` 0 on the OpenAI completion,
  legacy and default shapes and on Ollama, dropped with temperature on the
  reasoning shape (`probeSeed` in internal/probe/probe.go, `openaiBody` in
  internal/probe/openai.go, `probeOllama` in internal/probe/ollama.go;
  `16df3b6`; M10); the engine `kind` badge folds through `core.SingleLine`
  before shortening so an escape cannot ride the fixed-width cell
  (`kindBadge` in internal/ui/theme.go; `5bad22f`; M2), and `RedactHandler`
  redacts peer addresses in string attributes too — top level, inside a
  group, and bound with `WithAttrs` — through `redactValue`
  (internal/logcfg/logcfg.go; `5bad22f`; M27/M35); a present-but-unreadable
  attribution file (agy indexes, the gemini `.project_root`, kimi
  `state.json` and store listing) is audited once per outage through
  `auditIndexRead` over the `indexReadState` latch capped at
  `maxIndexReads` 256, and a mid-read `/proc` failure in the Linux walk is
  an error rather than a parsed fragment (`auditIndexRead`/`readRootedCapped`
  in agentusage/rooted.go, `procWalk.read` in
  internal/procs/procs_linux.go; `dfaa844`; the agent-watch bullet under
  response readiness); a panic in a background loop is recovered and
  audited rather than crashing bare, on `core.TickWith`
  (internal/core/tick.go) and on the agent watcher
  (`Watcher.Run` in agentusage/watcher.go) alike, with `http.ErrAbortHandler`
  re-panicked at both (`e95ca50`; M60); the startup probe wave an armed
  `--probe` ticker is owed is recorded on a poll and paid on the tick
  (`ArmStartupProbe`/`probePend` in internal/collector/collector.go,
  `health.go` and `probe.go`; `b57f1cd`; M10) and `schema help` filters to
  the `help` command the spec lists rather than answering help
  (`runSchema` in cmd/toktop/schema.go; `b57f1cd`; M56); a refused,
  stopped or not-yet-answering dashboard says so in the window title and
  in `feedBadge`/`staleNote` rather than freezing on the last frame
  (`windowTitle`/`titleCmd`/`snapClosedMsg` in internal/ui/ui.go,
  `feedBadge`/`staleNote` in internal/ui/feed.go; `0d3a39e`, `ff210b4`;
  M2's render side, B2); `spanMillis` saturates at the largest millisecond
  count rather than wrapping negative near `math.MaxInt64`
  (`spanMillis` in internal/ui/json.go; `239fda1`; M9); NFC identity keys
  widen past provider keys to the probe ordering and the via-engine label
  (`ProbeCmp` and the `Summarize` via-engine fold over `CanonicalAgent`,
  internal/core/core.go, internal/core/agents.go; `bead5f9`; M57); the
  site preflight refuses a half-credential before taking the deploy lock
  (`SITE_GUARD` in the Makefile, pinned by `check-site-tools`; `107520a`;
  entry point 13, gap 7, M20 — the earlier "either alone suffices" text
  below that this pass corrects is superseded where it stands); the
  Makefile `SHELL` resolves `bash` through `PATH` rather than the literal
  `/bin/bash`, a host with no such file keeping working recipes
  (Makefile, `SHELL := bash`; `0206c2a` — `CONTRIBUTING.md` still names
  the literal path, a docs nit outside this file's scope);
  `check-changelog-covers` refuses a shallow clone instead of passing
  over a range it cannot measure, with `ALLOW_SHALLOW=1` the named
  override (Makefile, `check-changelog-covers`; `762022f`; M20), and
  `make test-alloc` gates the allocation budgets on the uninstrumented
  allocator in CI and in `make ci` (Makefile, `test-alloc`;
  .github/workflows/ci.yml; `669f998`; M20); `EnableOpenCodeDB` now
  applies in either direction on the next poll
  (`agentusage/source.go`; `819fc09`); `platformDataDir` is the empty
  POSIX stub on `!windows && sqlite` builds and the absolute-only
  `%LOCALAPPDATA%`/`%APPDATA%` probe on Windows
  (agentusage/userdatadir_notwindows.go, agentusage/userdatadir_windows.go;
  `78e819f`); `TOKTOP_SCREENSHOT_FONT` is pinned by the screenshot gate
  itself when no Meslo face is installed, so no font is fetched and the
  gate skips only with no monospace face at all (`screenshotEnv` in
  internal/repogate/screenshot_test.go; `17a88ff`; entry point 3);
  fuzz targets gained for sysfs parsing, CLI argv/output scans and the
  ssh restore path (`5ad6cf9`, `7a9d5a4`; mapped under the mitigations
  they cover); and recorders were renamed to `feedBadge`/`staleNote` and
  `snapClosedMsg` with no surface change elsewhere (`db87af2`). No risk
  changed rank: none adds a listener, a credential path, or a privilege
  transition — the probe wave is a generation the `--probe` operator
  already billed for, now fired on time, and the half-credential refusal
  narrows a deploy preflight that used to pass. `SECURITY.md` was
  re-read: its no-contact, checksums-only-updater and `attest` claims
  still hold (M18); no commit since touched `internal/selfupdate`.
- **Last reviewed (superseded):** 2026-12-08, against this commit. This later same-day
  pass records the ten commits landed after the pass below (`b38e717`,
  `f2c2aa8`, `4f4ee89`, `7ce53fc`, `fdc840f`, `efb87e8`, `3ac42bb`,
  `da1c248`, `3fc47ef`, `080e2e9`) and corrects the claims they moved: HTTP
  error bodies drain for connection reuse on every discard path now
  (`bearer.DrainAndClose` in probe `postJSONKeyed`, provider `get`/`getJSON`/
  `getText` and discovery, selfupdate `Check`/`fetch`; M8), with the
  un-narrowed `DrainAndCloseUpTo` deleted and `DrainDeadline` unexported
  to `drainDeadline` (`fdc840f`); a cwd vendor-CLI hit is refused and a
  hit elsewhere absolutized before caching (`lookup` in
  internal/gpu/run.go, `exec.ErrDot` refused; `3ac42bb`; risk 5, B5, gap 6,
  M33 narrowed); the remote vitals script extracts `PRETTY_NAME` as data
  (`sed`) instead of sourcing `/etc/os-release` in the peer's login shell
  (`vitalsScript` in internal/remote/stats.go, pinned by
  `TestScriptSectionsCoverParser`; `3ac42bb`; M16); span/counter sums
  saturate at their ceilings with negative legs dropped (`agentusage`
  `satAdd`/`satAdd64`, `core.SatAddSpan` capped at `MaxEventSpan`;
  `080e2e9`; M7/M9); a history push at a duplicate instant replaces in
  place (`timedRing.push` in internal/collector/rates.go; `efb87e8`; M9);
  `mergeOutput` honors the FlagSet `--json` value when called with no
  scan args (`jsonFromFlags` in cmd/toktop/output.go; `f2c2aa8`; M56, and
  the post-merge `jsonFlag` fold in main.go is unchanged); Windows
  opencode data dir probes `%LOCALAPPDATA%`/`%APPDATA%` first (`platformDataDir`
  in agentusage/userdatadir_windows.go, `openCodeDBPath`; `4f4ee89`;
  entry point 3); the export-narrowing refactor (`fdc840f`) unexported
  `CollateTag`/`DisplayTag`/`CompareNames` (now `displayTag`/
  `collateTagOnce`/`compareNames`), `LocaleEnvVars` var to func,
  `ClampPctMax`, `HasAgentID`, `AgentAnonymous`, `LossHandler`,
  `NewOllama`/`NewOllamaLabeled`, `OpenAICompat`/`Ollama`, selfupdate
  `ChecksumFor`/`ChecksumListing`/`AssetName`, sysmon `ParseLoadavgBytes`/
  `ParseUptimeBytes`, ui chart helpers -- every renamed symbol corrected
  below (M57 and pass notes); `docs/openapi-site.yaml` `info.version` was
  `0.28.0` at that pass (`b38e717`, pinned against the CHANGELOG by
  `internal/repogate/openapi_test.go`; `0.29.0` since `4eab478`, above);
  dashboard perf (`7ce53fc`) and lint-gate/screenshot (`3fc47ef`) moved no
  security surface. No risk changed rank: none adds a listener, a
  credential path, or a privilege transition. `SECURITY.md` was re-read:
  its no-contact, checksum-only-updater and `attest` claims still hold
  (M18).
- **Last reviewed (superseded):** 2026-12-08, against this commit. This pass records the
  fourteen commits landed after the earlier same-day pass (`a2d5724`,
  `f8731b9`, `fa6be59`, `f519273`, `50cc162`, `a4f9e0f`, `8839d9b`, `c7ee205`,
  `e42a7b0`, `112252e`, `48c287c`, `6c0d47a`, `650add6`, `778f3d2`) and corrects
  the claims they moved: an ingest body deadline is now dated on arrival
  against the wall clock and the virtual clock moved only at the end
  (`progressBody`; M39), so a sender that sets the clock cannot extend its
  own deadline; path matching is on the escaped path (`escapedPath`,
  `lookupEndpoint`) and a sender stamp's `t`/`z` is accepted in either case
  (`upperStampSeparators`; M4, M5); a probe wave replayed into the same
  `(At, Addr, Model)` slot replaces in place rather than duplicating
  (`AppendUniqueSorted`, `SameProbe`; M9); an unknown KV reading is omitted
  rather than rendered as `0` (`HasKV`; M9, and the JSON report schema is
  2, not 1); `--json=false` folds by effective last value and a
  `<name>=false` spelling of `--help`/`--version` is honored or refused as
  a value, never served as help (`dropFalseBoolFlags`, `boolFlagForm`,
  `isHelpArg`; M56); an unknown subcommand flag is named rather than read
  as a target (`unknownFlagIn`, `flagToken`; M56); the display locale now
  honors `LC_NUMERIC`/`LC_COLLATE` over `LC_ALL`/`LANG` (`NumericTag`,
  `CollateTag`, `displayTagFromEnvCategory`), and `--help`/README now
  name the whole set (M57; known gap 9 closed for the display locale); a failed
  site rollback can be retried because its displaced record is put back
  (`SITE_ROLLED_BACK`; M12, M18, B5, gap 7); every license file a linked
  module ships reaches the published licenses asset, not only the first
  match (`LICENSE_FILES`; M42); the `require-encoders` gate pins the two
  image encoders' job assignment (`magick` P6 must decode, `avifenc` the
  AVIF path; Makefile, `require-encoders`); the site Worker declares its
  conditional `304`/`410` behavior and 405 envelope in
  docs/openapi-site.yaml (already in site/worker.js; no new route), and the
  microcopy commit (`650add6`) moved no security surface. The site
  deploy/rollback records are still pinned against the Makefile by
  `check-site-records`/`check-site-rollback-states`, and the `wrangler@`
  deploy lines below are unchanged. No risk changed rank: none adds a
  listener, a credential path, or a privilege transition.
  `SECURITY.md` was re-read: its no-contact, checksum-only-updater and
  `attest` claims still hold (M18). One baseline test defect recorded:
  `TestMergeOutputConflicts` (`cmd/toktop/output_test.go`) set presence
  without the effective `jsonOut` value and failed under `a4f9e0f`; the
  fixture now sets both halves.
- **Last reviewed (superseded):** 2026-12-07, against this commit. This pass records the
  fifteen commits landed after the earlier same-day CLI Spec pass and
  corrects the claims they moved: repeated trailing `--output` conflicts are
  restated by the one scan (`scanOutputFlags`, `absorbOutput`, `mergeOutput`
  in cmd/toktop/output.go) and a `--plain` replaced by JSON off-terminal is
  newly named (`warnIgnoredOutput`, cmd/toktop/validate.go), both under
  M56; the localhost ruling is now one fold on all three parsers
  (`localHost`, `loopbackHostGuard`, `loopbackPort`; M45 and M57); a stale
  lock breaks only when its holder is not alive (`holderAlive`, `pidAlive`),
  so a forward clock step cannot put two holders in the section at once
  (M52, B8); site deploy/rollback state lives under `.toktop-site/`, outside
  `dist/` (`SITE_STATE`, entry point 13), and `check-site-tools` now also
  pins a Cloudflare credential check before the deploy lock (M20); probe
  streams drain to a deadline and the probe shape memo is bounded
  (`DrainAndCloseCtx`/`drainDeadline`, `shapeMemoMax`; M8 and M10), demo
  probe catch-up is bounded (`maxProbeCatchUp`), and per-provider maps are
  pruned (`pruneStaleKeys`, M58); subprocess stdout caps converged on
  `core.CappedWriter` (`NewCappedWriter`, `errOutputTooLarge`) under M33.
  `x/crypto` is now
  v0.58.0: `SupportedAlgorithms` still omits `ssh-rsa` and DSA, and now also
  admits ML-DSA host keys (M13). `SECURITY.md` was re-read: its no-contact,
  no-support-matrix, `--repo`/`--check`, checksum-only updater and `attest`
  claims hold as written. This pass also closes drift the post-2026-10-02
  code introduced after the earlier same-day pass was written, and corrects
  one claim that pass got wrong: the cross-process lock no longer runs work
  unlocked when it cannot be created — `ed86ab38` made `lockfile.With` fail
  the work closed (the `!os.IsExist(cerr)` branch returns
  `cannot take the lock at ...`, pinned by
  `TestWithFailsWhenTheLockCannotBeCreated`), so risk 6 is reframed, the B8
  tampering paragraph and M12/M52 rewritten, and gap 12 deleted.
  `f17f9837` added the live-holder guard on the stale break itself: a lock
  past `Stale` is broken only when the pid in its token is not a running
  process (`holderAlive`/`pidAlive` — Unix signal 0, Windows
  `PROCESS_QUERY_LIMITED_INFORMATION` plus `STILL_ACTIVE`, any doubt reading
  as alive) and only once the removal and its directory flush both succeed
  (`breakErr`); own pid and unparsable tokens fall back to the age rule.
  Also recorded: tool paths pinned absolute so a planted `$PATH`/`$PWD`
  binary is not executed (`/bin/ps`, `/usr/sbin/system_profiler`,
  `/usr/sbin/ioreg`, `/bin/ps`+`/usr/sbin/lsof` in agentusage, Windows shell
  resolved via `LookPath`+`filepath.Abs` with `exec.ErrDot` refused;
  `ed86ab38`, gap 6 narrowed); the probe drains are time-bounded
  (`DrainAndCloseCtx`, `drainDeadline` 1s, `bac32e57`) and the OpenAI shape
  memo capped at `shapeMemoMax` 64 with oldest-first eviction (M10); the
  loopback rulings unified — trailing dot and `.localhost` suffix accepted,
  ASCII-fold over NFC — across the ingest host guard, `endpoints.localHost`
  and the collector process lookup (`loopbackPort`, `2050f8b2`, M45); NFC
  identity so one engine spelled in NFC and NFD is one provider key, one
  dial target and one watch root (`providerKey`, `remote.foldHost`,
  `uniqueRoots`/`parseAdd`, `ad0feae3`); vendor-tool stdout unified on
  `core.CappedWriter` (`9c53e310`, M33) and collector per-provider state
  pruned to the live provider set (`pruneStaleKeys`, M58). The site state
  directory (`.toktop-site/`, outside `dist/`), the
  `CLOUDFLARE_API_TOKEN|CLOUDFLARE_ACCOUNT_ID` deploy preflight (a
  half-credential in either direction refuses since `107520a`) and the
  Python `--require-hashes` pin gate
  (`371449b2`, `875c0d64`, `6f1f52cb`) are recorded under entry point 13 /
  gap 7 and M20. No risk changed rank except risk 6, whose
  unlocked-fallback half is closed; the residual is a bounded planted-lock
  denial with no audit line. None of these adds a listener, a credential
  path, or a privilege transition, and the schema document is this binary's
  own description, read from no config. SECURITY.md needed no correction:
  its checksums-only and no-contact claims still hold (M18). Earlier passes
  stand as written below, except where this pass corrects them.
- **Last reviewed:** 2026-12-07, against this commit (earlier pass). This pass records the
  CLI Spec surface the 2026-10-02 model predates: the `schema`, `snapshot`
  and `dashboard` subcommands and the `-o`/`--output`/`--json` selection
  before and after the command word (entry point 2, M56), the TTY refusal's
  exit 4 (`exitTTYRequired`) and the JSON error envelope with codes 1/2/4/130
  (`reportError`, `usageFail`, `usageError`, M56), and corrected the stale
  claim that `help`/`version` accept arbitrary trailing arguments (they
  refuse extras; `rejectExtraMode` in cmd/toktop/help.go). It also records
  four controls the code gained after 2026-10-02 with no model entry: the
  ASCII fold and ill-formed-UTF-8 clamp beyond the host guard (M57), the
  serialized shared decoder, shape memo, collector-clocked provider version
  windows and per-run map pruning (M58), the durable staging/lock unlinks and
  rollback flushes (M59, extending M12/M52), and the `wrap` write-deadline
  arm-and-clear on every ingest answer (M4). No risk changed rank: none of
  these adds a listener, a credential path, or a privilege transition, and
  the schema document is this binary's own description, read from no config.
  Earlier passes stand as written below.
- **Last reviewed (superseded):** 2026-10-02, against this commit. Every constant, cap,
  route, flag and environment variable this file names was re-read in the
  code, and every symbol was checked for existence: the bounds (`maxInFlightEvents`
  64, `maxHeaderBytes` 16 KiB, `maxReportedName` 64, `ModelNameMax` 256,
  `maxLineBytes` 8 MiB, `maxDefinitionsBytes` 8 MiB, `jsonBodyMax` 4 MiB,
  `textCap` 8 MiB, `bearer.DrainCap` 64 KiB, `maxToolOutput` 1 MiB,
  `maxAssetBytes` 256 MiB, `maxChecksumsArchive` 1 MiB,
  `maxChecksumsDecoded` 2 MiB, `maxChecksumsListing` 1 MiB,
  `AgentHistoryLen` 512, `ProbeHistoryLen` 128,
  `maxSaneTokens` 1<<40, `SnippetCap` 256, `maxEvalDuration` 24h,
  `maxEventSkew` 2m, `maxTurnMs` `math.MaxInt64`/ms,
  `zstdMaxFrameBytes` 8 MiB, `forwardAcceptRetryMax` 5 s), the self-update
  gate (`ValidateRepo`, `githubRedirect`, `TrustedReleaseURL`), the host
  guard (`loopbackHostGuard`), the HSTS header the site sets on every response,
  and the risk table below each hold as written. No risk changed rank. This
  pass corrected one claim the code had moved under: the site page carries an
  inline `<script>` since commit 11c9820b and the Worker policy now carries
  `script-src` naming it by hash, where the model recorded the served page as
  scriptless. It names the site as boundary B9 (internet -> Worker, page ->
  visitor browser), adds the threat it opens and M54 as the control that
  closes it, and records the workflow shell gate `make check-workflow-shell`
  under M20, which the model did not have. The
  previously highest-ranked risks were re-read against
  `internal/ingest/middleware.go`, `internal/selfupdate/`, and
  `.github/workflows/release.yml` rather than carried from the last pass.
- **Last drift sweep (same date, later pass):** every symbol in backticks was
  resolved against the Go tree, the Worker, the Makefile and both workflows,
  and every line citation was resolved against the file it names. Seven
  citations had rotted and now name the symbol instead, which is the rule
  the maintenance section already set for churning files: the subcommand
  switch in `runMain` (cmd/toktop/main.go, cited as a line range that
  17a393d2 moved), the `remote.ParseTargets` call, the `ParseTargets` dedup
  key and `Forward`'s `c.forwards` reuse in M33, `closeListeners` in
  entry point 6 (it lives in internal/remote/forward.go, not client.go, and
  `watchClose` is the unattended-drop site `Close` is not), the
  `attachLog` call sites in cmd/toktop/attach.go, and
  `ModelNameMax`/`ModelName` in M34. Two names were
  renamed by ac2f5f45 and the file still carried the old spellings:
  `maxTurnMS` is `maxTurnMs` (M43) and the site's method-not-allowed template
  is `notAllowedMessage` over `ALLOWED_METHODS`, not `methodNotAllowed`
  (B9). The risk table is unchanged: no entry point, boundary, asset or rank
  moved. Two claims the code had already contradicted were checked and hold
  as written rather than being corrected: the checksums bounds are three
  separate caps, not the two B5's DoS bullet names (M18's "2 MiB
  decompressed" is the archive, with the listing itself held at 1 MiB), and
  `maxTurnMs` bounds the turn span to what converts to a `time.Duration`
  rather than to a wall-clock ceiling.
- **Last drift sweep (same date, third pass):** three commits landed after the
  sweep above and all three are recorded here rather than left for the next
  reader. 88c45c5c bounded the shell-probe fallback's ports, so the gap this
  file carried for it is closed and the gaps below it are renumbered; M22 now
  names the one helper (`usablePort`) both discovery parsers collapse onto.
  2c4ec1ad put `applyTo`'s pre-download recovery under `lockInstall`, so the
  install section covers the read of the installed path as well as the write
  to it, and M52 and B8 say so. 3e09e5ee added the probe refusal gate, which
  was a control the code had and the model did not: it is M55, and B2 names
  the measurement it keeps out of the pane. No risk changed rank and no entry
  point or boundary moved.
- **Owner:** none assigned in this repository
- **Review cadence:** none scheduled organizationally; re-run whenever an entry
  point, auth path, or bind default changes

Scope: the `toktop` CLI (single static Go binary), its self-update channel,
the in-repo `agentusage` readers the binary compiles in, the public site
Worker at site/worker.js, and deployment artifacts in this repository
(GitHub Actions workflows, Makefile release targets). Out of scope: the
`gauntlet` tool that also imports `agentusage`
(internal/agentwatch/ consumes it here).

## Risk-ranked summary

| # | Risk | Boundary | Where | State |
|---|------|----------|-------|-------|
| 1 | Ingest endpoint accepts unauthenticated events from any local process (any network peer if bound non-loopback via `--ingest`); forged telemetry renders as real agents | local processes -> ingest, network -> ingest | internal/ingest/post.go, internal/ingest/middleware.go, cmd/toktop/main.go | No authentication; both browser sender classes refused (cross-origin by M21, DNS rebinding by M45), plus DoS, injection, mixed-script names, and timestamp forgery mitigated (M3-M7, M21, M26, M30, M45) |
| 2 | Trust-on-first-use accepts a first-contact MITM by design; only key *changes* are refused | operator -> ssh target | internal/remote/knownhosts.go | Documented residual risk (README "Auth" section) |
| 3 | Self-update installs whatever binary the named GitHub repo published: integrity rests on the release's own checksums.txt over TLS, and nothing in the updater reads the provenance attestation | runtime -> update channel | internal/selfupdate/release.go, internal/selfupdate/checksum.go, internal/selfupdate/install.go, .github/workflows/release.yml | Checksum + size + GitHub-host URL verification present; owner/name validated (M18); a SLSA provenance entry per published file exists in the transparency log (release.yml, `attest` job) but the updater does not read it |
| 4 | SSH engine relays bind loopback listeners (`127.0.0.1:0`); any local process can reach the remote engines those listeners front | local processes -> remote engines | internal/remote/client.go | Bound loopback-only; no listener auth |
| 5 | Hot-reload re-execs whatever binary occupies the exe path when its identity changes (Unix); PATH-based vendor CLI lookup executes tools from `$PATH` | build -> runtime, host -> process | internal/selfreload/exec_notwindows.go; internal/gpu/run.go | Windows Restart does not exec (exec_windows.go); `--no-hot-reload` exists; fixed system tools are named by absolute path (`/bin/ps`, `/usr/sbin/system_profiler`, `/usr/sbin/ioreg`, agentusage `/bin/ps`+`/usr/sbin/lsof`, Windows shell `exec.LookPath`+`filepath.Abs` with `exec.ErrDot` refused) so a planted `$PATH`/`$PWD` binary is not run ( `ed86ab38`; vendor CLIs resolve through `lookPath` but since `3ac42bb` a cwd hit (`exec.ErrDot`) is refused and any other hit is absolutized before caching in `lookup`, internal/gpu/run.go, so a plant in the launch directory is not run and a cached bare name cannot re-resolve in a later cwd) |
| 6 | A planted or orphaned lock file stalls the guarded read-modify-write, but only within bounds: the waiter gives up at its wait (5s), the lock is breakable past its stale age (1 minute) **only when the pid it names is not running**, and a lock that cannot be created at all now fails the work closed instead of running it unlocked | host filesystem -> toktop, toktop -> toktop (other process) | internal/lockfile/lockfile.go, `With`/`holderAlive`/`pidAlive`; internal/lockfile/unlink.go, `removeIfStillLockedTo`/`removeIfStale`; internal/remote/knownhosts.go, `lockStore`; internal/selfupdate/install.go, `lockInstall` | Lock is 0600, exclusive-create and fail-closed (`ed86ab38`; the former unlocked fallback is resolved, see below); stale breaks require age past `Stale` **and** a dead named pid, with any doubt (`EPERM`, unreadable token, own pid) falling back to age alone (`f17f9837`); a failed break reports its removal/flush error (`breakErr`) instead of spinning or blaming a peer; release and stale break remove only the file they claimed by rename, so neither can delete a peer's fresh lock when the name is rebound between judge and remove (`21c3759`; M52, B8). Residual: a planted lock is a bounded denial (wait + stale age), and neither caller audits lock waits, breaks or give-ups (response readiness); the in-process registries behind both locks evict idle paths on release since `a4ba41b` (`acquireInProcess`/`acquireStoreMutex`; M52), so the tables themselves are no longer an unbounded in-process denial surface |
| 7 | Low: ingest poisoning cannot be reconstructed from retained payloads; raising the log floor also hides successful submissions | B1, response readiness | internal/ingest/middleware.go; internal/collector/collector.go | Request metadata logs at info by default; warn/error suppress successes. No authenticated sender identity, and no durable event store |
| 8 | Low: the public site serves script in the only origin a stranger can reach, so the page is no longer inert; the page is a constant and no request value reaches it, which makes this an exposure to a future edit rather than a live hole, and the deploy credential is the way in | internet -> site Worker, page -> visitor browser | site/worker.js, `SCRIPT_HASH` and `SECURITY_HEADERS`; site/wrangler.jsonc; Makefile, `site-deploy` | One script, admitted by a hash recomputed against the served page in `site/worker.test.js` (M54); GET/HEAD only; the deploy runs from a developer shell with ambient Cloudflare credentials (gap 7) |

Resolved since 2026-08-25: the previous ranking's "bearer token sent to every
probed endpoint" is closed by origin-scoped token application
(commit 21e3feb); see mitigations M1. The previous claim that `--repo` is
interpolated into the GitHub API path with no owner/name check is closed by
`ValidateRepo` (release.go, called from `Check` and from
`toktop update` at cmd/toktop/update.go). Resolved 2026-12-07: the unlocked
lock fallback is closed by `ed86ab38` (fail closed, `lockfile.With`) and the
forward-clock-step stale break by `f17f9837` (`holderAlive`/`pidAlive`); see
risk 6 and M52 — the former gap 12 is deleted, not renumbered. Nothing in this table is
demonstrated by attacking anything; every claim cites code read at review time.

## Assets

What is worth stealing, corrupting, or denying:

- **Engine credentials**: one process-wide bearer token
  (internal/bearer/bearer.go), sourced from `--bearer`,
  `OMNIROUTE_API_KEY`, or `TOKTOP_BEARER` (`resolveBearer`,
  cmd/toktop/validate.go, called from `main` in cmd/toktop/main.go and from
  `logActiveConfig` in cmd/toktop/config.go). Grants API access
  to gateways like OmniRoute.
- **GitHub credential**: optional `GITHUB_TOKEN`, read from the environment
  during `toktop update` (`GH_TOKEN`, the name `gh` reads, as fallback;
  `GITHUB_TOKEN` wins), and sent only to api.github.com
  (internal/selfupdate/release.go). Rate-limit relief, not a secret
  with broad scope, but it leaves the host on every update check that sets it.
- **SSH credentials**: private keys read from `--ssh-key`, the
  `IdentityFile` lines of `~/.ssh/config`, or the fixed default set
  `~/.ssh/id_ed25519`, `~/.ssh/id_ecdsa`, `~/.ssh/id_rsa` (a list, not a
  glob; `defaultKeyPaths` in internal/remote/auth.go, walked in `authMethods`,
  and the `IdentityFile` override parsed beside it, internal/remote/target.go),
  the ssh-agent
  socket (`agentSock` and the platform dial in auth_notwindows.go /
  auth_windows.go, both bounded by `agentDialTimeout` 2s, auth.go), and the
  password
  from `TOKTOP_SSH_PASSWORD` or the terminal prompt (auth.go).
  Three `~/.ssh/config` values are read differently from ssh and say so in
  the audit log rather than passing silently: `Include` is not followed, so a
  Host block in an included file never steers anything;
  `IdentityFile none` drops the default key set above (`NoIdentityFiles`,
  target.go, applied in `authMethods`); and a relative `IdentityFile`
  resolves against the working directory, so the identity offered depends on
  where the run was started.
- **Host-key pin store**: `$XDG_CONFIG_HOME/toktop/known_hosts` when that
  variable is set, otherwise `os.UserConfigDir()/toktop/known_hosts`
  (`defaultKnownHostsPath`, internal/remote/knownhosts.go). The env var is
  read first on every platform, so on macOS and Windows it widens the store's
  location past what `UserConfigDir` would pick. This is the only state toktop
  keeps across runs and every write to it leaves a copy of the store at
  `known_hosts.bak` beside it (`writeBackup`, internal/remote/knownhosts.go).
  A copy that is missing, damaged, older than the store, or missing pins
  the store holds is rewritten from the store on the next run and logged
  (`checkStoreCopy` over `staleStoreCopy`, stale by pin content since
  `fb27146`, not mtime), so a copy
  write that failed once does not leave the store unprotected for as long as
  nobody noticed. The whole pass runs at startup rather than on a connect
  (`settleStore`, reached from `remote.CheckStore` which `cmd/toktop` calls
  on the dashboard path, since `0bcb94e` on every version answer
  (`versionStatusMode`/`settleStoreOnVersion`, cmd/toktop/main.go -- top-level,
  `version` subcommand and both `update` spellings, pinned by
  `TestVersionSettlesThePinStore` in cmd/toktop/version_settle_test.go) and,
  since `2575f7b`, before the `update` check/install fetch (`runUpdateMode`,
  cmd/toktop/update.go, pinned by `TestUpdateSettlesThePinStore`), so
  the RECOVERY.md restore step ending in `toktop --version` settles; help,
  completion and schema stay store-free and promise no config read): it ran
  only on a connect before, so a run that only attached
  to http:// endpoints, ran `--demo`, or did a local `--once` left a store
  whose only backup was missing or damaged exactly as it found it, silently,
  for the whole run -- the wrong place to learn the store is unprotected,
  since the run that finds that out is not the run that uses the store. The copies stand in for the store only where the store is
  missing *because a write did not finish*: `readKnownHosts` consults them
  only when `interruptedWrite` finds a leftover staging file
  (`knownHostsTempPrefix`) or a displaced copy beside the store, and
  `restoreStore` rewrites the store from whichever copy is freshest under the
  same condition, and a recovery that finds the fresher copy damaged falls
  back to the next copy that parses rather than failing with a usable copy
  beside the store (`readKnownHosts`). Two windows leave those marks: a kill between creating the
  temporary and renaming it over the store, and a kill between the two
  renames `replaceFile` makes on Windows. Their presence is what tells the
  two cases apart: the backup exists on every
  write, so its presence alone proves nothing, and a store an operator deleted
  by hand must read as "nothing pinned" rather than be silently undone into
  the key they just rejected. Deleting the store is therefore the re-pin
  gesture, and the next connect re-TOFUs against whatever the host presents
  then. A restore spends the marks it acted on (`clearInterruptedWrite`):
  they are the evidence of a loss that has been repaired, and a mark left in
  place would keep the next deletion from being a re-pin for as long as it
  survived. A mark that restore cannot delete is now reported for the same
  reason (`clearInterruptedWrite`, a warn naming the path): it is the file the
  re-pin gesture keys on, so a leftover one outlives the repair as a state the
  operator has to clear by hand. Whether the store write could be made durable
  is likewise reported rather than assumed: a flush the directory refuses
  fails the write (`syncStoreDir`), the bytes are left in place, and the copy
  that could not be refreshed stays the warning it has always been
  (`writeBackup`). A truncated or emptied store is a different state again
  and still fails the read loudly rather than re-trusting every host. The
  copies share
  the store's directory, so they recover a store lost, emptied or overwritten
  inside it, not a config directory that is gone: backing the directory up is
  the operator's half, and a store lost with its directory and no marks beside
  it is a manual repair. The same interrupted-write window in the self-update
  leaves the installed binary under `.old`, which the next install restores
  before replacing it (internal/selfupdate/install.go, `restoreDisplaced`);
  that restore now refuses to act on a `Stat` that failed for a reason other
  than absence, since a permission error or an immutable entry says nothing
  about what the install path holds and renaming over it would replace a binary
  nobody had read. The documented operator backup of the store is built
  under a staging name and renamed into place with a timestamped archive
  name, and its verify runs to the end or fails (`420e964`; docs/RECOVERY.md),
  so a backup interrupted mid-build cannot read as complete. `make install`
  on Windows makes the same displacement before renaming the new image in
  and restores it on failure (`7451e5b`; internal/selfupdate/install.go,
  `installDisplacing`).
  [RECOVERY.md](RECOVERY.md) is the
  operational half: the state inventory, the RPO and RTO, and the restore
  and its verification.
- **The two cross-process locks**, each a 0600 file created exclusively beside
  the file it protects: `known_hosts.lock` in the store's directory
  (`storeLockSuffix`, internal/remote/knownhosts.go, taken by `lockStore`) and
  `<binary>.lock` beside the installed executable (`installLockSuffix`,
  internal/selfupdate/install.go, taken by `lockInstall`). Neither carries
  anything a reader wants, but each is a gate over a read-modify-write, so a
  same-user process that can hold or pre-create one changes what the gate
  protects: holding it past `storeLockWait` 5s or `installLockWait` 5s makes
  every other toktop give up, and leaving a file there is indistinguishable to
  a waiter from a lock a live process holds. The lock is not a claim about the
  holder, which is why a release removes it only while the file still carries
  that acquisition's own token (`removeIfStillLockedTo`, internal/lockfile/unlink.go, `21c3759`), claimed by rename so no read-then-remove gap hands a peer's fresh lock to the releaser, and
  why a lock that cannot be read is treated as held rather than as free. The
  install lock sits in the binary's own directory, so it inherits that
  directory's permissions rather than the 0700 the store's directory is given
  (`os.MkdirAll(filepath.Dir(lock), 0o700)` in `lockStore`); a
  group- or world-writable install directory is a directory whose lock any
  local process can hold. A lock that cannot be created fails the guarded
  work closed (M52), so this buys a bounded denial, not an unsynchronized
  write.
- **Binary integrity**: the running executable is replaceable by design twice
  over: hot-reload on Unix (internal/selfreload/exec_notwindows.go) and
  `toktop update` (cmd/toktop/update.go). Whoever controls either channel
  controls code execution as the user.
- **Dashboard integrity**: what the operator sees drives triage decisions.
  Poisoned rows are the main prize of the ingest endpoint.
- **The public site and the download path it carries**: the marketing page is
  the one asset here a stranger can reach, and it is where the install command
  and the release link live, so tampering with it is a supply-chain attack
  delivered by a browser. It became script-bearing in commit 11c9820b, which
  is what makes the origin worth protecting and not only the bytes it serves
  (B9, M54).
- **Operator terminal integrity**: toktop renders attacker-shaped text
  (engine model names, remote vitals, event fields) into a TTY; escape-sequence
  injection would hijack clipboard, cursor, or title.
- **Agent session stores** (only with `--agents`): JSONL transcripts under
  agent home dirs. The default set is wider than this file previously named:
  claude (`~/.claude/projects`, the `claude` entry of the built-in
  definitions map, agentusage/registry.go), codex
  (`~/.codex/sessions`, the `codex` entry beside it), qwen
  (`~/.qwen/projects`), copilot (`~/.copilot/session-state`), kimi
  (`~/.kimi-code/sessions`, one directory per working directory, derived from
  the SHA-256 of its path rather than walked, agentusage/kimi.go), gemini
  (`~/.gemini/tmp`, the project named by `.project_root`), grok
  (`~/.grok/sessions/<encoded cwd>/<id>/updates.jsonl`, the turn_completed
  record), agy
  (`~/.gemini/antigravity-cli/brain/<id>/.../transcript.jsonl`, workspace
  from `history.jsonl` or `cache/last_conversations.json`, only steps that
  carry token counts), clanker
  (its token log inside the repository it runs in, the `clanker` entry,
  agentusage/registry.go), and
  microagent (`~/.microagent/sessions/<unix-ns>.jsonl`, one record per model
  response carrying that response's counters, the directory it ran in, and
  its `elapsed_ms`, agentusage/microagent.go), and
  the built-in pi, prime-agent, feynman, and omp definitions
  (`~/.pi/agent/sessions`, `~/.prime/agent/sessions`, `~/.feynman/sessions`,
  `~/.omp/agent/sessions`), cursor-agent
  (`~/.cursor/projects/<project>/agent-transcripts`, only lines that carry
  token counts), and kimi
  (`~/.kimi-code/sessions`, agentusage/kimi.go, the default store literal in `kimiStore` 87, relocated by
  `KIMI_CODE_HOME` when that names an absolute path, agentusage/kimi.go, `kimiStore` 88). Beyond plain JSONL, dsh's default
  `session.v<N>.jsonl.zstd` (concatenated zstd frames, agentusage/dsh.go)
  and the same records under `~/.dsh-native/sessions`,
  crush's project database `.crush/crush.db`
  (agentusage/crush_sqlite.go, gated by the `sqlite` build tag and
  no extra flag), and opencode's `~/.local/share/opencode/opencode.db` or
  `$XDG_DATA_HOME/opencode/opencode.db` (on Windows the platform data dir
  `%LOCALAPPDATA%`/`%APPDATA%` is probed first, `platformDataDir` in
  agentusage/userdatadir_windows.go, `4f4ee89`; agentusage/opencode_sqlite.go,
  gated by `--opencode-db`, on by default with `--agents` and disabled with
  `--opencode-db=false`); `OPENCODE_DB` may name another database. OpenCode 2
  assistant messages and title/compaction usage events are read with the same
  directory and time bounds. Contents are token counts and working-directory
  paths, not prompt text, but they are still the operator's local session
  metadata. The zstd decoder is a parser of untrusted bytes from a writable
  agent store; frame size is capped (`zstdMaxFrameBytes`) and decompressed
  output is capped (`WithDecoderMaxMemory`).
- **Remote engine access via loopback relays**: any local process that finds
  the ephemeral listeners can send traffic to the remote engines the ssh
  session discovered (client.go). Typical engines on those hosts
  authenticate nothing.
- **Monitoring availability**: the dashboard session itself (low value, bounded
  blast radius).
- **Information disclosure via display**: remote host CPU/OS/kernel/GPU
  inventory, engine/model lists, and agent working directories (last two path
  components in event notes, `core.ShortDir` resolved once per tracked process
  into `dirNote` at discovery, internal/agentwatch/discover.go) appear
  on screen and in scrollback; screen shares and captures leak them. The note a
  sample carries is folded through `core.SingleLine` and `core.RedactHome`
  before it is stored (`core.ClampField(core.RedactHome(core.SingleLine(note)))`
  on the `Note:` field, internal/agentwatch/report.go), so a home prefix in
  those components does not become the note either. The `--once --json`
  report carries the same fields to a machine consumer, where the sanitization
  and redaction of the display path are the only ones in force: what the
  script does with them next is its own boundary, not this program's
  (gap 9).
- **Diagnostic log lines**: stderr is what the operator pastes into issues
  and bug reports, so anything reaching it is an operator-to-third-party
  disclosure. The process logger folds the home directory out of every
  message and string attribute, and the ingest audit line names a peer only
  as `loopback:<port>` (M35); the fields left are the ones a useful report
  needs. Since the ssh, engine-state and attach audit lines joined this
  stream, the same paste carries the destinations rather than the operator's
  own account: an ssh `target` is written as the host alone
  (`Target.LogHost`, internal/remote/target.go, at every audit call site in
  client.go and cmd/toktop/attach.go), with the account dropped from the
  error texts the transport prefixes with the target as well
  (`Target.RedactUser`, target.go); the account is a login that names
  a person on the host rather than a port to check, and `user@host` is not a
  path under `$HOME`, so the home fold does not reach it. What is left on
  those lines is an engine `addr` (a `--add` URL, a scanned port,
  `host:port` for a remote engine, written by `logChanges` in
  internal/collector/health.go, and internal/collector/probe.go),
  which is an infrastructure name the operator typed or the run discovered,
  and no control in the table removes it.

## Entry points

Every externally reachable input, with its code location:

1. **Ingest HTTP server** (on by default): `POST /v1/events` (single JSON or a
   stream of them — NDJSON is the usual form, but the body is a JSON value
   stream and any JSON whitespace separates two objects, so no separator is
   required), `GET`/`HEAD /healthz`
   (internal/ingest/server.go; routes registered from the endpoint table at
   `ingestEndpoints`, endpoints.go, the 405 `Allow` header names `GET, HEAD` at
   the method guard). The one pathless exception is an asterisk-form
   `OPTIONS *`, which names no path for any operation to declare: net/http
   answers it itself before any handler here runs, with a bare `200` and no
   `Allow`, `Cache-Control` or `X-Request-Id` (`d7eacbc`; docs/openapi.yaml
   server description, pinned by `TestAsteriskOptionsIsTheRuntimesBare200`
   in internal/ingest/openapi_runtime400_test.go), so a probe reading one
   for the methods this port takes learns nothing and has to ask a served
   path instead. The health route is a
   load report, not a bare liveness probe: it answers 503 with a
   `degraded: N/64 event streams in flight` line and the same
   `Retry-After` a refused POST carries while every decode slot is held
   (`handleHealth`, health.go), so it cannot report `ok` for an endpoint that
   is accepting nothing. A degraded probe is the one health answer that is
   audited: `auditHealth` writes one line on the crossing into saturation and
   one on the way out, so a host whose senders have all stopped posting still
   records that the endpoint is refusing every event (health.go, the
   `healthDegraded` latch in server.go). Binds `127.0.0.1:8420`
   unless `--ingest` says otherwise (cmd/toktop/flags.go); any address is
   accepted, including routable interfaces. An empty `--ingest` is rejected
   (validateIngestAddr, validate.go) because `net.Listen` would treat it as
   `:0` (every interface, ephemeral port), and since `aadbf30` a value
   carrying whitespace anywhere is rejected after the ASCII trim, rather
   than reaching `SplitHostPort` carrying it. A routable bind prints a startup
   warning naming the unauthenticated exposure (`routableBind`,
   cmd/toktop/endpoints.go, called from main.go).
   Runs
   in demo mode too. `--no-ingest` turns it off (main.go).
2. **CLI arguments**: top-level flags including `--bearer` (secret),
   `--ssh-key`, `--add URL` (repeatable), `--ingest ADDR`, `--agents`,
   `--opencode-db`, `--plain`, and the demo-path `--demo`, `--probe`,
   `--interval`, `--frames`, `--seed`, `--origin` (cmd/toktop/flags.go);
   positional `ssh://[user@]host[:port]` targets (interpretArgs / ParseTarget);
   the `update` subcommand with `--check` and `--repo owner/name`
   (cmd/toktop/update.go); and the `help`, `version`, `completion` and
   `schema` subcommands (the subcommand switch at the head of `runMain`,
   cmd/toktop/main.go). `snapshot` on that switch sets `forceOnce` and
   `dashboard` is the no-subcommand live run under its own name, so both
   then parse the top-level flags like `--once` does. The global output
   selection (`-o`/`--output`/`--json`, cmd/toktop/output.go) is peeled
   before the command word (`peelLeadingOutput`), dropped wherever it sits
   after it for the subcommands that parse their own FlagSet
   (`dropOutputFlagsMode`), and merged with the top-level flags
   (`mergeOutput`), whose after-the-word fold is the one shared scan
   (`scanOutputFlags` behind `dropOutputFlagsMode` and `absorbOutput`, so a
   repeated trailing `-o json -o text` conflicts rather than collapsing to
   the FlagSet's last value); a conflicting value there is a usage error in
   the selected format. A `--plain` that a piped `auto` resolves to JSON
   over is named as having no effect (`warnIgnoredOutput`,
   cmd/toktop/validate.go), bare as well as with an explicit `-o json`. `help` and `version` do not accept arbitrary trailing
   arguments: `runHelpMode` and `runVersionMode` (cmd/toktop/help.go) refuse
   an extra argument with `rejectExtraMode`, exit 2 in the selected format;
   a version answer on those paths is not store-free: the top-level
   `--version`, the `version` word and both `update` version spellings print through
   `versionStatusMode` (the text-mode twin `versionStatus` deleted at
   `b27a14d`), which runs `settleStoreOnVersion` -> `remote.CheckStore`
   first (cmd/toktop/main.go, cmd/toktop/help.go, cmd/toktop/update.go;
   `0bcb94e`); the `update` check/install path runs the same pass before
   fetching (`remote.CheckStore` in `runUpdateMode`, cmd/toktop/update.go,
   `2575f7b`, pinned by `TestUpdateSettlesThePinStore`), so the runbook
   restore step in docs/RECOVERY.md settles an interrupted-write store and
   an operator `cp`; help, completion and `schema` stay store-free. Those two subcommands (and `version`) are
   reachable in forwarded form as `toktop --help update` (the
   `f.showHelp` / `f.showVer` branches of the same function). `schema`
   prints the CLI Spec 0.3 document (`runSchema` and `newSchema`,
   cmd/toktop/schema.go): the binary's own command, argument, output-field
   and error table as one JSON object, optionally filtered to one command
   path (`toktop schema snapshot`), reading no config, credentials or
   network, and JSON in every output mode on success. Its declared field
   set is pinned against what the report emits (`cmd/toktop/clispec_test.go`). `completion <bash|zsh|fish>`
   writes a shell script to stdout and nothing to the filesystem
   (`runCompletion` and `completionScript`, cmd/toktop/completion.go): the
   flag list it completes is read out of the live `FlagSet` (`topFlags`),
   not written out, so it cannot name a flag the build does not define, and
   the operator's install is a redirect of a string this repository
   authored. The one input is the shell word, matched against the fixed
   `completionShells` list; anything else is a usage error naming the three
   (the `script, ok := completionScript` branch). A set-but-empty `--ssh-key` is
   rejected with exit 2 rather than falling back to `~/.ssh/config` (M31), and
   an `ssh://` target named more than once attaches once, which also keeps one
   forward per remote port (M33). `--seed` fixes the demo RNG, `--origin`
   pins the instant the simulated timeline starts at so one seed replays byte
   for byte, and both are named as having no effect without `--demo`
   (cmd/toktop/validate.go, `warnIgnoredFlags`, `resolveOrigin` and
   `parseOrigin`; `parseOrigin` accepts RFC3339 or Unix seconds and refuses a
   mistyped instant rather than silently leaving the run on the wall clock, and
   `resolveOrigin` is the gate that calls it only where the flag is read, so a
   stale `--origin` in a shell alias or a wrapper aborts a demo run and not a
   real one);
   demo mode is the one path where the ingest endpoint runs against a
   synthetic recorder; a seeded one-shot without `--origin` is refused at
   parse (`requireSeededOrigin` in cmd/toktop/validate.go), since the
   `--origin` stamp dispatches the seeded replay and a plain `--demo` report
   would read as replayable from its seed alone. `--repo` is checked with
   `ValidateRepo`
   (owner/name only). `--add` rejects non-http(s), missing host, userinfo,
   a query string and a fragment, and refuses the same endpoint twice, since
   two polls of it read as twice the tokens; the query refusal matters twice
   over, because a `?api_key=` value would be a credential in argv readable
   from a process listing and would be echoed whole by the audit log, the
   dashboard and both reports (`validateAddURL` and `parseAdd`,
   cmd/toktop/endpoints.go). An `ssh://` URL that
   embeds a password, path, query, or fragment is rejected at startup
   (internal/remote/target.go), as is a host or user carrying a bidi control,
   zero-width or other format character, tag character or variation selector
   (validTargetField, target.go), which the sanitizer of M2 strips: those
   characters render one string as another, so the trust store, the first-use
   prompt and the host label would name a host other than the one ssh dials.
   A host or user whose first character is a dash is refused by the same
   check (`a01276b`): ssh would read it as its own option -- `-oProxyCommand=`
   beside a dash-led host -- and a config- or env-supplied target is no less
   outside the boundary than a typed one.
   The live dashboard refuses to start when stdout is not a terminal
   (the `!f.once && !term.IsTerminal(...)` guard in `runMain`,
   cmd/toktop/main.go), exiting 4 (`exitTTYRequired`, cmd/toktop/output.go)
   with a `tty_required` error in the selected format; the `dashboard`
   subcommand is the same run and refuses the same way. `snapshot` (the
   `forceOnce` switch case) and `--once` are the non-TTY paths, with the
   JSON report whenever the resolved format is JSON — explicit `--json`/
   `-o json`, or `auto` off a terminal (`resolvedFormat`, output.go) — and
   `--plain` without `--once` is not a third, since the guard reads `--once`
   alone. Failure in JSON mode is the envelope `reportError` writes as the
   last stderr line, `{"error":{"kind":…,"message":…}}`, with exit 2 for
   usage (`exitUsage`), 1 for a runtime failure (`exitFailure`), 4 for
   `tty_required`, and 130 for an interrupted run; the subcommands
   (`help`, `version`, `completion`, `schema`, `update`) report through
   `usageError`/`updateErrMode` in the caller's format rather than printing
   a prose usage screen into a JSON stream (M56).
   `--plain` is the live text report: the same words as `--once --plain`,
   redrawn in place every poll with the alt screen off
   (`cfg.Plain` reaches `runTUI`, which drops `tea.WithAltScreen` for it,
   cmd/toktop/main.go), so a screen reader follows the running dashboard
   rather than one frozen snapshot. It renders through the same
   `PlainTextFrame` as the one-shot report, so it inherits that renderer's
   M2 sanitization rather than adding a fourth path to get wrong; what
   changes is that the operator's terminal now receives the text on every
   poll for as long as the run lives, where the one-shot report is read once
   and often redirected to a file instead.
   The JSON snapshot (an explicit `--json`/`-o json`, or `auto` off a
   terminal, on either the `--once` or the `snapshot` path) is a third rendering of the same
   snapshot: one JSON object on stdout
   (internal/ui/json.go, `JSONFrame` and `jsonReportOf`), read by a
   script rather than by a person. The object publishes its own shape
   revision as `schema` (`jsonReportSchema`, currently 2) beside the `version`
   that names the writing binary, so a consumer can refuse a report whose
   fields it does not know rather than read a removed or renamed one as
   present; the revision moves when a published field changes, and it is a
   shape promise only, not a sanitization claim about the field values
   (gap 9). Every free-form field passes through
   `core.SanitizeText` on the way out, as in the frame and the text report
   (`jsonReportOf`, internal/ui/json.go, M2), so the report is no less sanitized than the
   display. What differs is the consumer: this is the shape most likely to be
   written to a file, a journal, or a webhook body and then re-rendered by
   something with no sanitizer of its own (gap 9). Its nested lists
   (`engines[].models`, `system.npus`, `system.temps`, `system.gpus`) publish
   as arrays, never `null`, on a quiet run (`internal/ui/json.go`), the same
   promise the top-level lists make. `--json` without `--once`/`snapshot`,
   `--json` with `--plain` (including a bare piped `--plain` an `auto`
   resolution turns into JSON, named by `warnIgnoredOutput` without
   `--json` having been passed), and `-o` on the live UI are named as having no
   effect rather than refused (the `set["json"]` branches of
   `warnIgnoredFlags` and `warnIgnoredOutput`, cmd/toktop/validate.go;
   `snapshot` sets `once` before them, so `--json` is in force there), and `TOKTOP_COLUMNS` /
   `TOKTOP_LINES` are named as unread there instead of validated, since the
   report is unsized (the `f.once && !f.plain && !f.jsonOut` guard around
   `validateOnceEnv` in `runMain`, cmd/toktop/main.go; `warnIgnoredFrameEnv`,
   cmd/toktop/validate.go).
3. **Environment variables**: secrets `OMNIROUTE_API_KEY`,
   `TOKTOP_BEARER`, `TOKTOP_SSH_PASSWORD`, `GITHUB_TOKEN`/`GH_TOKEN`; plus
   `SSH_AUTH_SOCK`, `TOKTOP_COLUMNS`/`TOKTOP_LINES`, `TOKTOP_LOG_LEVEL`
   (cmd/toktop/main.go; internal/remote/auth.go; internal/selfupdate;
   internal/logcfg: one floor for the ingest, ssh, engine-poll and `--add`
   attach loggers alike, and named as having no effect only in a
   `--demo --no-ingest` run, which builds no logger at all,
   cmd/toktop/validate.go, `warnUnusedEnv`),
   `GAUNTLET_HOME` (agentusage/definitions.go; honored
   only when absolute, so a relative value cannot pull definitions from the
   working directory, and it is named as ignored at startup under `--agents`;
   an absolute value with no `agents.json` under it is named in the same
   place, since a missing file is a no-op for the loader and the dashboard
   cannot tell the two apart, cmd/toktop/validate.go,
   `warnIgnoredGauntletHome`),
   `XDG_CONFIG_HOME` (`defaultKnownHostsPath`, internal/remote/knownhosts.go; honored only
   when absolute, and a relative value is named as ignored at startup when
   an `ssh://` target would have read it),
   `XDG_DATA_HOME` (agentusage/opencode_sqlite.go, only when
   `--opencode-db` is on, which it is by default with `--agents`; a
   relative value resolves from each watched agent's working directory and is
   named at startup; with no value set, `openCodeDBPath` probes the Windows
   platform data dir first -- `%LOCALAPPDATA%`, falling back to `%APPDATA%`,
   via `platformDataDir` in agentusage/userdatadir_windows.go, `4f4ee89` -- then
   the POSIX `~/.local/share` spelling via `HomeDir`, so a POSIX-written
   store under a Windows home is still found; on non-Windows `platformDataDir`
   is empty and the POSIX spelling stands, agentusage/userdatadir_notwindows.go),
   `KIMI_CODE_HOME` (agentusage/kimi.go, `kimiStore` 88; relocates the
   kimi session store off `~/.kimi-code/sessions` for every kimi watcher,
   and is honored only when absolute, the rule M44 records for
   `GAUNTLET_HOME` and the SSH config directory, so a relative value
   yields no store rather than one under the working directory), and
   `TOKTOP_SCREENSHOT_FONT` (scripts/screenshot.py
   only; the binary ignores it).
   Three more shape where toktop connects or what it reads, and were missing
   from this list before this pass:
   - `USER` then `USERNAME` supply the ssh login user when an `ssh://` target
     names no user, before falling back to the passwd database
     (`currentUser`, internal/remote/client.go). Both are validated
     through `validTargetField` and skipped when they would fail, so a
     malformed value falls through instead of reaching the transport (M32);
     any well-formed value is still a destination input, not a display
     string.
   - `HOME` / `USERPROFILE` via `os.UserHomeDir` outranks every other path
     root this model discusses: `~/.ssh/config`, the default identity set,
     `~/.gauntlet/agents.json`, every built-in transcript root, the opencode
     store, and the `~` redaction in internal/core/redact.go (`RedactHome`). A hostile
     value relocates all of them.
   - `PROCESSOR_IDENTIFIER` is read on Windows only and rendered into the
     system strip (`platformCPUModel` in internal/sysmon/sysmon_windows.go).
   `WINDIR` is a second font-path input to scripts/screenshot.py (the
   `WINDIR` default in the font search path).
   `NO_COLOR`, `CLICOLOR*`, and `COLORTERM` are read by the
   lipgloss/termenv renderer, not by this repository's code, though
   cmd/toktop/help.go advertises `NO_COLOR`. `TERM` is also read by this
   repository's code since `3cbff28`: trimmed, exactly `dumb` defaults a
   text run to the linear `--plain` report (no alt screen, no drawn frame)
   unless `--json` or an explicit `--plain` spelling is in force
   (cmd/toktop/main.go, the `TERM` arm beside the `--json` default;
   `--plain=false` opts out).
   - `LC_ALL` / `LANG` supply the display locale (`core.LocaleEnvVars()` in
     internal/core/locale.go); since `778f3d2`,
     `LC_NUMERIC` outranks them for number formatting (`NumericTag`) and
     `LC_COLLATE` outranks them for agent-name ordering (the unexported `collateTagOnce`/`displayTag` pair in internal/core/locale.go; the exported `CollateTag`/`DisplayTag` were unexported by `fdc840f`),
     following POSIX category precedence, with `C`/`POSIX` pinning to the
     root locale rather than failing and a malformed or codeset-only value
     falling through to the next variable since `2624e5d`
     (`displayTagFromEnvLookup`, internal/core/locale.go, over
     `core.TrimASCIIWS`; a Unicode-space-padded `TERM` likewise no longer
     reads as `dumb` since `6eb1f00`, cmd/toktop/main.go). `--help` and the
     README table now name the whole set (M57); `cmd/toktop/validate.go`
     deliberately omits the whole display-locale set from the unknown-
     variable warning, since a near-miss warning naming a locale variable
     the shell legitimately exports would fire on every run.
4. **Self-update network fetches** (outbound HTTPS): latest-release lookup on
   api.github.com, then download of the checksums archive and platform asset
   named by that response (internal/selfupdate/release.go).
   Asset URLs must be GitHub download hosts (`TrustedReleaseURL`, wrapped as
   the `trustedAssetURL` var in release.go and enforced in `applyTo`,
   install.go, which holds both the asset URL and the checksums URL to it);
   redirects off those hosts are refused (`githubRedirect`, release.go). The asset
   is verified against the downloaded checksums and size-capped before anything
   is renamed over the running binary (`applyTo`, the `checksumFor`
   comparison at 359).
5. **SSH client sessions** (outbound): shell scripts executed on the remote
   for discovery and vitals (internal/remote/discover.go;
   internal/remote/stats.go); all returned text is parsed locally, and
   discovery ports from the `/proc/net/tcp` sweep are parsed as 16-bit with
   zero rejected (`parseNetTCP` in discover.go); the SSH direct-tcpip dial sweep (`probeListeningE` in discover.go)
   holds the same 1..65535 bound through `usablePort`, so
   neither path can plant an impossible forward target.
6. **SSH loopback relays**: `Forward` binds one `127.0.0.1:0` listener per
   remote engine port and pipes accepted connections through ssh direct-tcpip
   (internal/remote/forward.go, where the listen is and the relays run;
   `Client.Close` in client.go is the shutdown). The map of remote-port to
   local-port
   is used as soon as Forward returns. Any process on the host that can
   connect to loopback can speak to those remote engines for the life of the
   session; listeners are closed on Client.Close and on unattended drop
   (`closeListeners`, called from `Close` and from `watchClose`, so a drop
   nobody asked for reclaims them too). Dial into the tunnel is bounded
   (forwardDialTimeout 8s, forward.go).
7. **Engine HTTP polling** (outbound GET/POST): startup probe of well-known
   localhost ports (internal/provider/discover.go), process-derived
   candidates, operator-supplied `--add` URLs, and remote ports discovered
   over ssh (cmd/toktop/main.go). Probes POST small generations to
   engines (internal/probe/probe.go).
8. **Agent transcript and session-store reading** (local disk, `--agents`
   only): `/proc` (Linux) or `ps`/`lsof` (Darwin) finds coding-agent
   processes; their JSONL transcripts are read every second via `agentusage`
   (internal/agentwatch/discover.go; agentusage/watcher.go),
   including dsh's default concatenated-zstd logs (agentusage/dsh.go). On
   Linux, attributing an agent to the same engine walks the descriptors of
   *other* processes: `socketInodes` reads `/proc/<pid>/fd` and matches the
   inodes against `/proc/net/tcp` and `/proc/net/tcp6`
   (`socketInodes` and the peer walk in agentusage/peers_linux.go; the Darwin
   equivalent spawns one `lsof`
   per matched pid, `cwdOf` in agentusage/discover_darwin.go and `Peers` in
   agentusage/peers_darwin.go). The TCP-table fields are fuzz-pinned
   (`FuzzTCPTableFields` in agentusage/peers_linux_fuzz_test.go over
   `tcpField`/`readTCPTable` in agentusage/peers_linux.go, `c82ba83`, beside
   `FuzzParseHexAddrPort`/`FuzzParseHexAddrPortRoundTrip` and
   `FuzzParseLsofPeers` in the same file), so a truncated or non-hex field
   in a kernel table a peer's process shaped cannot panic or misparse into
   a peer verdict. A process belonging to another user yields an
   empty result, which
   callers must read as "unknown", not as "a different engine".
   With the `sqlite` build tag, crush's `.crush/crush.db` is opened automatically
   for each watched working directory (agentusage/crush_sqlite.go).
   opencode's machine-wide SQLite store is a second gate: the tag plus
   `--opencode-db`, on by default with `--agents` and disabled with
   `--opencode-db=false` (cmd/toktop/main.go; agentusage/source.go).
   Agent definitions, including transcript roots, load once at startup from
   `$GAUNTLET_HOME/agents.json` or `~/.gauntlet/agents.json`, and only on
   the `--agents` path; a missing file
   is a no-op, but a malformed one aborts startup with exit 2 rather than
   silently watching a reduced agent set (cmd/toktop/main.go, the
   `loadAgentDefs` call, and `agentusage.LoadDefinitions`).
9. **Config files read at startup**: `~/.ssh/config` (HostName/User/Port/
   IdentityFile override target fields, internal/remote/target.go, which also
   names the three values it reads differently from ssh: `Include`, a relative
   `IdentityFile` and `IdentityFile none`),
   the known_hosts store (knownhosts.go), and
   `$GAUNTLET_HOME/agents.json` or `~/.gauntlet/agents.json`
   (agentusage/definitions.go). `XDG_CONFIG_HOME` relocates the
   known_hosts store (`defaultKnownHostsPath`, knownhosts.go). The definitions file is read
   under `maxDefinitionsBytes` 8 MiB and one byte past it is read so a
   truncated document cannot decode as a complete one
   (`readCapped`, agentusage/definitions.go, over `maxDefinitionsBytes`); the read
   is capped in the reader rather than by a `Stat` so a file grown between
   the two cannot slip past, and a file past the cap is refused through
   `ErrInvalidDefinitions` with the home folded out of the message (M41).
10. **Self hot-reload**: polls the running executable's stat identity and
    restarts into it when changed (internal/selfreload/selfreload.go,
    exec_notwindows.go; cmd/toktop/main.go). The watcher is armed on every
    platform whenever the live TUI runs (the `selfreload.Watch` arm in
    `runTUI`, cmd/toktop/main.go), default on and off in a demo run
    (`!f.noReload && !f.demo` at the `runTUI` call, cmd/toktop/main.go, so
    a replay never restarts into a rebuilt image mid-run);
    `--no-hot-reload` disables it. Only the re-exec is Unix: on Windows
    Watch still fires, but Restart only prints and the process then exits
    (exec_windows.go). A stat that fails leaves nothing to compare, so the
    loop keeps ticking without ever firing and the session runs the old image
    for as long as it lasts; that crossing is reported once at warn and again
    at info when the image is readable again (the `down` latch in `Watch`,
    internal/selfreload/selfreload.go), with the executable path and the error
    both folded (M35), and the re-exec itself is named on an info line before
    it happens (`binary changed, restarting`, cmd/toktop/main.go), because the
    exec leaves the audit log holding two runs' startup lines with nothing
    between them.
11. **Local system introspection**: `/proc` and sysctl reads, and the fixed system tools run by absolute path (`/bin/ps`, `/usr/sbin/system_profiler`, `/usr/sbin/ioreg`, `/usr/sbin/lsof`; the Windows shell resolved to an absolute path with a current-directory match refused) so a planted `$PATH`/`$PWD` binary is not executed (internal/procs/procs_darwin.go `psPath`, internal/procs/procs_windows.go `windowsShell`, internal/gpu/gpu_darwin.go `systemProfiler`/`ioregPath`, agentusage/exec_darwin.go `psPathDarwin`/`lsofPathDarwin`):
    (internal/procs/, internal/sysmon/), vendor CLIs executed from `$PATH`
    (a cwd hit refused, any other hit absolutized before caching, `lookup`
    in internal/gpu/run.go, `3ac42bb`):
    nvidia-smi, rocm-smi, xpu-smi (internal/gpu/run.go),
    system_profiler and ioreg (internal/gpu/gpu_darwin.go), ps
    (internal/procs/procs_darwin.go; agentusage/discover_darwin.go),
    lsof (agentusage/discover_darwin.go; peers_darwin.go), a PowerShell
    CIM query (internal/procs/procs_windows.go). The `agentusage` `/proc`
    walk reads `comm` and `cmdline` as raw kernel bytes and decodes both
    through `procText` at that boundary rather than at each use, because
    neither file is required to hold valid UTF-8 (`comm` is cut at 15
    bytes); ill-formed bytes are dropped rather than carried into the agent
    identity (M50, `procText` over `core.DropIllFormedBytes`, agentusage/discover_linux.go). The same walk
    reads `cwd` and, for same-engine attribution, `/proc/<pid>/fd`.
12. **Public site Worker** (internet-facing, always on once deployed): the
    exported `fetch` handler is `handle` (site/worker.js), reached over
    `toktop.ai` and `www.toktop.ai`
    (site/wrangler.jsonc, `routes`; `workers_dev` is off, so the default
    `*.workers.dev` name does not serve it). GET/HEAD only, and the
    caller controls the request line, the headers and the `Accept-Encoding`
    negotiation, never the page bytes: the page is a compile-time string, the
    favicon is embedded, and the image paths come from the asset store. It is
    the only entry point here a stranger can reach without holding anything
    (B9), and the only one that returns script to a browser.
13. **Site deployment** (operator-run, not CI): `make site-deploy` and
    `make site-rollback` take `.toktop-site/site.lock` and shell to
    `bun run wrangler deploy` / `rollback` inside `site/` (after
    `bun install --frozen-lockfile` installs the tree `site/bun.lock` pins
    with per-package integrity hashes), then poll
    `https://toktop.ai/health` 6 times, 10s apart, and exit non-zero when
    the site never answers `ok`; a failed deploy names
    `make site-rollback` as the next step (Makefile, the `site-deploy` and
    `site-rollback` targets and the `wait_for_site` shell function they
    share, with the values in the `WRANGLER`, `SITE_STATE`, `SITE_LOCK`,
    `SITE_DEPLOYED`, `SITE_ROLLED_BACK`, `SITE_HEALTH_URL`, `SITE_HEALTH_TRIES`
    and `SITE_HEALTH_WAIT` assignments (`SITE_STATE` is `.toktop-site/`, the
    lock, both markers and the manifest all under it, outside `dist/` so no
    release sweep that empties `dist/` can take the record of a live deploy;
    the target and function names are the
    anchors here, not their line numbers). A rollback undoes the most recent
    deployment whoever shipped it, so a deploy records `.toktop-site/site.deployed`
    and a rollback moves it to `.toktop-site/site.rolled-back`:
    a second rollback finds that marker, says the undo is already on record,
    and exits 0 without calling wrangler. Neither marker is a third state, and
    it is a failure rather than a no-op: the site is broken, this machine
    deployed nothing that is serving or is not the checkout that did, and the
    versionless rollback the platform offers is the only undo there, so the
    target prints the deployment list to read and the pinned command to run
    once against a version read from it, then exits 2 without calling
    wrangler, because a rollback guessed at on a machine that cannot say what
    the last good deployment was is the damage the markers exist to prevent.
    Each recipe does its bookkeeping before it calls
    wrangler, not after, and the two orders are the same rule: a run killed
    part-way leaves the record in the state that matches what the platform
    did. A deploy interrupted after the upload leaves the new Worker live
    and the marker naming it, so the rollback that run still needs is
    available; a rollback interrupted the same way leaves the marker already
    moved aside, so the next run finds nothing of this tree's to undo rather
    than undoing the undo and putting the version somebody is escaping back
    on the site. A marker naming a deploy wrangler *reported* as failed is
    cleared before the recipe exits (`55f1b47`: both the manifest-write and
    the wrangler-call failure arms `rm -rf` the record, and a record that
    cannot be cleared fails naming the hand-clear), so the next rollback
    cannot undo the last deployment that did land in place of the one that
    never happened; only a failure after wrangler reported success (the
    `/health` poll) keeps the record, because there the upload is live and
    the rollback needs it. A run killed mid-call, before wrangler answers,
    still leaves the marker naming a deploy that may or may not have
    uploaded, and undoing that marker restores the version the previous
    deploy left serving. The ordering — record before the call, clear in
    the reported-failure arm, nothing cleared before the platform answers
    — is pinned by `check-site-records` (`make check`). The `/health`
    poll both recipes end in is a `curl`, so the deploy path checks for one
    before it takes the lock, and a machine without it is refused rather than
    left to report a deploy that published perfectly as a broken one; that
    ordering is pinned by `check-site-tools` (`make check`). The same guard
    checks for a digest tool before the lock too (`sha256sum` or `shasum`,
    Makefile `SITE_GUARD`, `b8c5520`, pinned by the same `check-site-tools`):
    `SITE_DEPLOYINFO` hashes the Worker and its captures into the deploy
    manifest, so a machine with neither tool is refused before the lock
    rather than failing that write after wrangler has already uploaded. The
    same guard checks for a Cloudflare credential before the lock too (no
    `CLOUDFLARE_API_TOKEN`/`CLOUDFLARE_ACCOUNT_ID` and no wrangler OAuth
    store at `~/.config/.wrangler/config/default.toml` or
    `~/.wrangler/config/default.toml` refuses; since `107520a` a token
    without an account id, or an account id with neither token nor store,
    refuses too), so a machine with none — or with half of one — cannot
    write the deploy marker and then fail at the platform call leaving a
    claim of a deploy that never happened; that ordering is pinned by the
    same `check-site-tools` (`SITE_GUARD` in the Makefile). The marker a
    deploy leaves behind holds a
    `manifest` naming the commit, the `wrangler` and `bun` pins, and the
    digests of `worker.js` and of the captures, so the version that reached
    production is on record without reading the Cloudflare dashboard; a
    rollback moves it with the directory. A deploy also refuses to run
    while the Worker, its captures or `site/wrangler.jsonc` hold uncommitted changes
    (`check-deploy-source`, `ALLOW_DIRTY=1` overrides), the rule
    `check-release-source` already applies to a release, because an
    uncommitted Worker or capture reaches the live site held by no commit and
    a rollback undoes the upload rather than the edit. The poll is a
    presence-and-binding check, not an
    identity check: `/health` answers 503 rather than `ok` while the worker's
    asset binding is unbound (site/worker.js, the `/health` branch inside
    `handle`), so a
    deploy that shipped without `/dashboard.png` fails the gate, but an upload
    that never took effect still answers `ok` from the version already live.
    The deploy tool is the lockfile-pinned local bin: `site/package.json`
    pins `wrangler` and `bun install --frozen-lockfile` installs the tree
    `site/bun.lock` records, so no unpinned tree is fetched at deploy time
    (Makefile `WRANGLER` pin, `check-wrangler-doc`; gap 7). It
    authenticates with whatever Cloudflare credentials the invoking shell
    already holds. Anyone who can run that target with those credentials can
    replace the site carrying the project's download links.

Deployment surface:

- GitHub Actions CI runs gofmt/vet/`go mod tidy -diff`/govulncheck/staticcheck/
  race tests on pushes and PRs, plus biome over the Worker and the jsonc
  configs, `bun test site/` and
  screenshot-script lint (.github/workflows/ci.yml, actions pinned by SHA, bun
  from `.bun-version`, biome at the Makefile `BIOME` pin, uv 0.13.15, the
  interpreter in `.python-version`, Python
  tools from `scripts/requirements-dev.txt`, installed hash-gated (`--require-hashes --no-deps`, Makefile `scripts-env`));
  Dependabot updates modules, actions, and `scripts/` pip deps
  (.github/dependabot.yml); tag pushes build release binaries for six
  platforms plus a CycloneDX SBOM (.github/workflows/release.yml, Makefile
  `release` and `sbom`). Release artifacts ship SHA-256 checksums and a
  GitHub artifact attestation per published file: the `attest` job fetches
  what the release job published and writes an SLSA provenance entry for
  each file into the transparency log (release.yml, `attest` job). It runs
  as its own job so `id-token: write` never reaches the steps that build the
  bytes. `internal/selfupdate` still verifies `checksums.txt` and does not
  read the attestation, so a downloader has the log and the automatic updater
  does not. Tag names that reach ldflags and dist filenames are
  refused unless they are a safe identifier (release.yml), and a non-dev
  `VERSION` cannot be cut from a dirty or non-git tree at all (M37,
  Makefile `check-release-source`). The
  already-published guard reads `gh release view` with `GH_TOKEN` set from
  the job token and admits only a 404, so an auth failure, a rate limit or an
  outage can no longer read as a free version (release.yml, the `refuse a
  version that is already published` step; M36).
  The release job's verify step is the restore drill: `make release-verify` reads the
  published asset list, compares it against what `PLATFORMS` says a version
  holds, and re-verifies every downloaded asset against the release's own
  `checksums.txt`, so an upload that arrived short or altered fails the
  release instead of reaching an installer (release.yml, `release-verify`
  step; Makefile `release-verify`). An `if: always()` step after it sweeps
  `dist/release-verify` on every exit path, cancelled and failed included,
  so the downloaded copies do not sit beside the built release for the log
  (release.yml, `drop the downloaded release copies`, `b8c5520`; M20).
  The site deploy credential is documented rather than invented here: the
  operator exports `CLOUDFLARE_API_TOKEN` and `CLOUDFLARE_ACCOUNT_ID`, or
  logs in through wrangler's own OAuth store, and no CI job deploys the site
  (CONTRIBUTING.md, the "Deploying the site" section).
- The marketing site is a single Cloudflare Worker serving one static page
  from an embedded string (site/worker.js, about 1,300 lines): the
  worker's exported `fetch` handler is `handle`, and every citation below
  names a symbol or a branch in it rather than a line, because a line in this
  file moves on every page edit. GET/HEAD only (the method guard runs twice,
  once on the image paths and once on the page, and any other method gets 405
  with `allow: GET, HEAD`), a `/health`
  route (a branch of `handle`), a `/favicon.ico` route answered from
  bytes embedded in the Worker itself, needing no asset binding and no
  compression (`FAVICON_PATH`, with `FAVICON_BYTES` and `ICON_ETAG` as its
  constants; `FAVICON_SVG` -- `docs/icon.svg` at favicon scale, inlined as
  `data:image/svg+xml;base64,...` via `FAVICON` and answered verbatim at
  the path, `3033199`), weak FNV ETag over
  the page with weak `If-None-Match` matching (`ETAG_HASH`, `ETAG`,
  `ifNoneMatchMatches`, and the 304 answer in `handle`), content negotiation
  (brotli, zstd, gzip, identity) compressed once per isolate, keyed by
  `Vary: Accept-Encoding` on every page response (`VARY`,
  `PAGE_CACHE_CONTROL`, `representationFor`), and hardening headers
  (nosniff, HSTS, referrer-policy, CSP
  `default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:;
  script-src '<one SCRIPT_HASH>'; base-uri 'none'; form-action 'none';
  frame-ancestors 'none'`) on every
  page, image, health, and favicon response (`SECURITY_HEADERS`, which holds
  `x-frame-options: DENY` and the HSTS of
  `max-age=31536000; includeSubDomains`, the latter so a subdomain added
  later is pinned by the first visit to the name rather than waiting for a
  header nobody remembers to configure). Every answer also carries
  `server-timing: edge;dur=<ms>`, which names the worker itself, not any
  origin (`serverTiming`). wrangler.jsonc sets
  `assets.run_worker_first` with `html_handling: none` and
  `not_found_handling: none`, so /dashboard.png and related images hit that
  Worker path instead of the asset pipeline; it binds toktop.ai /
  www.toktop.ai only (`workers_dev` off, so no `*.workers.dev` name serves
  it). `env.ASSETS` is its only
  binding (the `assets` block in site/wrangler.jsonc), so the Worker holds no secret;
  `observability.enabled` is true (the `observability` block in wrangler.jsonc) and Workers Logs are
  therefore the one place request data is persisted.
  The one forward is on image paths: the Worker re-issues the request to
  `env.ASSETS` carrying the full request URL (so any query string rides
  along) but forwarding only `if-none-match` and `if-modified-since`
  (the header copy in `handle`, immediately before the asset fetch), and an
  asset-store failure
  becomes a one-line text/plain body rather than the store's HTML error
  page (`assetErrorBody`): an error status keeps its status, any other
  undocumented status (another 2xx, a 3xx -- a 206 slice, a redirect's
  `Location`) becomes 502 with the store's own status named beside it in
  the audit line (`asset.status !== 200 && asset.status !== 304` branch
  in `handle`, site/worker.js; docs/openapi-site.yaml states the 502,
  `e44f1ad`), with `cache-control: no-store`
  on any non-200/304 answer so a 404 cannot stick.
  `style-src 'unsafe-inline'` is idle: the HTML is a compile-time string.
  `script-src` is the one directive that is not, and the reason the served
  page is no longer inert: it carries exactly one inline `<script>`, the
  `ResizeObserver` that measures the sticky bar into the `--bar-h` custom
  property the scroll offset reads (the only `<script>` in site/worker.js, and
  the text `SCRIPT_HASH` digests), and the policy admits that script and
  nothing else by a hash of that same text. Nothing about the script is
  caller-shaped, so the hash is a fixed point rather than a per-request
  decision, and admitting it does not widen what a caller can reach (B9, M54).
  Any path that is neither in `IMAGE_PATHS`, `/health`, nor
  `/favicon.ico` serves
  the marketing page with 200, not a 404 (the catch-all branch of `handle`).
  A client
  that refuses every offered coding gets 406 with `vary: Accept-Encoding`
  (`refusesEveryCoding`, `notAcceptable`). An unbound
  `env.ASSETS` on an image path logs and returns 404
  (the `assets-unbound` branch of `handle`), and any throw becomes a 500 with
  the body `internal error`
  (the `unhandled` catch around `handle`); both answers go out through
  `ERROR_HEADERS`, which is
  otherwise undescribed.
  `/health` is a binding check, not a presence check: with `env.ASSETS`
  unbound it answers 503 with
  `degraded: no asset binding; the dashboard captures are not served`
  rather than `ok` (the `/health` branch of `handle`), because the page still
  serves while every
  capture it shows is a 404. `make site-deploy` polls it with
  `curl -sS --max-time 10 -w '\n%{http_code}'` (Makefile, `wait_for_site`;
  `b8c5520`), which succeeds only on HTTP 200 with body `ok`, so it fails
  on that 503 and each failed attempt names why -- curl's own error, the
  HTTP status on a non-200, or the answering body -- so a deploy that
  shipped without its assets cannot report success. What the poll still
  cannot tell is *which* version answered: an upload that never took effect
  leaves an older live version with its bindings answering `ok`.
  Finally, the set of request bytes and strings the Worker inspects is
  larger than a first reading suggests: `logFailure` writes a
  JSON line carrying the caller-controlled `cf-ray` header, plus `method` and
  `path` on the `method-not-allowed`, `assets-unbound`, `asset-missing`,
  `asset-store-error`, `coding-dropped`, and `unhandled` lines (`failRequest`,
  with the shared
  field set in `requestFields`). The unhandled line adds
  `error: String(err?.message ?? err)` and, when the thrown value carries one,
  a `stack` folded onto a single bounded line (`stackLine`). Both are a thrown
  message from the asset store or the runtime rather than from the caller, and
  the stack is a path list from this repo, not a caller string. The values are
  JSON-encoded, so
  this is not injection into the log, but a caller can write arbitrary
  strings into the log stream. `REFUSAL_LOG_CAP` and `loggedPerEvent` are
  what keep one caller from writing that many lines: the log is bounded per
  event name. One event is exempt (`UNCAPPED_EVENTS`, holding
  `health-degraded`): a degraded `/health` answer is written on the probe's own
  interval rather than per request, and on a site whose captures never arrived
  it is the only line a day produces, so capping it spent the whole budget in
  the first minutes of an isolate and then reported a broken deploy as quiet.
  Every other event stays capped, because a cap applied to the state it
  exists to expose buries that state.
  Deployment is a local make target, not a CI job: `make site-deploy`
  takes `.toktop-site/site.lock`, records `.toktop-site/site.deployed` and the manifest of
  what it is about to upload, installs wrangler's tree with
  `bun install --frozen-lockfile` in `site/` and runs `bun run wrangler deploy`
  with ambient
  Cloudflare credentials, polls
  `https://toktop.ai/health` 6 times at 10s,
  and points at `make site-rollback` on failure. It depends on `site-lint`,
  `site-check`, `check-wrangler-doc`, and `check-deploy-source` (Makefile,
  the `site-deploy`
  prerequisite list; `check-wrangler-doc` fails the deploy when
  the WRANGLER pin in CONTRIBUTING.md and the one this document names have
  drifted apart; `check-deploy-source` fails it when the Worker or a capture
  it uploads is in no commit), so the same biome lint and
  `bun test` the CI workflow runs gate a local deploy too, and the bytes a
  deploy uploads are ones a checkout can rebuild; `site-rollback`
  has no such dependency, deliberately, so a broken worker can still be
  undone. The lock, the poll and
  the failure exit are shared with `make site-rollback`, so a rollback
  cannot race a deploy and cannot report success over a site that is not
  answering, and the recorded marker makes the rollback itself run once, with
  the no-record state reported as a failure rather than passed over
  (Makefile, the `site-deploy` and `site-rollback` targets and the
  `wait_for_site` function they share).

## Trust boundaries and data flow

- **B1: local processes -> ingest server.** Any process running as any local
  user who can reach the socket can POST events. There is no named
  authentication point; fields are sanitized and clamped
  (internal/ingest/event.go), and two sender classes are refused rather than
  authenticated: POSTs with a nonempty Origin header (M21) and, on a loopback
  bind, requests whose `Host` names anything but this machine (M45), which is
  the class the Origin check cannot see. Request metadata goes to
  stderr subject to `TOKTOP_LOG_LEVEL` (middleware.go).
  Remote address and request id are not authenticated sender identities:
  `X-Request-Id` is caller-controlled, sanitized, and capped at 64 characters
  (middleware.go); non-loopback addresses become `"remote"`
  (middleware.go). Routing matches on the escaped path
  (`escapedPath`/`lookupEndpoint`, middleware.go): an encoded slash cannot
  choose a different endpoint than the literal path names.
  When `--ingest` binds a non-loopback address this boundary widens to the
  network; the widening is announced at startup (main.go) but not
  prevented.
- **B2: engine HTTP responses -> toktop.** Whatever answers on a scanned
  port, a `--add` URL, or a forwarded remote port is treated as an engine:
  its JSON, Prometheus text, version strings, and error bodies flow into
  parsing and rendering. Validation points: body caps (provider.go),
  non-finite rejection (provider.go), render-time
  sanitization (M2).
- **B3: remote ssh host -> toktop.** A compromised or hostile ssh target
  controls every byte returned by discovery and vitals scripts: `/proc/net/tcp`
  text, cmdline dumps, loadavg/meminfo/CPU/OS/kernel strings, nvidia-smi CSV or
  rocm-smi JSON (stats.go, discover.go). Authentication is the ssh
  handshake itself; after that the data crosses unvalidated except by parsers
  (numbers parse-or-zero, e.g. stats.go and parse.go; the `/proc/net/tcp`
  sweep parses ports as 16-bit with zero rejected (`parseNetTCP` in
  discover.go), and the SSH direct-tcpip dial sweep holds the same 1..65535 bound
  through `usablePort` (discover.go, called from `parseNetTCP` and
  `probeListeningE`), with only the
  renderer's sanitizer beyond that.
  Remote command stderr is sanitized before it is appended to a local error
  (client.go).
- **B3b: local processes -> remote engines (via B3 relays).** Forward's
  loopback listeners (client.go) let any local process send bytes to
  engines on the ssh target. No authentication on the listener; the ssh
  connection is the privilege transition. Closed when the client dies.
- **B4: secrets -> code.** Bearer token: enters via argv or env
  (main.go), lives in a package var (bearer.go), leaves
  in the `Authorization` header of requests bound for origins admitted by
  `Allow`, populated solely from operator-named `--add` URLs
  (cmd/toktop/attach.go, 37, the only `Allow` call site). The token therefore
  rides identification, poll,
  *and* probe requests to those origins (the `Apply` call in
  internal/provider/discover.go, the one in internal/provider/provider.go, and
  the one in internal/probe/probe.go); every other destination is filtered out
  inside `Apply` (`Apply` in bearer.go, and the `admits` filter it defers to), so discovery scans and
  ssh-forwarded remote engines never carry it. `CheckRedirect`
  (bearer.go, 108) strips the header on any hop leaving the original
  origin, and `Set` (bearer.go, 51) discards a token containing CR or
  LF, so neither a redirect nor a hostile env value can move or inject it.
  There is no
  `bearer.Token` accessor; the only outbound path is Apply. It is never
  written to disk or logs.
  SSH password: env or TTY prompt (auth.go), held in memory, used only
  for password and keyboard-interactive mechanisms. Keys: read from disk or
  agent, sign locally. A `~/.ssh` default key that is absent is silent, but
  one that is present and will not load (wrong permissions, a passphrase
  this client cannot ask for) now returns its error instead of degrading
  to a skip, so the chain runs weaker with a record of why
  (`keyFileAuth`, internal/remote/auth.go, the two warn lines in
  `authMethods`); the same is true of an agent socket that refuses the
  connection (the `ssh agent unreachable` line beside them), and both lines fold
  `$HOME` out of the key path, the socket
  path and the error text (M40). `GITHUB_TOKEN`: env, sent only to
  api.github.com
  (release.go), with a trailing newline stripped and any other line break
  refused by name (a header value cannot carry one). Rotation points: none;
  all credentials are static
  for the life of the run.
- **B5: build -> runtime.** Two channels replace the executing image:
  hot-reload on Unix trusts that whoever can change the exe file is authorized
  to run code as this user (selfreload.go fires on stat-identity change;
  exec_notwindows.go), and `toktop update` trusts the named GitHub repo's
  release contents delivered over TLS (release.go). Both end in execution
  of the replaced binary. Windows hot-reload does not re-exec.
- **B6: user config -> runtime.** `~/.ssh/config` steers where connections go
  and which identity is offered (target.go); `GAUNTLET_HOME` /
  `~/.gauntlet/agents.json` defines which processes count as agents and which
  files are read (cmd/toktop/main.go); `KIMI_CODE_HOME` relocates the kimi
  session store every kimi watcher reads (agentusage/kimi.go, `kimiStore` 88,
  M44 for the absolute-only rule that keeps a relative value from becoming a
  store under the working directory); `PATH` decides which vendor
  CLIs execute (gpu/run.go, whose stdout is capped at 1 MiB, M33); `USER` /
  `USERNAME` choose the login account and `HOME` / `USERPROFILE` relocates
  every home-relative path, both of which are validated for shape at most
  (M32, gap 9). All are same-user-writable inputs treated as trusted.
- **B7: host filesystem -> agentusage (opt-in).** With `--agents`, process
  discovery plus transcript/SQLite reads cross from other processes' files
  into the dashboard. The operator never names those files; `agents.json`
  roots, crush's walk to `.crush/crush.db` (crush_sqlite.go, capped at
  16 parents), and opencode's well-known path do. The bytes themselves are
  untrusted on the way in, not only the paths: `/proc` hands out `comm` cut
  at `TASK_COMM_LEN-1` and `cmdline` verbatim, so the Linux discovery walk
  decodes both through `procText` (over `core.DropIllFormedBytes`) and
  drops ill-formed bytes before either
  reaches `canonicalTool` and the agent-name lookup (M50,
  agentusage/discover_linux.go). SQLite opens are
  read-only (sqlite.go, `_query_only=1`, `_defensive=1`, `_dqs=0`,
  and `trusted_schema=OFF` in the DSN).
  Transcript and crush paths that leave their root via a planted symlink are
  refused (watcher.go; crush_sqlite.go; candidates.go).
  The *content* of a transcript is untrusted too, not just its path: a
  `cwd` read out of the session JSON decides whether that session's tokens
  are credited to the watched directory at all (`owns` and `sameDir` in
  agentusage/transcript.go; the header read on the adapter side, the `cwd`
  field `parseClaude` takes and `codexSessionCwd` in agentusage/codex.go). A writer of a watched store therefore
  chooses which project's tokens are attributed to which directory, in
  addition to choosing the store's contents. A walk that cannot stat one of
  its entries (other than a rotation vanish) names that span `stat ...`
  and takes the one incomplete signal rather than returning a short listing
  as a complete store (`walkTranscripts`, agentusage/candidates.go).
- **B8: local processes -> toktop's own on-disk state.** The host-key store
  and the installed binary are read-modify-written by every toktop on the
  machine, and both writes are serialized by one shared cross-process lock
  (`internal/lockfile`, `With`), taken as `known_hosts.lock` by `lockStore`
  (internal/remote/knownhosts.go) and as `<binary>.lock` by `lockInstall`
  (internal/selfupdate/install.go). The serialization is one wide
  read-modify-write held for a checksum and a rename, so a local process that
  creates, holds, or plants one of those files sits exactly on the boundary.
  Three properties are the whole control, and each is checkable in that one
  function: the lock is taken with `O_CREATE|O_EXCL` at 0600, so acquisition
  is atomic on every filesystem toktop runs on (`With`); a release removes the
  file only while it still carries that acquisition's own token
  (`newToken`, `removeIfStillLockedTo`/`claimAside` in
  internal/lockfile/unlink.go, `21c3759`), so the process that broke a stale
  lock cannot delete the peer's lock it just handed over, which is the race
  the lock exists to close -- a read followed by a remove left that race open
  between the two calls, and a mismatch is linked back only while the name
  is still free (`putBack` in internal/lockfile/unlink.go), never over a
  peer's fresh lock (the put-back itself now flushes the restored name
  through `core.SyncDir`, `198feec`; M59); and a lock that cannot be *created* at all fails the work closed
  (`With`, the `!os.IsExist(cerr)` branch returns `cannot take the lock at
  ...` with the create error folded in, `ed86ab38`), so there is no path
  where the read-modify-write proceeds with no serialization. The stale
  break that reclaims an orphaned lock is guarded the other way: past
  `Stale` by `core.Age` **and** only when the pid named in the token is not
  running (`holderAlive`/`pidAlive`; own pid, an unparsable token, or a
  foreign pid all answer false and leave the age rule in charge), claimed
  by the same rename (`removeIfStale` in internal/lockfile/unlink.go,
  `21c3759`: the claimed file is removed only while it still carries the
  mtime judged stale, so a name rebound to a fresh lock between the judge's
  stat and the claim is put back), and the
  break is retried only once both the unlink and its directory flush
  succeeded, with the failure carried to the give-up error as `breakErr`
  (`f17f9837`). Age is read
  through `core.Age`, which floors a negative age at zero
  (internal/core/elapsed.go), so an NTP step backwards cannot make a live lock
  look stale or a dead one look fresh. `lockStore` creates the store's
  directory with `os.MkdirAll(..., 0o700)` before taking the lock, because on a
  first connect the directory does not exist and `O_EXCL` would fail `ENOENT`
  rather than `EEXIST` and fail the work closed with the create error folded
  in (the comment on that call names it). The
  install lock has no equivalent: it is created in the binary's own directory,
  which exists by construction and whose mode is whatever installed the binary
  left it. The in-process halves of both locks are reference-counted
  tables that evict a path when its last user lets go, so minting a fresh
  path per operation no longer retains one mutex per path for the life of
  the process (`a4ba41b`; `acquireInProcess` in internal/lockfile/lockfile.go,
  `acquireStoreMutex` in internal/remote/knownhosts.go, each pinned by its
  evict test; M52). Neither caller audits the locks: a lock failure surfaces as the
  connect's or the install's own error, and `lockStore` passes `lockfile.Raw`
  where `lockInstall` passes `core.RedactHome`, so a lock error naming the
  store prints that path in full while a lock error naming the binary folds
  `$HOME` out of it (response readiness).

- **B9: internet -> site Worker, and the served page -> the reader's
  browser.** The marketing site is the one surface here a stranger reaches
  without holding anything, so it is a boundary of its own rather than a
  paragraph inside the
  deployment-surface list. Crossing in: any HTTP client reaches `handle`
  (site/worker.js) over the public names `toktop.ai` and `www.toktop.ai`
  (site/wrangler.jsonc, `routes`; `workers_dev` off).
  The caller controls the request line, the headers and the `Accept-Encoding`
  negotiation; the response body is a compile-time string for the page, embedded
  bytes for the favicon, and the asset store's own bytes for the image paths, so
  no request value is interpolated into a page. The one caller-shaped string
  that reaches an HTML body is not in the page at all: it is the
  `method not allowed; <path> accepts ...` text answer (`notAllowedMessage`, the
  only template in the Worker taking `path` and `method`, spelled off
  `ALLOWED_METHODS`), which is served as
  `text/plain` through `ERROR_HEADERS` and never parsed as markup, so a caller
  who controls the path cannot turn it into script. Crossing out: the page now
  executes script in every visitor's browser, since commit 11c9820b added the
  one inline `<script>` that `script-src` admits by hash. That is the only place
  in this repository where an unauthenticated caller's traffic and a script run
  in the same origin, so it is where the site became attackable rather than
  merely reachable. M54 is the control; its residual is in the STRIDE list below.

Privilege transitions: toktop gains no privileges at runtime (no setuid,
no sudo). The ssh connection is the one place code acts with authority beyond
the local process: it executes shell commands on the remote under the target
account (client.go) and opens TCP channels to remote loopback engine
ports that are then exposed on local loopback (client.go).

## Threats per boundary (STRIDE, concrete)

**B1 (and widened B1 via `--ingest`):**
- *Spoofing*: forge agent rows ("claude", "codex") with arbitrary throughput,
  models, and notes by POSTing to /v1/events; no origin auth exists
  (post.go). Renders beside genuine agentwatch data. The one
  sender class refused outright is the browser: a POST carrying an `Origin`
  header gets 403 (post.go), closing cross-origin forgery from web
  pages the operator visits. Origin alone is not the whole browser answer: a
  page that resolves its own name to 127.0.0.1 for one fetch is same-origin
  with a loopback-bound endpoint, so the browser sends no `Origin` and the
  check never fires. The `Host` header survives that rebinding carrying the
  attacker's own name, and on a loopback bind the host guard refuses it with
  403 ahead of the route table (M45, `loopbackHostGuard`), so the rebinding
  sender class is refused on the default bind too. The guard is deliberately
  absent from a `--ingest` bound to a routable address, where peers name the
  box whatever they like, and a rebinding page can only reach that bind
  through the loopback interface in any case. Timestamps more than 2 minutes from arrival in
  either direction are clamped to arrival time (stream.go): ahead, so the
  "live" marker cannot be pinned by a claimed far-future stamp, and behind,
  because a lagging sender's events sort to the front of the retained feed
  and are then refused as outside the window. The accepted grammar grew one
  stamp since that clamp was written: `parseLeapSecond` (event.go) takes the
  leap second 23:59:60 that `time.Parse` refuses, because a refused stamp ends
  the event stream at that object rather than dropping one event, and lands it
  on the following second. The date is not checked against a leap-second
  table, so an unauthenticated sender may put :60 on any date it names; what
  bounds that is the same two-minute clamp, which folds a stamp the sender
  invented onto arrival like any other. Mixed Latin+Cyrillic/Greek
  agent names collapse to `anonymous` (event.go). The body is a JSON value
  stream rather than a line protocol: NDJSON is the usual sender form, but
  any JSON whitespace separates two objects and none is required, so
  `{...} {...}` is a two-event body exactly as two lines are
  (`decodeStream`, internal/ingest/stream.go). A sender cannot therefore
  smuggle a second event past a per-line bound by removing its newlines, and
  a byte where a separator could go — a comma between objects — is a failure
  after the objects before it were already recorded, not a truncation of the
  body up to that point. The value each object contributes is bounded by the
  body cap and the field clamps, not by how the body was split. The
  `Idempotency-Key` header is capped at `core.AgentIDMax` (128 graphemes)
  before the body is decoded and refused with a 400 naming the header
  (`aa91e04`; `clientEventKey` in internal/ingest/post.go), so the dedup
  hash is never computed over an unbounded header.
- *Repudiation*: POST handlers emit remote, request id, status, accepted
  count, and stored count at info on success, warn for rejection/write
  errors, and error for
  5xx (internal/ingest/middleware.go). A warn/error log
  floor suppresses successes; error also suppresses 4xx rejections. Request
  ids are caller-supplied correlation labels, not evidence of identity
  (middleware.go). Event bodies are excluded and non-loopback IPs are
  redacted. The stored count is what the retained feed took, so a replayed
  id is visible as `accepted` above `stored` (post.go;
  internal/collector/collector.go). That reading holds for every body shape:
  an event `id`, an `Idempotency-Key` on the request deriving a per-line id
  from the hashed key (`derivedKeyPrefix`, `derivedEventID`, post.go;
  `X-Request-Id` is a correlation label and is deliberately not a dedup key,
  `clientEventKey`), or neither — an id-less line with no POST key derives
  its key from its own content (`core.DerivedAgentID`, settled in
  `decodeStream` before any arrival stamp replaces the sender's, and again
  in both recorders, so a byte-identical resend lands on the same ledger key
  in the live collector and the demo source alike; M5). The residual is the
  derivation's own collision rule, named at `DerivedAgentID`: two distinct
  turns with identical counts at the same sender instant — or with no sender
  stamp at all — share a key and the second is dropped, which a sender that
  needs them distinguished avoids by carrying an `id` or an
  `Idempotency-Key`. A forged variant (one token changed) mints a fresh key,
  as it always could under an unauthenticated endpoint; what the derivation
  closes is the honest retry after a lost response double-counting, counters
  invisible (B1 tampering).
- *Information disclosure*: none beyond presence (`/healthz` answers any
  requester, health.go). The route table and the `Allow` header are learned
  only by a request the host guard admits, since it runs ahead of both the
  404 and the 405 (M45). Residual: a routable bind would otherwise have
  put peer IPs on stderr; logRemote drops them.
- *Denial of service*: mitigated (see M3-M5, M30). Bounded three ways per
  connection (byte cap, 1 min body-idle, 10 min absolute lifetime) and a
  fourth across the endpoint: at most `maxInFlightEvents` 64 POST bodies are
  decoded at any instant, process-wide, and a POST arriving when every slot is
  held is refused at once with 503 and `Retry-After` rather than read
  (M30: `eventSlots`, post.go). Residual: the cap is a
  count, not a per-peer
  quota, so 64 stalled local POSTs still hold 64 descriptors and goroutines
  and the 65th legitimate sender is refused with them (gap 5); nothing
  attributes a slot to a peer, so one process can occupy all of them.
  MaxHeaderBytes is 16 KiB (`maxHeaderBytes`, server.go).
- *Elevation of privilege*: none; event content reaches only parsing and
  rendering.

**B2:**
- *Spoofing/tampering*: a hostile listener on a scanned port can pose as an
  engine and feed fake metrics, versions, and model lists (display-only
  effect). Fingerprinting order in identify (discover.go) decides the
  label; mislabeling is possible, impact is a wrong row. One measurement it
  cannot buy is a probe row: a 200 answer carrying a choice that declined,
  or one a content filter cut, is refused rather than timed, in both the
  OpenAI dialects and Ollama's `done_reason` (M55, `refusalMessage` in
  internal/probe/refusal.go), so text no model produced never reaches the
  pane as a decode rate.
- *Information disclosure*: scoped since commit 21e3feb. Scanned ports and
  forwarded remotes receive no Authorization header because they were never
  Allow-ed (bearer.go). Residual: the token is still exposed to whatever
  listens on an origin the operator explicitly `--add`ed; that is inherent to
  attaching to an endpoint, not a defect, but it means `--add` trust equals
  credential disclosure to that origin.
- *Denial of service*: slow responses bounded by scanTimeout 700ms /
  PollTimeout 1.5s / probe timeout 30s; bodies capped (M8), identification
  decoders included: `decodeScanJSON` puts the same `jsonBodyMax` LimitReader
  in front of `json.NewDecoder` (`decodeScanJSON`, internal/provider/discover.go) that the
  poll path uses, so a listener that answers a scan can no longer stream
  without bound inside the 700ms window. Probe
  generation is 32 tokens with think disabled, a content-byte hang-up, a
  16 KiB line cap, 429/503 backoff (M10), and a
  `ProbeBackendGap` 10s floor per engine on the `--probe` path, which is the
  bound that makes the ticker a rate rather than a spend multiplier on an
  endpoint that bills every generation (`p` is the operator asking for a
  number now and is not held to it).
- *Elevation*: none; response bytes never reach execution or unsanitized
  output. Probe interpolates a capped model id (probe.go).

**B3:**
- *Spoofing*: TOFU pins nothing on first contact; a MITM present before the
  first connect is pinned as genuine instead (knownhosts.go). Key change
  refusal is loud and dual-fingerprinted (knownhosts.go). Handshake
  algorithms are the library SupportedAlgorithms set, which omits ssh-rsa
  (SHA-1) and DSA (client.go).
- *Tampering/information disclosure*: hostile remote shapes vitals, GPU names,
  and engine lists shown locally; sanitized at render (M2), numbers parse
  defensively. Residual risk is misleading content, not injection.
- *Denial of service*: remote can stall each poll up to runTimeout 15s
  (client.go) and the handshake up to bannerTimeout 15s
  (client.go); keepalive turns silent death into a closed connection
  within ~45s (client.go).
- *Elevation*: remote input never becomes local command text; remote-side
  scripts interpolate only locally generated integers (`netTCPScriptFor`
  and `procScanScript` in discover.go, `vitalsScript` in stats.go), and the
  listening-port probe runs locally over SSH direct-tcpip (`probeListeningE`),
  so no injection path into the remote shell either.
  Discovery output cannot plant impossible tunnels on either path: listening
  ports from the `/proc/net/tcp` sweep parse as 16-bit with zero rejected
  (`parseNetTCP` in discover.go, fuzz-pinned by FuzzParseDiscoveryOutput), and
  the dial sweep that runs when that sweep yields nothing holds the
  same bound through `usablePort` (`probeListeningE` in discover.go,
  fuzz-pinned by the same target's `usablePort`-filtered candidate set), so a
  hostile /proc dump or a dead/filtered dial can only name a port something
  could dial.

**B3b:**
- *Spoofing/tampering*: a local process that finds the ephemeral port can
  issue completions, list models, or otherwise drive the remote engine as if
  it were local. Typical targets (ollama, llama.cpp, vLLM on loopback) have
  no auth of their own.
- *Information disclosure*: model lists, generated text, and whatever else
  the remote engine will serve to localhost now leave that host toward any
  local peer of toktop.
- *Denial of service*: the same process can burn remote GPU/queue via the
  relay; probe generation is capped (M10) but a hostile local client of the
  relay is not. Opening the tunneled channel is bounded (forwardDialTimeout).
- *Elevation*: the ssh session's authority to reach remote loopback is
  inherited by every local process that can connect to 127.0.0.1.

**B4 (secrets):**
- *Information disclosure*: token passed via `--bearer` is visible in process
  listings. README documents the env fallback for exactly this reason, and
  warnBearerFlag names it at startup (validate.go).
  `TOKTOP_SSH_PASSWORD` in the environment is readable by same-user processes
  and inherited by children (auth.go); `GITHUB_TOKEN` reaches api.github.com
  on every `toktop update` check when set (release.go).
- *Tampering*: known_hosts store is plain text in the user config dir, mode
  0600 in a 0700 dir (knownhosts.go); a same-user writer can reset pins.
  Writes are serialized within and across processes (the per-path in-process
  store mutex plus a `known_hosts.lock` held across the whole
  read-modify-write; M52) and go through
  a temp file plus rename, with the directory entry flushed so a crash cannot
  revert to the previous store. Every store read is capped at
  `maxKnownHostsBytes` 4 MiB through `readBoundedStore` (knownhosts.go,
  `cc859cc`), so a padded store is refused whole rather than read into
  memory on every connect; over the cap the read fails, it is never read as
  holding no pins. A record that does not parse, or a host
  recorded twice with different keys, fails the read: neither is skipped,
  since skipping turns corruption or an appended line into a forced re-TOFU.

**B5 (build/runtime, both replacement channels):**
- *Elevation of privilege*: swapping the exe file converts Unix hot-reload
  into arbitrary code execution as the running user (exec_notwindows.go);
  substituting `nvidia-smi` et al. via `PATH` runs attacker code with user
  privileges (gpu/run.go; since `3ac42bb` a cwd hit is refused and other
  hits are absolutized before caching, so the launch-directory plant no
  longer qualifies -- an early-`PATH` plant still does). Both require write access the user already
  controls; they matter when toktop runs with more authority than the
  attacker has (none today, noted for future privilege changes). Windows
  hot-reload cannot take this path (exec_windows.go).
- *Spoofing/tampering* (`toktop update`): the release lookup and downloads
  ride TLS. `ValidateRepo` admits only a GitHub owner/name
  (release.go); `Check` builds the URL with `url.JoinPath`
  (release.go). Asset URLs must be GitHub download hosts, and redirects off
  those hosts are refused (release.go, `githubRedirect`, and the
  `trustedAssetURL` gate in `install.go`, `applyTo`). The asset
  must match the release's own checksums.txt (`applyTo`, the `checksumFor`
comparison in install.go against the listing read by checksum.go), so a
  network attacker cannot
  substitute a binary. The trust anchor is the repo itself: whoever controls
  the repo (or its release pipeline) ships a binary that verifies against its
  own checksums. No external signature (Sigstore/GPG) closes that gap today;
  summary risk 3.
- *Denial of service*: downloads capped at 256 MiB asset (`maxAssetBytes`,
  release.go, `maxAssetBytes`) / 1 MiB compressed checksums archive
  (`maxChecksumsArchive`) / 2 MiB decompressed checksums
  (`maxChecksumsDecoded`) / 1 MiB listing member (`maxChecksumsListing`,
  internal/selfupdate/checksum.go);
  a truncated or hostile mirror fails verification and leaves the running
  binary untouched (`applyTo`).

**B6 (user configs):**
- *Elevation of privilege*: `--repo owner/name` redirects the update channel
  to an arbitrary public repo (after ValidateRepo); combined with the
  self-published-checksum trust anchor above, installing from a hostile repo
  is operator-invoked arbitrary code installation. `agents.json` chooses
  which files toktop reads every second; a same-user writer can point it at
  anything readable, and withdrawing an entry stops the read instead
  of leaving the previous adapter on the store it disowned (M29).

**B7 (agent files, `--agents`):**
- *Information disclosure*: toktop reads whatever transcript roots
  `agents.json` names, plus crush project databases found by walking up from
  a watched cwd, plus (with `--opencode-db`, on by default) the operator-wide
  opencode store. Another local user whose files are readable (shared group,
  overly loose home perms, toktop run as root) has those session counters and
  working-directory tails rendered. `--agents` is off by default for this
  reason (main.go).
- *Tampering*: a writable transcript or crush/opencode database can inject
  dashboard rows the same way ingest can; sanitization still applies at
  ingest-equivalent recording and at render (M2). Planted symlinks out of
  the transcript root or crush project are refused (M29). Separately, a
  writable store chooses its own `cwd` header, so it can claim a session
  that belongs to another project or disown one that does
  (`owns` and `sameDir` in transcript.go); ownership only moves token counts between
  directory rows, it does not cross a trust boundary.
- *Information disclosure*: on Linux the same-engine attribution walks
  `/proc/<pid>/fd` of other processes and reads the kernel TCP tables
  (`socketInodes` in agentusage/peers_linux.go). Another user's pid returns
  nothing (the read
  fails and is reported as unknown), but where pids are readable to the
  operator the remote endpoints of those processes are read into the
  attribution logic. The result is used for a same-engine verdict and is not
  rendered as inventory.
- *Denial of service*: a huge transcript or database is opened read-only and
  queried with bounds (maxSaneTokens 1<<40, agentusage/sample.go);
  JSONL is tailed from the attach point rather than replayed in full
  (agentusage/watcher.go). One transcript record is capped at `maxLineBytes`
  8 MiB with a 64 KiB `appendReaderBytes` fill
  (agentusage/transcript.go, `maxLineBytes` and `appendReaderBytes`, which the record and append paths both read),
  and the ownership scan is capped at
  `ownerScanLines` (agentusage/transcript.go), with a record-free scan refused durably rather than
  re-read every poll. dsh zstd frames are size-capped
  (`zstdMaxFrameBytes`, `WithDecoderMaxMemory` in agentusage/dsh.go).

**B8 (on-disk state, lock-guarded):**
- *Denial of service*: a same-user process that creates `known_hosts.lock` and
  never removes it makes every later toktop wait `storeLockWait` 5s and then
  give up on the *first* connect to any host (`lockStore`, internal/remote/knownhosts.go),
  and the same for `toktop update` against `<binary>.lock`
  (`installLockWait` 5s, `lockInstall`). The stale break is 1 minute
  (`storeLockStale`, `installLockStale`), so a planted lock is a five-second
  stall per attempt and a one-minute-minimum denial, not permanent: once past
  the stale age the break unlinks the file — but only when the pid named in
  the token is not running (`holderAlive`/`pidAlive`, M52), so a lock whose
  holder is alive is waited on rather than taken, and the next caller
  proceeds once it is actually orphaned. The file is not a capability —
  nothing parses its contents to decide who *holds* it (`newToken`: the value
  is diagnostic; the pid half is read only for the stale break's liveness
  check), so planting one buys time rather than authority.
- *Tampering*: closed. A lock that cannot be created fails the guarded work
  closed instead of running it unsynchronized (`lockfile.With`, the
  `!os.IsExist(cerr)` branch returns `cannot take the lock at ...` with the
  create error folded in, `ed86ab38`), so the case M12's "serialized within
  and across processes" was conditional on no longer exists: an unwritable
  directory or a filesystem without an exclusive create errors the pin write
  or the install rather than returning either to last-write-wins.
  `lockStore` still pre-creates the store's directory at 0700 before taking
  the lock, so a first connect does not miss the directory and fail on a
  lock it could have taken. The stale break cannot hand the section to two
  holders either: past `Stale` it requires a dead named pid (`holderAlive`),
  the judged file is claimed by rename and removed only while it still
  carries the judged mtime (`removeIfStale` in internal/lockfile/unlink.go,
  `21c3759`), and both the unlink and its directory flush must succeed
  before retrying,
  with `breakErr` carried to the give-up (`f17f9837`); a forward clock step
  that makes a live lock look stale therefore waits rather than breaking it.
  The other caller, `lockInstall`, is whole on one
  filesystem: `applyTo` (internal/selfupdate/install.go) takes the lock
  around the pre-download `restoreDisplaced` as well as around the install
  rename (2c4ec1ad), so two `toktop update` runs can no longer read each
  other's mid-replace state. The installed path is deliberately missing
  between `installDisplacing`'s two renames, and a recovery that stat-ed it
  without the lock read that as a killed update's debris and renamed the
  peer's displaced binary back over the path the peer was about to write.
- *Repudiation*: neither lock writes an audit line. A give-up is the connect's
  or the install's own error text and nothing more, so "a peer held the
  install lock for five seconds" is an error the operator reads once and has no
  record of afterwards; the same line, from `lockStore`, names the store path
  unredacted because that caller passes `lockfile.Raw` where `lockInstall`
  passes `core.RedactHome` (response readiness, asset: diagnostic log lines).
- *Elevation of privilege*: none. The lock is held by the same user that
  already writes the file it guards, and a lock past the stale age whose
  named holder is dead is broken rather than honored, while one naming a
  live pid is waited on, so the worst a local process gets from planting
  one is the bounded denial above, and never the write.

**B9 (internet -> site Worker, and the page -> the visitor's browser):**
- *Spoofing*: none from the request side. The page is a constant, so a caller
  cannot be answered with a different page than a visitor gets, and the
  favicon and image paths are keyed on a fixed set (`IMAGE_PATHS`,
  site/worker.js) rather than on a caller-chosen key. The residual sits
  upstream of this Worker: whoever can serve the name (a certificate issue, an
  origin compromise before Cloudflare) can serve a different page entirely,
  and nothing here detects it.
- *Tampering / script execution (the one that changed on this pass)*: the page
  carries an inline `<script>` and the policy admits it by hash
  (`SCRIPT_HASH` and the `script-src` entry of `SECURITY_HEADERS`,
  site/worker.js), so the page is no longer scriptless. A caller cannot reach
  that script, because nothing in the response is built from request bytes; the
  exposure runs the other way, which is why it is recorded as a threat rather
  than as a fixed bug. Any future path that interpolates a request value into
  the page, or any edit to the inline script, changes what runs in every
  visitor's origin under a policy that admits the new text only if
  `SCRIPT_HASH` and the served bytes move together. The test recomputing the
  hash from the served page (`site/worker.test.js`, "the CSP admits the
  bar-measuring script by a hash of its served text", beside
  `SCRIPT_SRC_RE`) keeps the two from drifting apart silently, and "the
  bar-measuring script is the page's only script and only writes the offset"
  keeps a second script from arriving. Both were absent from this file before
  this pass (M54).
- *Information disclosure*: `observability.invocation_logs` is off
  (site/wrangler.jsonc), so no request carrying a visitor IP is persisted, and
  the Worker writes no line for a served request (`failRequest` covers
  refusals and failures only). The `method-not-allowed` text answer echoes the
  caller's own path back to the caller and into the bounded refusal log, which
  is a caller learning its own input rather than a disclosure.
- *Denial of service*: the Worker is a CDN isolate; the only caller-controlled
  cost is a request it refuses (405/404/406/500), each served from a constant
  or a short text body, and the refusals are capped per event name
  (`REFUSAL_LOG_CAP`, `loggedPerEvent`) except the one exempt degraded-health
  line (`UNCAPPED_EVENTS`), which is interval-driven rather than
  per-request. A compression build is cached per isolate and keyed by
  `Accept-Encoding` (`representationFor`), so a client offering many codings
  pays for a build once per isolate per coding, and `OFFERED_CODINGS` is a
  fixed set.
- *Elevation of privilege*: none inside the Worker. The site's authority is
  the Cloudflare account behind `make site-deploy` (deployment surface, gap 7),
  not anything a request can reach.

## Existing mitigations map

Controls verified in code, with the threats they cover:

| Control | Covers | Location |
|---|---|---|
| M1: Origin-scoped bearer application. Token attached only to `Allow`-admitted origins, populated exclusively from operator `--add` URLs; `CheckRedirect` refuses the hop outright on any origin change, off an allowed origin, or to a non-http destination, so the header is never carried to the new target, capped at 10 hops; `Set` refuses a token containing CR or LF and leaves the stored one unchanged, so an argv or env value cannot inject a header; `Usable` trims before checking, so a trailing-newline token from an env var or file is stored trimmed and only an interior CR/LF refuses, the two predicates pinned in agreement by `TestUsableAndSetAgreeOnTrimBoundary` (`333e198`). `originOf` drops a trailing dot on the hostname since `915e7fb`, the DNS-root spelling `remote.foldHost` already dropped: an admitted `http://example.com:8080/` now matches a request to `http://example.com.:8080` instead of withholding the token behind a 401 that blamed the key. A port spelled with leading zeros is the same port in every identity fold since `595c03d`: `originOf` recomputes the port through `core.CanonicalPort`, so `http://example.com:08080/` and `http://example.com:8080/` are one origin and the token admission never diverges on spelling. The shared client pool behind the admission is the one `bearer.EngineTransport` (internal/bearer/transport.go since `30e9e91`), whose proxy gate now folds its host the same way (`05ef08a`): NFC, ASCII, trailing root dot dropped, so the selfupdate hosts take the environment proxy under every spelling and a lookalike suffix host takes none | Credential harvesting by scanned ports, forwarded remotes, and probes (B2/B4 disclosure; previous summary risk 1, fixed in commit 21e3feb); credential loss to a redirect target; header injection through a hostile token | internal/bearer/bearer.go, `Set`, `Usable`, `CheckRedirect`, `admits`, `originOf`; internal/bearer/transport.go, `EngineTransport`, `proxyEligible` (host folded NFC with `core.FoldASCII` and the trailing root dot dropped at call time, `05ef08a`), `engineProxy`; cmd/toktop/attach.go, 37; call sites the `bearer.Apply` in provider/discover.go, provider.go and probe.go; tests internal/bearer/bearer_test.go, internal/bearer/usable_test.go | | M2: Terminal escape/control-char sanitizer applied both at ingest and at render time (C0/C1 including UTF-8-encoded C1; bidi overrides/isolates; zero-width format; variation selectors), plus `core.SingleLine` for a field that occupies one cell, one report line or one log line: it folds the newlines and tabs `SanitizeText` keeps for block text into single spaces, because every renderer here measures a cell by its widest line and splits a rendered row on newlines into frame rows. Without it, a sender reaching the unauthenticated ingest endpoint or a process squatting a discovered port could print a line the dashboard reads as its own output ("up 9/9 engines", "agent stopped") and spend row budget that pushes the real rows off the pane. Mixed Latin+Cyrillic/Greek agent names collapse to `anonymous`. Every one of the three renderings applies the sanitizer, including the machine-readable one, so the JSON report is no less sanitized than the frame | OSC/CSI clipboard-cursor-title injection from engines, remotes, and events; a forged own-output line and row-budget displacement in the frame; mixed-script impersonation of agent names (asset: terminal integrity, dashboard integrity) | internal/core/sanitize.go, `SingleLine` 106; ingest side internal/ingest/event.go, the field-clamp block in the event sanitizer (`AgentNameField`, `SingleLine`, `RedactHome`); render side internal/ui/ui.go, internal/ui/plain.go, internal/ui/format.go, internal/ui/agents.go, internal/ui/json.go; model ids go through `core.ModelName` (M34); the `kind` badge folds through `core.SingleLine` before `shorten` cuts it to its fixed cell, because shortening measures cells and strips no escapes, so a hostile engine `kind` carrying an OSC 52 clipboard or CSI run reached the terminal through the one cell that looked fixed-width (`kindBadge` in internal/ui/theme.go, `5bad22f`, pinned by `TestKindBadgeIsFixedWidthInCells`); and the reason phrase an engine or the GitHub API returns is folded to one cell where it becomes an error text (`core.HTTPStatus`, internal/core/truncate.go, called from internal/provider/provider.go, internal/probe/probe.go and internal/selfupdate/release.go), since Go reads that line off the wire and trims only the leading space, so a listener squatting a discovered port could otherwise put a tab or a second line into a message the operator reads; narrow-pane help text grades longest-first to whole words rather than cutting mid-word (`helpWordCut`/`helpShortDesc`/`helpDescWidth`/`helpScrollLabelW`, internal/ui/footer.go, `f615b03`), the throughput title drops its `[t]` hint where `canTimescale` gates the key off (internal/ui/charts.go, `f615b03`), and the first frame names `q quit`/`? help` graded to the pane width (internal/ui/ui.go, `f615b03`); since `7d3d74f` the same fold covers text-mode prose itself, not only rendered fields: `reportError` runs message and hint through `core.SanitizeText` at the last hop in text mode (the flag package's `flag provided but not defined: --x` carries the bare argv token unquoted), while JSON mode keeps the message verbatim because `encoding/json` escapes controls for a pipe consumer (cmd/toktop/output.go, `reportError`), and the direct stderr writers fold too -- usage/flag errors in cmd/toktop/main.go, help and version refusals in cmd/toktop/help.go, completion refusals in cmd/toktop/completion.go, a refused bearer in cmd/toktop/attach.go, the ssh-attach failure there, and the release tag and update failure in cmd/toktop/update.go (`core.SanitizeText`, or `operatorText` -- `logcfg.Field`, `SingleLine` plus cap -- where the value already took that fold), all pinned by `TestTextUsageErrorsStripTerminalControl` in cmd/toktop/terminal_control_test.go; the runtime arm joined them (`913eadf`): direct stderr prints in cmd/toktop/main.go for the ingest close, hot-reload, bearer-refusal and runtime failures sanitize through `core.SanitizeText` at the print, and `outputStatus` folds the error it reports the same way -- an attach failure wrapping an SSH peer's error text, or an ingest error naming a peer address, no longer reaches the terminal with its controls intact (pinned by `TestRuntimeStderrStripsTerminalControl` in cmd/toktop/stderr_control_test.go); the JSON error envelope hint handling unified (`b705599`; `reportError` in cmd/toktop/output.go) and a `TERM=dumb` terminal selects the plain report rather than a boxed one (`3cbff28`); the row caps the renderers apply are named where they hide samples, so a silent cut does not read as 'only two probes ran' while the chart plots the rest (`probesBody` in internal/ui/panels.go and `maxProbeRows` in internal/ui/plain.go print `+N more`, and the compact strip keeps its notice above the fold, `renderMinimal` in internal/ui/footer.go; `4a33862`, internal/ui/ux_caps_test.go); since `65f9a80` that same one-line rule covers the plain report's engine head and host identity too -- `writeEnginesPlain` in internal/ui/plain.go folds label, addr, kind, model, version and error through `core.SingleLine` rather than `SanitizeText`, and `hostSegments` in internal/ui/system.go folds CPU model, OS/kernel, driver keys and values and NPU names the same way, pinned by `TestPlainFrameFoldsNewlinesInSingleLineFields` in internal/ui/plain_test.go, so a newline plus `up   forged` in an engine- or host-supplied field prints as folded text on its own line instead of a second engine row or a forged host line; the compact strip's notice grades to whole actions instead of clipping mid-sentence (`compactNotice` in internal/ui/footer.go, `2f622cc`, pinned by internal/ui/ux_narrow_test.go); since `ffffa71` Unicode line and paragraph separators (U+2028/U+2029) and NEL fold to a space in the `SanitizeText` loop (internal/core/sanitize.go) rather than surviving as invisible glue inside a one-line field, and the three JSON stream readers share the one leading-BOM skip (`core.SkipUTF8BOM` in internal/core/bom.go, `cb3cc84`, over provider poll, provider discovery and the ingest POST; pinned by internal/core/bom_test.go) so the ruling cannot drift between readers; the JSON report's identity and display names are composed to NFC through `jsonText` (`ffffa71`; `jsonText` in internal/ui/json.go over `SanitizeText`, pinned in internal/ui/json_test.go) so a decomposed spelling keys identically for every consumer of the report |
| M3: Ingest body cap 1 MiB + MaxBytesReader | unbounded upload into decode loop (B1 DoS) | post.go |
| M4: Ingest read deadlines: 10 min absolute lifetime, 1 min idle extension, 5 s header timeout, 2 min idle reap, 30 s response write deadline armed before every error/response write (server.go: `newServer` and the `http.Server` field block; post.go: `progressBody` and the per-response `armWrite` closure, which arms the write deadline before every answer and clears it on keep-alive; middleware.go: `wrap` arms the same bound before every answer it writes itself — the 403/404/405 refusals and the recovered panic — and clears it on the way out with a deferred `SetWriteDeadline(time.Time{})`, so a rejection armed through the controller cannot hand the next request on a keep-alive connection an already-expired deadline, the defect `internal/ingest/writebound_test.go` pins). A refusal to arm a deadline is recorded and named since `9c074b6` (`progressBody.armErr` in internal/ingest/post.go: the first refusal rides the 408 `stallReason` and the audit line, so a body no bound ever applied to does not read as a body the server timeout happened to catch; `TestStallReasonNamesArmRefusal` in internal/ingest/server_test.go). The two body bounds (absolute lifetime and the per-read idle extension) are dated on the server's own clock, read once per request through `s.instant` rather than per read through the lock, so a driver that steps the clock (demo mode, `srv.SetNow(demoSrc.Now)`) holds the bound as long as the run does and the replay is deterministic; the response write bound deliberately stays on wall time, because `SetWriteDeadline` takes a real deadline against a socket the OS owns, so a clock a replay never advances cannot be what reaps a stalled answer (post.go, the `armWrite` comment and `progressBody`'s `now` field; server.go, the `SetNow` comment that states the split). Since `a2d5724` the body bounds are dated on arrival against the wall clock (`progressBody` is built with `time.Now` and its deadline/lifetime are set once, before any read), and the virtual clock is consulted only at the end to report a stall (`stallReason`, which still reads `s.instant()`): a sender that sets the clock can no longer extend its own deadline by moving the clock the bound was dated from | slowloris/drip DoS and stalled-response resource pinning (B1); the same bounds becoming a per-run timeline position under a driver that steps the clock, where a fixed gap would measure in microseconds of simulated time and hold nothing; a sender-supplied clock extending the body deadline it is itself judged by (B1 DoS); a second concurrent `Serve` double-accepting on the same listener and racing the first serve's shutdown (`3d00c33`; `Server.Serve` takes the `serving` latch under `serveMu` before `http.Server.Serve` and returns `errServeInProgress`, leaving the first serve untouched; pinned by `TestServeRefusesSecondServeWhileFirstServes`) | server.go, `Serve`, `serveMu`, `serving`, `errServeInProgress`; post.go, `progressBody`; middleware.go `wrap`, post.go `handlePost`, health.go `handleHealth` (audit durations dated `s.instant().Sub(start)` since `d90f54d`, so a demo-mode harness POST replays with its timeline duration; the write/body deadlines above stay wall-clock); tests internal/ingest/server_test.go, internal/collector/replay_test.go |
| M5: Event field caps (an `id` past 128 characters, or one that is nothing but whitespace or control characters, is refused with a `400` naming the field rather than clamped, since the id is the dedup key and a clamped one folds distinct keys onto one stored id; the display fields clamp: agent 64, model 128, via_engine 128, note 512; a kind outside the four known ones is lowercased, sanitized and clamped to 24 runes rather than replaced, so `kind: "banana"` reaches the feed as `banana` (folded to one line by `core.SingleLine`, so a kind cannot add a row); only a kind that is empty or sanitizes to empty becomes `turn`) + a note that is nothing but a working directory reduced to its last two components and folded through `core.RedactHome`, so a pushed path cannot name the account in a dashboard the operator redirects into a file (`shortNote`/`pathNote`, event.go) + token clamp (negative or >1<<40 to zero; a huge fractional spelling that rounds to a whole `float64` is refused rather than stored as the rounded count, `exactWholeInt` over `fractionalFloatRange`/`exactFloatRange` in internal/ingest/event.go, `e452bf0`) + retention caps (512 events, 128 probes per snapshot) + event-id dedup ledger bounded by a 15 min horizon and a 7200-entry cap (`core.AgentIDHorizon` and `core.AgentIDLedgerMax`, the cap sized from `agentIDPeakRate` 8 events/s, internal/core/agentids.go), so a replay stays recognizable past the display ring and the ledger cannot grow without bound. The cap checks stop at the cap since `0a2da94` (`overClusterCap` in internal/ingest/event.go, over `core.GraphemeClusterCount` in internal/core/wordwrap.go, walks at most cap+1 clusters for both the `id` and the `Idempotency-Key` header instead of counting a megabyte line whole, so refusing a megabyte id costs 129 clusters of counting; `TestOverClusterCap` in internal/ingest/clustercap_test.go, pinned against the full-count oracle over flags and ZWJ sequences). An id-less event with no `Idempotency-Key` derives its ledger key from its own content instead of arriving keyless (`core.DerivedAgentID`, `c0f853c`): agent, model, kind, the three counters, span, via-engine, note and the sender's own stamp, hashed as `auto:` plus 16 bytes of SHA-256 (`derivedIDDigest`), over the clamped values `eventFromWire` stored, so a resend collapses in both recorders (`emit` in internal/collector/agents.go and `RecordAgent` in internal/demo/demo.go) and in the ledger the ingest path seeds before either runs (`decodeStream`, internal/ingest/stream.go). Only the key is derived and ledgered; the stored event keeps the empty id it arrived with. The collision it buys is named at the definition and in gap 11: identical counts at one sender instant collide. An `Idempotency-Key` past the `id` field's own 128 graphemes is refused with a `400` naming `bad idempotency-key` before the body is decoded (`clientEventKey` over `core.AgentIDMax`, internal/ingest/post.go, `aa91e04`), so an over-long header is refused rather than hashed at any length, the same cap and answer shape an over-long `id` gets. A sender stamp parses with its RFC 3339 `t`/`z` in either case (`upperStampSeparators`, internal/ingest/event.go, called from `parseEventTime`): the same instant spelled `...t...z` and `...T...Z` is one instant, so the derived key and the skew clamp (M6) judge both spellings alike rather than treating the lowercase one as a distinct, unparsed stamp | memory pinning via oversized or numerous events; wrap of agent totals (B1 DoS/tampering); a dropped event from two ids clamped onto one dedup key; a pushed `$HOME` path in a retained note reaching a shared report; a byte-identical id-less resend after a lost response double-counting against the retained totals (B1 tampering); one instant spelled in two cases deriving two keys or escaping the skew clamp (B1 spoofing) | event.go, the field clamp in `eventFromWire`, the kind fold in its `switch ev.Kind`, the id check in `wireEventID` (over `core.AgentIDMax` 128, internal/core/agents.go), the stamp fold in `upperStampSeparators`/`parseEventTime`, the exact-read in `exactWholeInt`/`parseTokenJSON`, and the note shortener in `shortNote`/`pathNote` (over `foldSenderHome`); core.AgentHistoryLen / ProbeHistoryLen internal/core/core.go; core.AgentIDHorizon / core.AgentIDLedgerMax / `DerivedAgentID` internal/core/agentids.go; internal/collector/agents.go; collector.go; internal/demo/demo.go, `RecordAgent`; internal/ingest/stream.go, `decodeStream`; internal/ingest/post.go, `clientEventKey`; tests internal/collector/idem_replay_test.go |
| M6: Event timestamp skew clamp: stamps >2 min from arrival in either direction reset to arrival time; the degraded health answer spells out the same `retry in %ds` its `Retry-After` header carries (`handleHealth`, internal/ingest/health.go, `83bf30c`), so a probe reading the reason line alone waits what the header says | forged-future stamps pinning the live marker and feed ordering (B1 spoofing); a lagging sender's events refused as outside the retention window; a degraded probe that invents its own retry delay off a header it never read | stream.go; internal/ingest/health.go, `handleHealth` |
| M7: Negative or absurd token counts clamped to zero by `core.ClampEventTokens` on all three counters, and the same clamp inside `Summarize` (`core.ClampEventTokens` in `tokenAcc.add`, internal/core/agents.go, `252ff6e`), so an over-ceiling leg a producer carried past the boundary is dropped from the summary total rather than folded in; an unrecognized `kind` is kept as sent (ASCII-folded, single-line, clamped to 24 runes) rather than replaced, only an empty or sanitized-to-empty kind becoming `turn`, because a sender that spells a known kind with U+0130 or U+212A must not have it silently rewritten into a different kind (`core.AgentKindError` drives a red row) | junk values entering retained state (B1 tampering); a known kind rewritten by case folding into another | internal/ingest/event.go, the `core.ClampEventTokens` calls and the `switch ev.Kind` block; core.ClampEventTokens internal/core/core.go; `Summarize`/`tokenAcc.add` internal/core/agents.go |
| M8: Engine response caps: 4 MiB JSON (`jsonBodyMax`), 8 MiB text (`textCap`), 256-rune error snippets (`core.Snippet`, `SnippetCap`). The JSON cap covers discovery as well as polling: `decodeScanJSON` wraps `resp.Body` in `io.LimitReader(resp.Body, jsonBodyMax)` before `json.NewDecoder`, so a listener that answers a well-known-port scan is bounded by bytes, not only by the 700ms `scanTimeout` window. The tail each decode throws away is bounded too, on every path that discards it: one cap, `bearer.DrainCap` 64 KiB (internal/bearer/body.go; the transport that carries those requests moved to internal/bearer/transport.go in `30e9e91`, `EngineTransport`/`engineTransport` with the proxy gate `proxyEligible`, which folds the request host NFC with `core.FoldASCII` and drops the trailing root dot (`05ef08a`)), bounds `bearer.DrainAndClose` and the post-decode drain in `getJSON` (provider.go) as well as the probe's error-path drain in `postJSONKeyed` (probe.go) -- since `da1c248` every discard path drains rather than closing undrained: the error returns in `postJSONKeyed` (probe.go), `get` and the identification scan in provider/discover.go, `getJSON`/`getText` in provider.go, and `Check`/`fetch` in internal/selfupdate/release.go all call `bearer.DrainAndClose`, so an error body up to `DrainCap` is consumed for connection reuse instead of forcing a fresh dial; the formerly exported `DrainAndCloseUpTo` is deleted (`fdc840f`); since `b804133` that core is bounded in time as well as bytes on every path, not only the streaming ones: `drain` (the unexported core since `c5c547d`, merging `drainUpTo`/`drainCtx` over one `drain(body, limit, ctx)`) runs its bounded copy in the background and closes the body when `drainDeadline` 1s or the context expires (a non-positive limit closes without copying), so a peer that answered headers then paused mid-body no longer holds every poll/discovery caller until the client timeout (1.5s poll, up to 5m selfupdate) -- or past it when the request context outlived the client -- pinning one poll goroutine per tick; the streaming probe readers defer `bearer.DrainAndCloseCtx` with their own byte bound (`probeStreamMax` alone, internal/probe/openai.go and ollama.go; `b84c342`: the scanners read the body itself, with no `io.LimitReader` in front of them, so a stream the scan could legally read drains whole instead of leaving `(body - probeStreamMax)` bytes past the same-size drain budget, and past `probeStreamMax` the drain stops and the connection is not reused -- pinned for both dialects by `TestProbeEarlyExitReusesConnection` and `TestOllamaProbeEarlyExitReusesConnection` in internal/probe/drain_reuse_test.go), now over the same time bound, and `StatusError` reads a bounded `4*core.SnippetCap` snippet before closing, so the status path is bounded the same way (body.go).; `decodeScanJSON`'s successful decode drains its buffered tail the same bounded way (`511b303`) so discovery returns the connection to the idle pool instead of leaving it in TIME_WAIT per candidate port the one synchronous copy this left behind -- `getJSON`'s post-decode drain over `dec.Buffered()` plus `resp.Body` (internal/provider/provider.go) -- now runs through `bearer.DrainReaderAndCloseCtx` over `drainReader` (head reader plus body, internal/bearer/body.go), so an engine that answers one JSON value then pauses mid-body gives up at `drainDeadline` and closes the body instead of holding the poll to the full client timeout (`86b7c65`); and every long-lived engine client -- poll, scan, probe, update -- shares the one transport `bearer.EngineTransport` names (HTTP/2, pooled idle connections), so a peer-closed connection is evicted once from the one pool instead of pinning a corpse in a second pool (`b5f8844`; since `30e9e91` the transport lives in internal/bearer/transport.go, split from `body.go`, and its proxy gate folds the host NFC/ASCII with the trailing root dot dropped like every other trust gate, `05ef08a`: `api.github.com.` and the NFD spelling are the selfupdate host here too, and `github.com.evil.example.` is not); and the engine version probe reads at most `versionBodyMax` 4 KiB where it kept the first 128 graphemes of an 8 MiB scrape on every probe (`ee15e5f`, `probeVersion` in internal/provider/provider.go -- the scan decode also strips one leading UTF-8 BOM before decoding, `2d8fc0a`, `decodeScanJSON` in internal/provider/discover.go). A failure answer now also spells the minted `X-Request-Id` (`b99f547`): `StatusError` names it through `bearer.CorrelationID` (internal/bearer/bearer.go, over `resp.Request`; exported, with the package-private `correlationID` forwarder delegating to it since `7e7d1c3` -- unexported by `f6288fc` and restored when that left the selfupdate spellings uncompiled, though those arms now spell `bearer.RequestID(req)` in internal/selfupdate/release.go, so no production file outside bearer names it, the allowlist row in internal/repogate/deps_test.go), so the audit line joins the engine's own log on the id; an unstamped response spells nothing. A transport failure answers with no response at all, so since `427c1da` the wrapped errors on the provider, probe and self-update paths spell `bearer.RequestID` (the same header read off the request before dialing, `RequestSuffix` rendering) -- the join key survives a refusal, timeout or reset in the same `(request %s)` form. The bytes go to `io.Discard`, so this bounds time rather than memory, and it is what stops an engine that answers correctly and then holds the body open from costing every poll and every 429 the full client timeout; past the cap the connection is simply not reused, which is what closing an undrained body did anyway | memory blowup and log flooding from hostile engines; an answer-plus-endless-tail engine turning each poll into a full-timeout stall and each socket into a fresh dial (B2 DoS/disclosure) | provider/provider.go, `jsonBodyMax`, `textCap`, the post-decode drain in `getJSON`; core.Snippet, `SnippetCap`; internal/bearer/body.go, `DrainCap`, `DrainAndClose`, `drain`, `drainReader`, `DrainReaderAndCloseCtx`, `StatusError`, `CorrelationID`, `RequestID`, `RequestSuffix`; internal/bearer/transport.go, `EngineTransport`, `proxyEligible`; internal/provider/provider.go, `versionBodyMax`, `probeVersion`; provider/discover.go, `decodeScanJSON`; internal/probe/probe.go, `postJSONKeyed`; internal/probe/openai.go, ollama.go, `DrainAndCloseCtx`; internal/probe/probe.go, `DrainReaderAndCloseCtx` via provider getJSON; internal/bearer/body.go, `drainDeadline`; tests internal/provider/drain_test.go, internal/bearer/body_test.go, internal/probe/drain_reuse_test.go; the demo replay dedupes a second `ProbeAll` at one simulated instant (`lastUIProbe` in `ProbeAll`, internal/demo/demo.go, `46e1ce0`) | | M9: Non-finite rejection in metrics (per-value and a family-sum overflow guard) and numeric-text coercion of the vendor's Prometheus text exposition (`parseProm`, `strconv.ParseFloat` behind `finite()`) and its JSON replies, both bounded by the body caps of M8; a counter that goes backwards yields a rate clamped to zero rather than a negative one. Percentage fields documented 0..100 are clamped at the vendor boundary (`core.SatPct`, internal/core/limits.go: a rocm-smi or sysfs util spike of 250, or a cache gauge of 1e300, stores 100 rather than rendering `250%` beside a full bar), and vendor temperatures round to the milli-degree the fields store rather than truncating (`core.SatMilli`, `2b42e52`: 59.9C no longer stores 59899 and classifies under its own warn band). Load averages carry no documented range, so they saturate at the unexported `maxSaneLoad` 100000 through `core.SatLoad` (internal/core/limits.go, unexported since `30e9e91` with `maxSaneMilliC`/`minSaneMilliC`): a corrupt or remote loadavg field of `1e300` stores the ceiling rather than rendering a ~300-digit field and publishing it verbatim in the JSON report, NaN/negative/+Inf collapsing to zero the way `SatPower` treats them. Both call `flexF`/`posFinite`'s drop-non-positive-non-finite rule first, so an absent reading stays absent. An Ollama `size_vram` past `maxSizeVRAM` 16 TiB is clamped to it at the listing boundary (`capSizeVRAM` in internal/provider/ollama.go, `deb8946`), so a hostile daemon cannot poison the snapshot, the JSON report, or the probe-choice scan that reads `SizeVRAM > 0` as loaded with a count no GPU holds, bounded like `CtxMax` for the same reason, and a `CtxMax` itself past the sane ceiling is now refused the same way at the listing boundary (`core.SatCtxMax` over `core.MaxSaneCtxMax` 100000000 in internal/core/limits.go, `eab474c`: the LM Studio and Lemonade arms take `max(ContextLength, MaxContextLen)` through it in internal/provider/openai.go, and the Lemonade float `ctx_size` goes through `core.SatUint` first so a `1e300` spelling collapses to the absent zero instead of saturating to a 2^63-token window; pinned by `TestSatCtxMaxBoundsEngineWindows` in internal/core/ctxmax_test.go and `TestPollBoundsEngineCtxMax` in internal/provider/ctxmax_test.go). An unknown KV share is omitted rather than rendered as `0` (`HasKV`, internal/collector/health.go: a probe that has never reported `kv_cache_pct` carries `HasKV` false and is dropped from the gauge, the plain line and the JSON `kv_cache_pct`, which is nullable in `cmd/toktop/schema.go`; `f8731b9`; a transient `null` on a known engine still reads the last held share). A probe wave replayed into the same `(At, Addr, Model)` slot replaces in place rather than duplicating (`AppendUniqueSorted` with `SameProbe`/`ProbeCmp`, internal/core/core.go, called from `RecordProbe` in internal/collector/probe.go; `112252e`: recording a wave twice leaves the ring as recording it once did, so two rows for one probe cannot both be held). Span and counter sums saturate at their ceilings with negative legs dropped (`080e2e9`): `core.SatAddSpan` (internal/core/limits.go) caps a single over-ceiling leg at `MaxEventSpan` (`min(max(a,b,0), MaxEventSpan)` on the non-positive path) so an accumulator folding spans through it (`core.Summarize`) cannot publish a span the event boundary refuses to carry, and agentusage `satAdd`/`satAdd64` (agentusage/sample.go) drop a negative leg (`max(leg,0)`) so one corrupt record cannot pull an accumulated total back down or read as the `maxSaneTokens` ceiling. A history push at a duplicate instant replaces in place instead of appending (`timedRing.push` in internal/collector/rates.go, `efb87e8`): the newest slot (last while filling, `head-1` once wrapped) is overwritten when its timestamp equals the push instant, so an emit executed twice at one instant -- a driver firing a tick twice, a warm pass on a tick -- leaves the rings as one execution did, matching rates' zero-interval EMA hold. Vendor power readings with no documented range are bounded at the same boundary (`core.SatPower` over `MaxSanePowerW` 100000 in internal/core/limits.go, `d30376b`): `ParseNvidiaSMI` and `parseXpuMetrics` in internal/gpu/parse.go and the AMD hwmon `power1_average` path (`scanAmdHwmon`) in internal/gpu/gpu_linux.go clamp through it, so a `1e300` vendor value stores the ceiling rather than rendering a ~300-digit field or publishing it verbatim in the JSON report, and NaN/negative/+Inf collapse to absent the way `posFinite` treats them. A `ps(1)`-sourced CPU percent on Darwin takes the same `core.ClampPct` ceiling the Linux tick-delta arm already applied (`SnapshotAt` in internal/procs/procs.go, `d30376b`), and a derived used/total share clamps to 0..100 through `core.SatPct` (`core.UsedPct` in internal/core/limits.go, `d30376b`) so a corrupt `used > total` does not render beside a full bar. Windows tick uptime saturates at `MaxInt64` instead of wrapping negative past ~292 years (`durationFromTicksMs` in internal/sysmon/sysmon_windows_host.go, `d30376b`). engine throughput and TTFT means with no documented range saturate the same way (`core.SatTokPS` over `MaxSaneTokPS` 100000000 and `core.SatTTFTms` over `MaxSaneTTFTms` one day, internal/core/limits.go, applied at the `throughput` and time-to-first-token arms of `classify` in internal/provider/provider.go; `f73aa28`): a finite `1e300` gauge stores the ceiling, NaN/negative/+Inf store no reading, and a negative GPU device index in vendor text is refused as a row the parsers skip (`ParseNvidiaSMI`, `ParseRocmSMI`, `parseXpuDiscovery` in internal/gpu/parse.go; `93abcb9`) rather than sorting first as a device that does not exist (`93abcb9`); the Prometheus fast float no longer double-rounds a mantissa past 2^53 -- `fastFloat` (internal/provider/provider.go) hands those rare spellings to `strconv.ParseFloat` and scales the rest by divide-or-multiply rather than one multiply -- `math.Pow10` since `c708289` replaced its hand-rolled `pow10` table -- so `7.1` no longer stores 1 ULP above the correctly rounded value large counters hit (`fa61876`, pinned by `FuzzFastFloat`/`FuzzSplitMetric` in internal/provider/fastfloat_fuzz_test.go) | poisoned counters/rates propagating through history (B2 tampering); a vendor percentage or temperature that disagrees with the bar and band drawn beside it, inviting a triage call on a number no parser stored; an absent KV reading rendered as a real `0%`, or one probe held as two rows, read as two engines (B2 tampering); a negative counter or over-ceiling span leg wrapping or subtracting an accumulated total into a plausible-but-false rate, or a duplicate-instant push holding two points for one instant (B2 tampering) | provider/provider.go, `parseProm` 376, the family-sum guard and the `SatPct`, `SatTokPS` and `SatTTFTms` call sites in `classify`; internal/gpu/parse.go, `flexF`/`posFinite` and the finite check, the amdgpu sysfs walker (`FuzzScanAmdSysfs` in internal/gpu/sysfs_fuzz_test.go, `5ad6cf9`); internal/core/limits.go, `SatPct`, `SatMilli`, `SatAddSpan`, `SatPower`/`MaxSanePowerW`, `UsedPct`, `ClampPct`, `SatTokPS`/`MaxSaneTokPS`, `SatTTFTms`/`MaxSaneTTFTms`; internal/procs/procs.go, the `cpuPercent` arm of `SnapshotAt`; internal/sysmon/sysmon_windows_host.go, `durationFromTicksMs`; agentusage/sample.go, `satAdd`/`satAdd64`; internal/collector/rates.go, the counter-reset clamp and `timedRing.push`; internal/collector/health.go, `HasKV`; internal/core/core.go, `AppendUniqueSorted`, `SameProbe`, `ProbeCmp`; internal/collector/probe.go, `RecordProbe`; internal/ui/json.go, `spanMillis` (saturates at `math.MaxInt64` milliseconds rather than wrapping negative within half a millisecond of the largest duration, `239fda1` — the serialization boundary holding its own end of the clamp the producers already apply); since `d30376b` the same vendor boundary bounds readings with no documented range: GPU board power saturates at `MaxSanePowerW` 100000 W (`core.SatPower` in internal/core/limits.go -- NaN, negative and Inf collapse to zero, so an absent reading stays absent; applied in `ParseNvidiaSMI` and `parseXpuMetrics` in internal/gpu/parse.go and to the amdgpu hwmon microwatt reading in `scanAmdHwmon` in internal/gpu/gpu_linux.go) instead of reaching the `%f` rendering as a ~300-digit string or the JSON report verbatim; since `93abcb9` a negative GPU device index is corrupt vendor text and is refused in the same parsers (`ParseNvidiaSMI`, `ParseRocmSMI`, `parseXpuDiscovery` in internal/gpu/parse.go), so a spoofed `-1` cannot index the device tables as a real device; since `691c3f9` the AMD parsers require the exact `cardN` shape instead of a prefix: `amdCardIndex` (internal/gpu/gpu_linux.go) reads the `N` of an exact `cardN` basename so a connector alias (`card1-DP-1`) is not enumerated as a second card, and `ParseRocmSMI` (internal/gpu/parse.go) skips any key that is not `card` followed by digits only, so `subcard1`, `cardboard`, `card1x` and `card-1` invent no card beside the real one (pinned by internal/gpu/amd_sysfs_card_test.go and internal/gpu/rocm_cardkey_test.go); `UsedPct` clamps an over-total ratio through `SatPct` so a corrupt used > total does not render `250%` beside a full bar; the Darwin `ps` `%cpu` lifetime average passes `core.ClampPct` on the `cpuPercent` arm of `SnapshotAt` (internal/procs/procs.go), as the Linux tick-delta arm already did; tests agentusage/sat_replay_test.go, internal/core/satspan_replay_test.go, internal/collector/emit_replay_test.go, internal/ui/json_test.go, internal/core/limits_test.go (`TestSatPowerBoundsVendorReadings`, `TestUsedPctClampsOverTotal`), internal/sysmon/ticks_windows_test.go | | M10: Probes request 32 tokens at a pinned `probeSeed` 0 (`16df3b6`) and a pinned `probeTemp` 0.0 (`const probeTemp = 0.0`, internal/probe/probe.go, `d0796ce`), Ollama `think=false`, OpenAI `n=1`; the seed and the temperature ride the OpenAI completion, legacy and default shapes and the Ollama options and are dropped together on the reasoning shape, since a model refusing sampling values refuses both the same way, so repeat probes measure the same generation rather than a fresh draw whose noise reads as a throughput regression (`probeSeed` and `probeTemp` in internal/probe/probe.go, `openaiBody` in internal/probe/openai.go, `probeOllama` in internal/probe/ollama.go; a seed alone did not pin sampling on engines that ignore it or honor it only greedily, so temp 0 greedy decoding at the pinned seed is what makes one generation one draw, `d0796ce`); streaming readers stop after 32 observed content/reasoning units or 1 KiB decoded content/reasoning, with a 16 KiB line cap and the 128 KiB `probeStreamMax` drain bound; the `Retry-After` parser behind the 429/503 backoff is fuzzed since `2790227` (`FuzzParseRetryAfter` in internal/probe/retryafter_fuzz_test.go over `parseRetryAfter` in internal/probe/probe.go: every answer inside the 15s-5m floor..cap band, integer and HTTP-date spellings against an independent oracle, repeated parses deterministic) (the scanner reads the body itself and hangs up on the token/content/frame budgets in `overBudget`, internal/probe/probe.go, rather than a `LimitReader` cap; `b84c342`). Non-stream OpenAI JSON over 16 KiB is rejected. Reported token counts trusted only up to 128; fixed prompt, model-id cap `core.ModelNameMax` 256 (M34, the same constant the provider layer stores ids under), embed/rerank filtering (bare family ids `bge`/`e5`/`gte` -- the id itself or the token before the first `-`/`_` separator -- refused since `764f5be` in `skipProbeModel`, internal/probe/model.go, checked in both `SelectModel` and `Run` and fuzzed in internal/probe/model_fuzz_test.go, so an engine listing only `bge` cannot turn every probe wave into a billed generation POST for a rate that cannot exist), 429/503 backoff 15s–5m, widened since `9a1f1d2` (`postJSONKeyed` in internal/probe/probe.go): the rest of the transient 5xx family (500/502/504 from a gateway fronting the engine) takes the same floor class, honoring a gateway `Retry-After`, and a 3xx takes `retryAfterNotFound`, because the probe client refuses the replay (`ErrUseLastResponse`) and without the floor the cadence re-POSTed a refused generation every `ProbeBackendGap` for the life of the run (a 404 from the generation endpoint backs off at the same `retryAfterDefault` floor, `retryAfterNotFound`, since `deb8946`: the model id no longer resolves, a state that does not heal in seconds, and without the backoff the 10s auto-probe tick re-POSTed that dead id -- each one a billed POST against a gateway -- forever; a 401 or 403 backs off at that floor too (`retryAfterAuth`): the bearer token is process-wide and set once at startup, so a missing, wrong, or revoked credential cannot heal inside the run, and without the backoff the tick re-POSTed the same refused generation for the life of the run, each one a request a gateway counts whether or not it generates; the 404 and 401/403 stay in the error text, and a date-form `Retry-After` rounds its remaining wait up to the next whole second in `parseRetryAfter` since `2308e1b`, because the IMF-fixdate instant is the truncated start of its second and every client retrying at that truncated second crosses the boundary together), and a wave cap of 4 backends per wave with a rotating cursor, so one `--probe` tick on a wide fleet cannot fan out one billed generation per backend at once. The OpenAI request-shape walk (`postOpenAI`) records the shape that answered per engine base URL (`shapeMemo`) and starts the next walk there, so an engine that rejects a cap field is not made to reject it again on every wave for the life of the run; a refusal drops the entry only while it names no shape beyond the refused one (`forgetShapeUpTo`), so a concurrent probe that just raised the memo keeps its proof instead of being walked again (`internal/probe/openai.go`, `forgetShapeUpTo`). The memo itself is bounded at `shapeMemoMax` 64 entries with oldest-first eviction (`shapeMemoOrder`), so a memo keyed by a caller-supplied base URL cannot grow one entry per endpoint for the life of the process; a forgotten shape costs one re-walk, never correctness. Without the memo, `--probe` against a strict engine costs up to four requests per wave, three of them refusals that generate nothing but a gateway in front of the engine still counts every request it forwards. One logical generation carries one `Idempotency-Key` across every retry of it (`8721b23`): `newProbeKey` mints 16 `crypto/rand` bytes hex-encoded once per `Run` (an empty key on rand failure POSTs without the header rather than failing the probe), `postJSONKeyed` sets it on both dialects, and the OpenAI shape walk in `postOpenAI` re-presents the same key on every shape, so a gateway honouring it collapses a retry whose first attempt generated before its response was lost (or drew a refusal only after dispatch) onto one billed generation instead of billing the walk per attempt; distinct logical probes mint distinct keys and nothing is stored server-side by toktop, so two waves are never collapsed into one (`internal/probe/idempotency_test.go`). The wave's cadence floor (`ProbeBackendGap` 10s) and the 429/503 backoff deadline are dated on the collector's own clock (`c.instant()` in `probeWave`, internal/collector/probe.go), not on a second wall-clock read: the gates have to be measured against the same timeline every other gate in the wave reads, or a run that steps its own clock (demo mode, `SetNow`) measures a ten-second floor in microseconds of simulated time and holds nothing. In a run that does not step the clock the value is `time.Now()`, which carries a monotonic reading, so an NTP step of either sign still leaves the wait the length the engine asked for. The generation itself stays on wall time, because that part is real I/O and its elapsed time is not a position on the run's timeline. A wire-reported `eval_duration` is passed through `nanoseconds`, which returns zero for a negative value, one outside the int64 nanosecond range, or one beyond `maxEvalDuration` 24h, so a count that would wrap into a plausible duration cannot reach `fitEvalDuration`'s band rescale and report a throughput the engine never claimed. The startup wave the first armed tick is owed is no longer at the mercy of discovery order: `ArmStartupProbe` (called where the `--probe` ticker is armed, cmd/toktop/main.go) records that the ticker will run, a poll that finds no probe target latches the key in `probePend` and the tick pays it once a target appears, and a wave that examines the key clears it in `probeWave` (`b57f1cd`; internal/collector/collector.go, health.go, probe.go) — before it, a backend discovered after the first tick waited a full cadence with no probe row and no record that one was owed | Limits client work and reduces B2 compute/spend amplification; request parameters and closing a response do not guarantee that a backend stops generation or billing; a hostile engine's reported durations cannot wrap into a plausible rate (B2 tampering); repeat probes of one engine measure one pinned generation rather than a fresh draw (B2 tampering, dashboard integrity) | internal/probe/probe.go, `probeSeed`, `newProbeKey`, `postJSONKeyed`, `retryAfterNotFound`, `parseRetryAfter`; internal/probe/openai.go, `postOpenAI`, `openaiBody`, `shapeMemo`, `shapeMemoMax`, `shapeMemoMu`/`shapeMemoOrder` and `forgetShapeUpTo`; internal/probe/ollama.go, `probeOllama`; tests internal/probe/idempotency_test.go, internal/probe/probe_test.go (`TestRunOpenAINotFoundBacksOff`); internal/collector/probe.go, `probeWave`; internal/collector/collector.go, `ArmStartupProbe` and `probePend`; internal/collector/health.go, the `probePend` latch; internal/probe/probe.go, `probeClock`/`SetNow` (`d4f7a49`: the date-form Retry-After in `parseRetryAfter` is measured against the injected clock, so a replay on a seeded timeline waits the same backoff; the generation's own elapsed time stays on the wall clock; since `223811a` the sample stamp `ProbeSample.At` is taken from `probeClock.Now()` as well (the `probeInstant()` wrapper was deleted in `c708289` and `Run` calls the clock directly) -- `Run` in internal/probe/probe.go -- and both dialects take TTFT as `time.Since(start)` from the monotonic start they pass in (`probeOpenAI` in internal/probe/openai.go, `probeOllama` in internal/probe/ollama.go), so a replay stepped on a seeded timeline lands its rows on that timeline instead of the wall instant the process happened to run at, while elapsed decode time stays a real measured duration; pinned by `TestRunStampsSampleOnInjectedClock` in internal/probe/probe_test.go); a probe POST that keeps hammering a wedged engine on transient 5xx or redirect responses every poll now backs off instead (`9a1f1d2`; a redirect is a `retryAfterNotFound`-class sample, `retryAfterNotFound = retryAfterDefault` in internal/probe/probe.go; a cancelled wave no longer parks behind the semaphore wait, `053ad97`, `postJSONKeyed` in internal/probe/probe.go) | | M11: Poll/scan/probe timeouts (700ms/1.5s/30s) + context-bounded requests | hung-engine DoS (B2/B3) | discover.go; provider.go; probe.go | | M12: TOFU host-key store with loud change refusal, 0600 file in 0700 dir, writes serialized within and across processes (mutex plus `known_hosts.lock` over the whole read-modify-write, stale locks broken only past their age **and** a dead named pid, and a lock that cannot be created fails the work closed; M52), temp-file plus rename whose directory flush is checked, not assumed: `core.SyncDir` returns the reason it could not flush, and `syncStoreDir` (knownhosts.go) turns it into the write's own error, so a first-contact pin that is in place but not durable fails the connect rather than printing the `first use ... pinned to` line it cannot stand behind; the write is not undone, and a copy that could not be refreshed stays the warning it was (`writeBackup`). The same rule serves the self-update install, where the `core.SyncDir` calls inside `install` (the Unix path) and `installDisplacing` (the Windows path, where the running image is moved aside first) report a rename that could not be made durable as an install failure with the new binary already in place, and the restore in `restoreDisplaced` reports the same for the rename that puts a displaced binary back, on both platforms; there is no named helper for it in this package, and the flush is not skipped on Windows (install.go calls it on both paths), so a rename the platform does not journal is flushed as well. Unparsable, conflicting-duplicate or record-free stores fail the read. A copy beside the store is stale by pin content, not mtime (`staleStoreCopy` compares the parsed pins of store and copy by `pinKey` since `fb27146`): a copy write that failed after the same tick stamped both files leaves a `.bak` that parses and is not older yet lacks the newest pin, and a restore from it would silently re-trust that host; differing bytes with differing host spelling or comments still hold the same pins and cost nothing, and an unparsable store leaves the parseable copy untouched rather than overwriting the recovery copy with damage. The repair copies beside the store (`known_hosts.bak`, the displaced copy) are consulted and restored only where `interruptedWrite` finds the marks of a write that did not finish, so a store an operator deleted on purpose re-pins on the next connect instead of having the key they just rejected silently pinned back; the first-use line now names both backups at the moment the pin lands -- host, key, fingerprint and `backupPath(path)` and `displacedPath(path)` with an instruction to copy them out of the store's directory, since the backups share the store's failure domain and losing them means re-pinning on first contact; both rather than the backup alone, because a restore reads the freshest copy that parses (`copiesByRecency`), so naming only the backup sends the operator out of the directory with the older file on a host where the displaced copy is the only one holding a pin (`99fd7cd`; `tofu` in internal/remote/knownhosts.go, pinned by `TestTOFUPinNamesItsBackupOnFirstUse` in internal/remote/hostkeypin_backup_test.go; docs/RECOVERY.md, 'The backup beside the store shares its failure domain'). A pin is written in the NFC spelling its folded key is read under (`norm.NFC.String(hostname)` in `tofu`, internal/remote/knownhosts.go, `a4ecb9a`; `TestTOFUPinsHostInNFCSpelling` in internal/remote/knownhosts_unicode_test.go), so a host dialed decomposed is not pinned under a spelling no byte-splitting reader (ssh included) was handed | silent MITM after first contact (B3 spoofing); lost pins under concurrent Connect, in one process or two; corruption or an appended line read as a shorter store, forcing a re-TOFU; a deliberate re-pin undone into the rejected key; a pin or an install announced as durable that a crash can take back; an operator restore left unsettled because only the dashboard path reached `CheckStore`, so the runbook's `toktop --version` restore step did nothing while printing the version as success (`versionStatusMode`/`settleStoreOnVersion`, cmd/toktop/main.go, `0bcb94e`), and an `update` refusal leaving that copy damaged through every update until some other run dialled an ssh host (`remote.CheckStore` in `runUpdateMode`, cmd/toktop/update.go, `2575f7b`) | knownhosts.go, `readKnownHosts`, `interruptedWrite`, `clearInterruptedWrite`, `restoreStore`, `settleOperatorRestore`, `replaceFile`, `syncStoreDir`, `writeBackup`; internal/selfupdate/install.go, `install`, `installDisplacing` and `restoreDisplaced`; core/fs.go, `SyncDir` | | M13: Banner deadline lifted only on complete version line; 15s command timeout; keepalive with bounded probe waits; SupportedAlgorithms (no ssh-rsa SHA-1 / DSA; ML-DSA host keys admitted since x/crypto v0.58.0 (v0.61.0 at HEAD, `8d22502`; the admitted set is unchanged)); `agentDialTimeout` 2s bounds the wait for a wedged ssh-agent to answer a dial, so a machine with an agent configured and none running still reaches the password prompt; forwardDialTimeout 8s. A `Forward` bind failure and a relay `pipe` failure audit through the same rate-limited `auditForwardFailure` the dial path uses (`ssh forward bind failed` in `Forward`, the second pipe error routed beside the first, and the relay cap named by `errRelayCap` on the cap arm; `aac7dee`, internal/remote/forward.go), so a forwarded port that never becomes reachable indoors -- a listener already taken, a peer that pauses mid-stream -- leaves the one audited line a dial failure leaves instead of being discarded silently. A forwarded port whose `Accept` keeps failing is paced instead of hammered: the gap starts at `forwardAcceptRetry` 100 ms, doubles per consecutive failure, is capped at `forwardAcceptRetryMax` 5 s, is spread over a tenth-to-full jitter range by `acceptBackoff` so several forwarded ports failing on one system condition do not retry in lockstep, and resets to the base gap the moment one accept succeeds | trickle/silent-peer hangs (B3 DoS); weak host-key algorithms; hung tunnel dial (B3b); a wedged agent pinning the connect past the prompt (B4 DoS); a forwarded port stuck refusing to accept spinning at ten wakeups a second for the life of the client, burning a core while every dashboard poll against it times out (B3b DoS); and the client teardown itself runs once under `sync.Once` (`closeOnce`/`teardown` in internal/remote/client.go, `a86fe69`): a second concurrent `Close` waits for listeners and the keepalive goroutine instead of returning over a half-torn client whose poll the next tick still reads | internal/remote/client.go, the `handshakeConn` type and its `Read`, `bannerTimeout`, the `SupportedAlgorithms` filter and `closeOnce`/`teardown`; internal/remote/auth.go, `agentDialTimeout` and the platform dial in auth_notwindows.go / auth_windows.go; internal/remote/forward.go, `forwardDialTimeout`, `forwardAcceptRetry`, `forwardAcceptRetryMax`, `acceptBackoff` and the `relay` loop |
| M14: Local-only defaults: forward listeners on 127.0.0.1, ingest on 127.0.0.1:8420 | accidental network exposure (B1 widening; B3b stays local) | client.go; main.go |
| M15: Routable-bind warning at ingest startup | silent widening of B1 to the network (visibility control; the widening itself remains possible) | cmd/toktop/endpoints.go, `routableBind` |
| M16: Remote shell scripts: static bodies, only locally generated integers interpolated; no secret material sent to remote scripts. The vitals script reads `/etc/os-release` as data (`sed` extraction of `PRETTY_NAME`, `vitalsScript` in internal/remote/stats.go) and never sources it: sourcing would execute the peer image's file as shell code in the peer's login shell on every poll, with `$(...)` expansions running even when the value is unused (`3ac42bb`, pinned by `TestScriptSectionsCoverParser` asserting no `. /etc/os-release` in the script). The shell word the restore path builds is fuzz-pinned the same way (`7a9d5a4`; `FuzzShellWord` in internal/remote/restore_fuzz_test.go, beside `FuzzParseVitals`/`FuzzDiscoveryOutput`/`FuzzParseTarget`/`FuzzParseSSHConfig`, and the ssh_config Host glob itself since `c82ba83` (`FuzzPatternMatch` in internal/remote/fuzz_test.go over `patternMatch` in internal/remote/target.go: deterministic, no-wildcard patterns compare equal, lone/all-star patterns match everything) -- pinning the matcher a peer-shaped Host line is judged by, so a hostile pattern cannot steer the include decision nondeterministically); since `cb73904` the three script bodies themselves are gated as POSIX sh -- `TestRemoteScriptsArePOSIXShell` (internal/remote/remoteshell_test.go) writes `vitalsScript()`, `procScanScript()`, `netTCPScript` and `netTCPScriptFor` to temp files and runs `sh -n` plus `shellcheck -s sh` over each when both are on PATH (a host with neither skips, as the workflow gate skips its `bash -n`; the Linux CI leg carries both), so a bashism fails the build instead of failing only on the peer whose shell refuses it and reporting zero vitals with no error naming the script | command injection into remote shell (B3 elevation); a peer-controlled os-release executing as the peer account on every poll | discover.go; stats.go, `vitalsScript`; internal/remote/restore_notwindows.go, `shellWord`/`restoreCommand`, internal/remote/restore_windows.go, `powershellWord`; test internal/remote/remoteshell_test.go (`TestRemoteScriptsArePOSIXShell`) |
| M17: Password prompt gated on TTY; encrypted keys skipped with guidance. A remote's stderr is quoted into a local error only as a sanitized tail of `stderrTailClusters` 300 grapheme clusters (`stderrTail` and `stderrTailClusters`, internal/remote/session.go, over `core.TailClusters`), and that error string is home-folded before it reaches a frame the operator is told to paste into an issue (internal/remote/stats.go, the `core.RedactHome(core.Snippet(...))` on the failed-poll path, with the peer account dropped by `RedactUser`), so a hostile remote cannot flood the local error or put an operator home path into a diagnostic report through a command that fails | credential handling in headless runs (B4); unbounded remote-chosen text in a displayed error, and a home path in a reported one (B3/B4 disclosure) | internal/remote/auth.go, `answerPasswordPrompt`, `loadSigner`; internal/remote/session.go, `stderrTail`; core/truncate.go, `TailClusters` 49 (fuzzed since `2521f20` by `FuzzTailClusters` in internal/core/tail_fuzz_test.go: the whole-cluster suffix oracle over arbitrary text, a stranded leading ZWJ dropped, invalid UTF-8 never emitted, nil/negative caps empty). Since `cc859cc` the key read itself is capped: `loadSigner` (internal/remote/auth.go) reads under `maxPrivateKeyBytes` 1 MiB through `io.LimitReader` and refuses an over-cap file by basename, so a padded key file is no longer read whole on every connect and reconnect |
| M18: Self-update verification: ValidateRepo (owner/name charset, no path/query), url.JoinPath, GitHub-host asset URLs (the trailing-dot DNS-root spelling folded since `915e7fb`: `githubDownloadHost` drops it, so `github.com.` is the host already trusted and a release URL spelled that way is not refused over case or root dot), redirect pin, refuses without checksums asset, SHA-256 match required before rename, 256 MiB size cap, 1 MiB fetched checksums-archive cap with a 2 MiB decompressed cap and a 1 MiB listing cap (`maxChecksumsArchive`, `maxChecksumsDecoded`, `maxChecksumsListing` in internal/selfupdate/release.go and checksum.go), temp-file-plus-atomic-rename install. The release fetch authenticates at the first non-blank of `GITHUB_TOKEN`, then its `GH_TOKEN` fallback (`TokenEnv`/`TokenFallbackEnv`/`TokenEnvVars`/`githubToken` in internal/selfupdate/release.go, `e3f3e5d`), the same fetch and the same checksums verification either way, so a shell that exports `GH_TOKEN` for `gh` authenticates instead of falling to the anonymous rate limit a blank winner falls through to the next source and an interior line break in the winning value is refused by name, and the token is sent only to api.github.com (`githubRedirect` strips it off that host), rather than widening what verifies. `checksums.txt` records are read by the format's own shape rather than by whitespace: a fixed 64-character hash, the one separator `sha256sum` writes after it, then the name as the rest of the line, with a trailing carriage return dropped with the line. A line that does not parse reports no hash, and a missing hash refuses the install, so a listing an attacker cannot parse fails closed rather than passing an unverified asset. `toktop update --check` prints `rel.HTMLURL` for shell capture, and that page URL is held to the same GitHub-host rule as an asset (`TrustedReleaseURL`); a release naming no GitHub page is reported and nothing is printed for the `url=$(toktop update --check)` capture the help screen documents The https-port test in `TrustedReleaseURL` canonicalises through `core.CanonicalPort` since `595c03d`, so `https://github.com:0443/` is the trusted host on the trusted port and a leading-zero port on any other port stays refused. The installed binary's own hash is read the same fail-closed way (`fileChecksum` in internal/selfupdate/checksum.go, `43dc290`): a close failure on a network or FUSE mount, where a delayed read error surfaces, is a failed read rather than a hash of possibly truncated bytes compared as current; on the publishing side the `attest` job now refuses an empty asset download (`141553e`; the fetched-assets count in .github/workflows/release.yml fails the job when the download fetched nothing) so it cannot attest nothing and report success -- the updater still verifies against the release's own checksums alone and reads no attestation (SECURITY.md) | path traversal / SSRF / tampered/truncated/unbounded/gzip-bomb downloads reaching execution, and a release-supplied URL captured into a shell variable (B5) | release.go, `ValidateRepo`, `Check`, `githubRedirect`, `TrustedReleaseURL`, `githubToken` and `TokenEnvVars`; internal/core/endpointkey.go, `CanonicalPort`; checksum.go, `checksumFor`, `checksumRecord` and `fileChecksum`; install.go, `applyTo`; cmd/toktop/update.go, `reportRelease`; since `2790227` the trust gate is fuzzed (`FuzzTrustedReleaseURL` in internal/selfupdate/trustedurl_fuzz_test.go over `TrustedReleaseURL`: determinism, https-only, no userinfo, default port, download-host fold, and agreement with `githubRedirect`) |
| M19: Flag validation exits 2; `--interval` below 50ms or above 1h rejected (bare numbers are nanoseconds); set-but-invalid `TOKTOP_COLUMNS`/`TOKTOP_LINES` (outside 41-1024 / 21-512) exit 2 under `--once` (and are named as ignored without it); non-TTY stdout aborts the live dashboard; a missing `agents.json` is a no-op but a malformed one exits 2 rather than watching a reduced agent set; unknown `TOKTOP_*` env warned, and a near-miss of a foreign name this build reads (`GAUNTLET_HOME`, `XDG_CONFIG_HOME`, `OMNIROUTE_API_KEY`) named by `warnMisspelledEnv` under a rune-counted length gate -- `utf8.RuneCountInString(name) >= nearMissMinLen` since `e8705f2`, where a byte count admitted a short multibyte name the eight-character gate exists to keep out (`cmd/toktop/validate.go`, `warnMisspelledEnv`/`nearestName`); `make demo`/`make run` print one static `--once -o text` frame where stdout is not a terminal (`[ -t 1 ]` in the Makefile, `63f3425`), the same test the binary's `tty_required` refusal makes, instead of failing the documented first run in a pipe; empty `--ingest` rejected; `--add` userinfo, query and fragment rejected; `--origin` parsed as RFC3339 or Unix seconds and refused when malformed, in a `--demo` run only (`resolveOrigin`, which returns no error for any value outside demo mode because the flag configures the demo timeline and nothing else, so `warnIgnoredFlags` already names it as not in force); both `--seed` and `--origin` named as having no effect without `--demo`; startup config line redacts bearer | misconfiguration acting as silent security-relevant behavior change: empty ingest bind exposing every interface, unitless `--interval 1` hammering engines, oversized `--once` frame OOM, a silently reduced `--agents` watch set, a `?api_key=` credential in argv and in every rendered surface, and a demo replay that differs from the capture it was meant to reproduce; a set-but-unusable `USER`/`USERNAME` login or a relative Windows `LOCALAPPDATA`/`APPDATA` silently skipped at startup, so the session falls back for no stated reason. Two tails since this row: `remote.IgnoredUserEnv` (internal/remote/client.go) and `agentusage.IgnoredDataDirEnv` (agentusage/datadirenv_windows.go) name that ignored variable from `validateEnv` (cmd/toktop/validate.go, `e79ea98`), and Since `aadbf30`/`6eb1f00`/`a4ecb9a` the flag and identity trims are ASCII-only (`core.TrimASCIIWS` in `parseAdd`, `validateIngestAddr`, `validateSSHKeyFlag`, the `TERM` arm, `frameEnv`, `canonicalTool`, `EndpointKey`), so a Unicode-space padding refuses or stays distinct instead of aliasing the bare value (an `--ingest` value carrying whitespace anywhere is refused rather than reaching `SplitHostPort`, and `a95003f` widened the same trim to `validateOnceEnv` and the agent identity strings in agentusage/definitions.go and internal/core/endpointkey.go); since `2624e5d` a malformed locale value falls through to the next variable (`displayTagFromEnvLookup`, internal/core/locale.go) instead of pinning the category to the root. The JSON error envelope deduplicates its hint against the message the way text mode does (`reportError`/`usageFail` in cmd/toktop/output.go, `b705599`) while an explicit `--output json` dashboard failure reports as the envelope on stderr (`runTUI`'s `jsonOut` in cmd/toktop/main.go); since `ba9c8ae` those two ignored-variable readers and the two `XDG_DATA_HOME` probes beside them trim with `core.TrimASCIIWS` (internal/core/fold.go) rather than Unicode `strings.TrimSpace`, so a value padded with a Unicode space is a set-but-unusable variable named at startup instead of trimming clean and being taken as the path or login it does not spell | validate.go validateFlags, validateOnceEnv, validateIngestAddr, warnIgnoredFlags, parseOrigin (bounds collated and localized in `e91b5f1`); cmd/toktop/endpoints.go validateAddURL; cmd/toktop/config.go `logActiveConfig`; internal/remote/client.go `IgnoredUserEnv`; agentusage/datadirenv_windows.go `IgnoredDataDirEnv`; cmd/toktop/output.go `reportError`, `usageFail`; internal/core/fold.go `TrimASCIIWS`; cmd/toktop/validate.go `frameEnv` (the `TOKTOP_COLUMNS`/`TOKTOP_LINES` read trims ASCII-only through `core.TrimASCIIWS` since `7e7d1c3`, where `strings.TrimSpace` also stripped a Unicode-space padding the Atoi-and-bound oracle does not and silently accepted an em-space-padded width as set) | | M20: Supply chain: govulncheck in CI, Dependabot, SHA-pinned workflow actions, SBOM in releases, tag-name identifier check, the release-source gate (M37), and three drift gates that make the CI build matrix, its build tags and its build environment answerable to the Makefile targets the release job runs (`make check-ci-platforms`, `make check-ci-tags` and `make check-ci-env`, each run by the step named for it in .github/workflows/ci.yml), so a platform that stops being vetted in CI cannot silently keep being published. A fourth gate, `make check-workflow-shell` (.github/workflows/ci.yml, the `analyze this workflow's own run blocks` step, the `check-workflow-shell` target and `scripts/workflow-run-blocks.awk`), runs shellcheck over the bash in every workflow `run:` block: that block is the shell code every merge gate is reached through, yamllint parses the document around it and biome does not read it, so a quoting slip in the step that installs zsh and fish and then calls `check-shell` was a gate that installs less than it says and reports a pass. Shellcheck gained `add-default-case` and the generated completion's word-dispatch case spells its empty default (`1ffc727`; `SHELLCHECK_ENABLE` in the Makefile, cmd/toktop/completion.go), the bench gate refuses an always-skipping benchmark run (`538cc01`; `check-benchmark-modes` in the Makefile) and since `8464806` any partial skip too -- a parent benchmark one of whose sub-benchmarks always skips leaves both the deduped total and the top-level count whole while measuring less work than it claims, so the gate refuses any `SKIP: Benchmark` line and any measured line naming an always-skipping benchmark (`BenchmarkZZGateProbeSkip` planted by `TestBenchGateRefusesAlwaysSkippingBenchmark` in internal/repogate/benchmark_modes_gate_test.go; the permanent fixture committed at `d067d91`, deleted by the `1add742` refresh pass because it made every `make bench` over `internal/ui` refuse, was resurrected as a permanent fixture by `2575f7b` and deleted again by this pass for the same refusal, and the planted probes are what cover the refusal now; the sub-benchmark twin joined it at `141553e` -- committed permanently, then deleted by this pass after it made every `make bench` over `internal/ui` refuse and failed `TestBenchGatePassesEmptySubBenchmarkParent` with a skip line naming the fixture itself; `TestBenchGateRefusesSubBenchmarkSkip` plants, runs and cleans the same shape per run, and the three bench-gate tests pass with no fixture on disk) and since `228320f` the flag package's other spellings of the same wrong-mode figure too -- `--bench=. --race`, `-test.bench=. --race`, `--cpuprofile`/`-test.cpuprofile`, `--asan`, `--gcflags`, `--msan` -- each pattern in `check-benchmark-modes` (the Makefile) allows a second dash and the optional `test.` prefix, pinned by `TestBenchmarkModesGuardRefusesWrongModeSpellings` in internal/repogate/benchmark_modes_gate_test.go, so an instrumented figure cannot ride past the guard under a spelling `go test` accepts; since `99ee760` the same gate keys on a non-name character before the dash, so a quoted `"-bench=."` or `'-bench=.'` stray in a Makefile or workflow `go test` line refuses like the unquoted spelling (the shell strips the quotes before `go` sees the flag), while `-benchmem`/`-benchtime` alone stay allowed, pinned by the quoted-bench cases in `TestBenchmarkModesGuardRefusesWrongModeSpellings`, and the allocation-budget set is named in `ALLOC_BUDGET_TESTS` in the Makefile so a retag or rename that drops one out of the `-run` regexp refuses there rather than passing on the race run alone; and the history gates likewise refuse a silent skip on an unreadable history (`97fcd8a`; `check-silent-skips` in the Makefile runs in `make check` beside the repogate history tests, which fail naming the shallow cause instead of skipping past a range they compared nothing of; a source export keeps its named skip; since `42684e7` the same refusal covers a git checkout whose named tag does not carry the file or constant being compared (`owedToChangelog` in internal/repogate/changelog_test.go, twins in internal/repogate/json_report_test.go and internal/repogate/openapi_test.go, pinned by `TestHistoryGatesRefuseSilentSkips` in internal/repogate/silent_skip_gate_test.go) and the long `ci.yml` test steps print their wall-clock seconds without masking the test exit status), and the toolchain pin is Go 1.27.5 with `golang.org/x/crypto` v0.61.0 (`8d22502`, `706f8af`, `71827ac`; go.mod, .github/workflows/ci.yml), and since `ed73436` the deploy/install paths check `perl` before the lock (`check-site-tools` ordering the `command -v perl` line before the deploy lock in the `SITE_GUARD` block, `make install` refusing a perl-less PATH before `sync_path` flushes the staged binary, and `make check-ci-env` proving every later workflow env pin agrees with the required pin except the per-step `CGO_ENABLED` carve-out; Makefile), and the release binaries' hardening is verified on the shipped bytes rather than trusted from the flag strings (`74bf38f`; `TestReleaseBinariesCarryHardeningFlags` in internal/repogate/hardening_gate_test.go builds one platform of each shipped format through the release recipe and reads back PIE with full RELRO and a non-executable stack on linux ELF, `DYNAMIC_BASE`/`NX_COMPAT` on windows PE and the PIE header flag on darwin Mach-O, so dropping `-buildmode=pie` or `-bindnow` fails the gate instead of publishing a plain binary under the same asset names; the same commit keeps the checksums archive's `--mode=0644` tar spelling off the repro-check source staging, whose directories need their execute bits to extract and clean up). The extractor writes one file per block under `dist/`, named for the workflow and the line the block starts on, so a finding points at a step and a `# shellcheck disable` scopes to that step; the gate refuses a tree where the extractor read nothing, and the `awk` itself is pinned by `internal/repogate/workflow_shell_gate_test.go`, which is what keeps a silently broken extractor from reporting a clean tree over steps nobody analyzed. CI runs with `permissions: contents: read` (.github/workflows/ci.yml, the workflow-level `permissions` block) on `windows-2025`, pinned to `PLATFORMS` by `make check-ci-platforms` after the `windows-2022` image retired; the python lint tools install only from `scripts/requirements-dev.txt` under `--require-hashes --no-deps` (Makefile, `scripts-env`; the pins and their sha256 hashes are the whole closure, so a wheel with no listed hash refuses rather than installing unchecked); Ruff's T20 print selector is selected with per-file carve-outs only for the two CLI scripts whose stdout is the product (`fbfca10`; pyproject.toml `[tool.ruff.lint]` `select`, `[tool.ruff.lint.per-file-ignores]` naming scripts/screenshot.py and scripts/check_python_licenses.py for `T201` alone, so a print in any other `scripts/` module fails the gate), and the mccabe cap that gate also enforces (`[tool.ruff.lint.mccabe] max-complexity = 6`) still holds for `render` after its save-failure naming moved to `_save_image` in scripts/screenshot.py (`43dc290`); the site deploy path additionally refuses before taking `.toktop-site/site.lock` when no Cloudflare credential is present (`SITE_GUARD`, cred-then-lock ordering pinned by `make check-site-tools`), so a credential-less checkout cannot write a deploy marker for a deploy that never authenticates, and since `107520a` the same preflight refuses a half-credential in either direction — a token with no account id, or an account id with neither a token nor a wrangler OAuth store — rather than letting wrangler fail at the platform call after the marker is written; the changelog-covers gate refuses a shallow clone rather than passing over a range it cannot measure (`762022f`; Makefile, `check-changelog-covers`, with `ALLOW_SHALLOW=1` the named override, the same ruling `check-api` carries under M48), and the allocation budgets are gated in CI on the uninstrumented allocator (`669f998`; Makefile, `test-alloc`, run as `make test-alloc RACE=0` by the `allocation budgets (uninstrumented allocator)` step in .github/workflows/ci.yml), because the race and asan runs skip every budget test test and a per-cell churn regression otherwise passed every gate that claimed to cover it; the ambient toolchain and repository environment is held by absence, not by an empty pin (`50707b5`): the Makefile unexports `GOROOT GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_NAMESPACE GIT_PREFIX` for its recipes, runs its parse-time and recipe git captures under `env -u` on the same names (`SOURCE_DATE_EPOCH`, `buildinfo`'s `commit:`/`dirty:` lines, `check-release-source`'s dirty check), and `check-ci-env` fails when a workflow env block names any of them at all (`CI_ENV_ABSENT`, never in `CI_ENV_REQUIRED` -- a workflow cannot unset a key, so an empty assignment is a value: `GIT_DIR=` names no repository and fails every git call, and a runner-level `GOROOT` would make every `go` step read another toolchain), so a wrapper-exported `GIT_DIR` cannot point the release gates at a different repository than the checkout make was invoked in while the binaries carry this tree, nor silently zero `SOURCE_DATE_EPOCH` through a bogus one; the Python screenshot env is likewise scoped to the runs that need it (`NEEDS_SCRIPTS_ENV` in the Makefile, `3eb06c2`: `make test` always, `test-pkg`/`cover` only when `PKG` names repogate), so a Go-only run no longer builds a venv -- or silently skips the render -- on a machine with no uv; the bench gate refuses a benchmark or profile line that runs in an instrumented build or outside `make bench`, and a `sqlite`-tagged test file outside `SQLITE_PKGS` (`check-benchmark-modes`, Makefile, `1bb4371`/`094c504`), so a figure measured in a `-race` build cannot read against optimized runs, and a tagged test in an unnamed package cannot run nowhere while its gate reports a pass; `POSIXLY_CORRECT` is unexported rather than set empty (`386375b`, Makefile), so a caller's value cannot switch tar/sort/grep/ls into POSIX option parsing under a recipe; `klauspost/compress` is v1.20.5 (`f47daef`, license table in DEPENDENCIES.md corrected there); the release workflow holds `contents: write` for its whole (single) job rather than for the publish step alone, because Actions accepts permissions on the workflow or the job and not on a step (.github/workflows/release.yml, the `release` job's `permissions` block), so the scope that can push a tag and its assets is the scope every step of that job runs with, and it is the one token a workflow or runner compromise would use to poison the update channel of summary risk 3; the shipped marks are now a fourth carrier the palette gate reads as pixels rather than hexes (`pngFlatHexes`/`inflateSync` PNG unfilter walk over the master PNG the `.ico`/`.icns` are packed from, plus a gradient/`rx=` refusal over the SVG marks, `6d654df`, site/worker.test.js), closing the hole where a violet trace shipped in all three binary marks while every hex scan stayed green; wrangler's tree is lockfile-pinned now: `site/package.json` pins `wrangler` 4.126.0 beside the Makefile `WRANGLER` pin, `bun install --frozen-lockfile` installs the tree `site/bun.lock` records with per-package integrity hashes and the deploy recipes run the local bin (`bun run wrangler deploy`, `929ed6b`/`68a208d`), so the deploy path no longer fetches an unpinned tree the lockfile never saw, and since `ede5fac` the documented operator paths run the same lockfile tree -- `bun install --frozen-lockfile && bun run wrangler login` in CONTRIBUTING.md and the `bun run wrangler` recovery commands in docs/RECOVERY.md, with `check-wrangler-doc` (Makefile) refusing a documented `bun x wrangler@<version>` in CONTRIBUTING.md, docs/RECOVERY.md, this file or docs/DEPENDENCIES.md, because `bun x` resolves its own tree in a temp project and ignores the integrity hashes `site/bun.lock` records; the Python license table is likewise verified against the installed distributions now (`scripts/check_python_licenses.py`, run by `scripts-check` against the `scripts-env` tree: each pin's SPDX value is read from its dist-info METADATA and a missing row or unrecognized value fails closed, so the table cannot drift from the wheels `scripts-env` installs under `--require-hashes`); `make install` on Windows installs `$(HOST_BINARY)` build wrote and displaces a running image to `<name>.old` before renaming in, restoring it on failure (`INSTALL_WIN` in the Makefile, `7451e5b`/`c35e98e`), so a reinstall over a live dashboard no longer fails against a mapped image; the four guards that refuse an absent measurement now refuse an empty one too: `WORKFLOWS` is the one workflow list the guards read, and `requireWorkflows` fails the guard when it expands to nothing instead of comparing nothing and passing (`bb814ad`); the history-reading gates widen the shallow checkout once in the `widen` checkout step (`git fetch --unshallow --tags`, names preserved, `29a52c5`) and refuse a checkout that still cannot be widened, so a guard never measures a range it cannot read; the site job's biome install rides a SHA-pinned `actions/cache` step (`actions/cache@caa2961...` # v5.1.0, ci.yml, `b8c5520`) keyed on the `Makefile`/`biome.jsonc` hashes over `~/.bun/install/cache`, so a pin bump misses and re-downloads rather than linting with the previous release's binary and a registry outage no longer fails a job that changed nothing, and the release job sweeps `dist/release-verify` on every exit path (`if: always()`, release.yml `drop the downloaded release copies`, `b8c5520`) so a failed or cancelled publish leaves no second copy of the release beside the built one; the site deploy preflight also refuses a machine with neither `sha256sum` nor `shasum` before the lock (`SITE_GUARD`/`check-site-tools`, `b8c5520`), since `SITE_DEPLOYINFO` hashes the Worker and captures into the manifest after the upload, and the health poll names each attempt's failure while still requiring HTTP 200 with body `ok` (`wait_for_site`, `b8c5520`); the shipped favicon is the dashboard mark itself now (`FAVICON_SVG`/`FAVICON` data-URI base64 in site/worker.js, `3033199`), pinned by `worker.test.js`'s trace-shape and same-bytes checks rather than a placeholder block; since `ba44c10` a pinned build input spelled on the make command line refuses the build (`CHECK_PINNED` over `PINNED_FROM_CMDLINE`: the Makefile clears an ambient shell value but not a command-line one, which would reach the compiler while `buildinfo` recorded the pinned values, so the shipped bytes would match no recorded build), `check-install-set` and `check-orphan-tags` join the guard set, and a `-run` pattern naming no package's top-level test refuses under `RUN_TOP` (`8557b76`/`b3806c8`); since `8557b76` every Makefile and workflow `go test` gate line carries `-count=1` (`check-test-flags`/`check-ci-tags`), pinned by `TestGateRunsRefuseCachedVerdicts` (`internal/repogate/test_cache_gate_test.go`), because the go test cache keys on the test binary and flags, not on `scripts/screenshot.py`, the scripts-env packages, a shell binary, git history or the checkout's own files those tests read -- a second run answered `(cached)` without executing any of it, so an edit there passed while nothing rendered, parsed or diffed; the screenshot legs likewise refuse a silent skip rather than reading it as a pass; since `141553e` every job in both workflows carries a `timeout-minutes` bound and every `actions/checkout` carries `persist-credentials: false` under a top-level `permissions:` block, pinned by `TestWorkflowJobsAreBounded` (internal/repogate/workflow_hardening_gate_test.go: one timeout per job, so a hung step cannot hold its runner for the six-hour platform default; one persist-off per checkout, so the job token is not left in the git config for a later step to read; the top-level block keeps a new job on the read-only default), and the release `attest` job refuses an empty asset download before attesting (M18) | vulnerable-dependency drift, an unvetted shipped platform, an unanalyzed merge gate, a hung step holding a runner and its concurrency slot, a job token left on disk for later steps, and release-channel write scope (deployment surface) | .github/workflows/ci.yml, .github/dependabot.yml, .github/workflows/release.yml, 20-21 and 162-168, Makefile, scripts/workflow-run-blocks.awk, internal/repogate/workflow_shell_gate_test.go; test internal/repogate/workflow_hardening_gate_test.go (`TestWorkflowJobsAreBounded`) |
| M21: Ingest POSTs carrying an `Origin` header refused with 403 (browsers always send Origin on cross-site writes; scripts and agents never do; the endpoint's Content-Type blindness would otherwise let `text/plain` POSTs sail past CORS preflight). On its own this closes cross-origin forgery and nothing else: a page resolving its own name to 127.0.0.1 for one fetch is same-origin with this endpoint, so the browser sends no `Origin` and M21 never fires. M45 is the control that closes that sender class | browser-driven dashboard forgery from any visited web page (B1 spoofing) | post.go, the `Origin` check in `handlePost`; tests internal/ingest/server_test.go; README "Agent feed API" documents it |
| M22: Remote discovery ports on both paths collapse onto one bound. The `/proc/net/tcp` sweep parses each port as 16-bit and the SSH direct-tcpip dial sweep (`probeListeningE`, internal/remote/discover.go) that runs when that sweep yields nothing filters its local candidate list through the same helper; each result goes through `usablePort` (internal/remote/discover.go), which maps anything below 1 or above 65535 onto 0 so the callers' single entry drops it, so hostile `/proc` or a hostile candidate list can put only a dialable port into `Discovery.Listening` and from there into `ForwardSet` and the local dial. Port 0 is not a listener anything can reach and 65535 is the top of the TCP range; a wider reading would let a hostile remote plant impossible listeners that later drive the tunnel set. The `/proc/net/tcp` parser is pinned by `FuzzParseDiscoveryOutput` (determinism included); the dial sweep itself needs no peer shell at all -- `probeListeningE` dials `127.0.0.1:<port>` over the SSH connection's direct-tcpip channels, bounded per-dial by `probeDialTimeout` and in flight by `probeConcurrency`, and a dial failure on a live connection reads as not-listening while a dead connection is reported as an error (`isConnDead`) -- so no remote `nc`/`/dev/tcp`/`ruby` spelling decides the answer (internal/remote/discover.go) | tunnel-set manipulation by a hostile ssh remote (B3 elevation/DoS) | internal/remote/discover.go, `usablePort`, `parseNetTCP` and `probeListeningE`; internal/remote/fuzz_test.go, discover_test.go, probe_cancel_test.go |
| M23: `--agents` opt-in; `--opencode-db` is a second gate on top of the `sqlite` build tag, on by default with `--agents` and turned off with `--opencode-db=false`; crush has no extra flag because the database lives in the watched project | silent process/file scan the operator did not ask for (B7 disclosure) | main.go; agentusage/source.go; crush_sqlite.go |
| M24: SQLite session stores opened `mode=ro` with `_query_only=1`, `_defensive=1`, `_dqs=0`, and `trusted_schema=OFF`; crush walk capped at 16 parents; counters rejected above 1<<40; opencode directory list bound as parameters. Its usage statement's placeholder count and its bound arguments are built from the same two flags, the directory folding and whether a `since` bound exists, so a zero `since` is an explicit unbounded form rather than a spliced sentinel timestamp: one read governs both, and a statement built folded against a flat argument list, or a bounded statement bound to an unbounded argument list, would bind a directory where the timestamp belongs. A session-source watcher's learned baselines are capped at `sourceBaseCap` (`stateCap` 512, least-recently-active first, `pruneSourceBase` in agentusage/watcher.go, `b5f8844`): a store churning through sessions no longer grows one baseline entry per session for the life of the watcher, and an evicted session re-seeds its baseline on its next sighting rather than serving a stale one; a listing-cache stamp ahead of the caller's clock is expired, not perpetually fresh: `core.Age` floors a negative difference to zero, so both the shared transcript cache (`listTranscripts`) and a watcher's own scan cache (`walkCandidates`) now require the stamp not after `now` before serving it, and a future-stamped listing re-walks under the caller's clock (`3f7dbe4`; agentusage/candidates.go) -- the same future-stamp rule the lock stale-break and temp sweep already take (M52/M59), so a backward clock step or a replay clock behind a wall-clock stamp cannot freeze the watch set for the life of the run | accidental writes into agent databases, planted-schema SQL during a read, walk-to-root, overflow, SQL injection via cwd, and one directory's usage read as another's (B7 tampering); unbounded session-baseline growth in a long-lived session-source watcher (B7 DoS) | agentusage/sqlite.go; crush_sqlite.go; sample.go; opencode_sqlite.go, `usageQueryFor`, `usageQuery`, `buildUsageQuery` and `sincePred`; fuzz targets agentusage/sqlite_stores_fuzz_test.go, `FuzzReadCrushSessions` and `FuzzOpenCodeDBUsage`, which drive both readers against planted stores. Since `67f96a6` a bounded crush read includes `updated_at IS NULL` rows (`crushSessionsUndatedSinceQuery`, agentusage/crush_sqlite.go) only where `pragma_table_info` reports the column nullable (`notnull` 0): a `NOT NULL` store keeps the dated statement the `updated_at` index plans, and a probe that finds no column leaves the dated statement to fail on the missing column as before; the branch is a constant statement with bound arguments, so a planted store gains no read it could not already state. The open-store handle table keys directly on `DirKey(path)` (agentusage/sqlite.go, `openStore`/`claimCachedStoreLocked`/`closeStore`) since `bdc2180` (the `storeKey` wrapper was deleted in `c708289`), so the NFC and NFD spellings of one accented store path share one handle where the filesystem folds them instead of two connections evicting each other, and stay distinct keys where the spellings are distinct files; the key is a map key only -- the handle keeps the path it was opened on and the stat still decides reuse. Opencode session times read the event `seq` as `sql.NullInt64` and skip a NULL row (`sessionsTxTotals`/`sessionsTxRetries` in agentusage/opencode_sqlite.go, `8a63fdd`) rather than failing the whole bounded read on a store that holds one such row. Since `b5f8844` the open-store handle eviction drops the least-recently-read store since `2865104` (the claim touch in `openStore`, agentusage/sqlite.go, moving the claimed key to the newest end; `TestOpenStoreEvictionDropsLeastRecentlyRead` in agentusage/sqlite_store_test.go), so a watcher reading every poll no longer loses its handle to a store opened later and never read again -- the retained session baselines are bounded the same way as the per-file state: `sourceBaseCap` = `stateCap` with `pruneSourceBase` (agentusage/watcher.go) releases the stalest unnamed baselines (`sourceBaseSeen`/`sourceBasePoll`) once the cap is passed, so a store that starts sessions for the life of a long-lived dashboard no longer keeps one baseline per session forever; agentusage/watcher.go, `sourceBaseCap`, `pruneSourceBase`; test agentusage/watch_bound_test.go (`TestSourceBaseStaysCappedOverASessionChurn`); a listing stamped ahead of the caller's clock ages as stale through `core.Age` (floored at zero, internal/core/elapsed.go) rather than staying perpetually fresh (`b4401a9`, `3f7dbe4`) |
| M25: Structured request metadata to stderr; bodies excluded; caller-controlled X-Request-Id provides correlation only. A sender's W3C `traceparent`, when it parses (32 lower-hex trace-id characters, not all zero, `traceParentID` in internal/ingest/middleware.go), adds its trace id to the access line as `traceparent` so the request pivots to the sender's trace backend; absent or malformed values add nothing, the value is hex by construction so it needs no fold or cap of its own, and it is a join key only — never identity, dedup (M5) or authorization; the outgoing correlation id stamped by `StampCorrelation` is read back inside bearer by the exported `CorrelationID` over `resp.Request` (the package-private `correlationID` forwarder in internal/bearer/bearer.go delegating to it since `7e7d1c3`, restored unexported by `f6288fc` and re-exported when the unexport, with no production reader left outside bearer, left the selfupdate spellings uncompiled) and carried on the `StatusError` failure line (`b99f547`; internal/bearer/bearer.go, internal/bearer/body.go), and since `427c1da` the transport-failure arms spell the same id through the exported `RequestID(req)` -- the header the request itself carries, readable before any response exists -- rendered by the one `RequestSuffix` both paths share, at the provider, probe, gpu, sysmon and selfupdate arms, so a connection refused, timeout or reset joins the engine log on the minted id exactly as a non-200 answer does, and an unstamped request spells nothing | B1 repudiation: successful POSTs visible at debug/info, suppressed at warn/error; error also suppresses 4xx. No durable storage or authenticated sender attribution | internal/ingest/middleware.go, `logRequest` and `traceParentID`; internal/ingest/server_test.go |
| M26: Ingest response headers (nosniff, DENY framing, CSP `default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`, CORP same-origin, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`) and MaxHeaderBytes 16 KiB | a fetched JSON body sniffed as HTML or framed when `--ingest` is exposed (B1 disclosure); header-bomb DoS | server.go, `maxHeaderBytes`; middleware.go, `setSecurityHeaders` |
| M27: `logcfg.Remote` rewrites a non-loopback peer address to `"remote"` on the audit line, and `logcfg.RedactAddrs`/`RedactHandler` apply the same rewrite to text in the message, so a peer IP cannot reach stderr even when `http.Server.ErrorLog` interpolates it into a handshake or panic line. Since `5bad22f` the rewrite reaches string attributes too: `Handle` rebuilds the record through `redactValue`, which walks a `slog.KindString` value and recurses into a `slog.KindGroup`, and `WithAttrs` redacts the bound attributes through the same walk before the inner handler owns them, so an address carried as an attribute — the `http.Server.ErrorLog` case carried it in the message, and any caller that bound `"peer", addr` carried it in neither fold — no longer passes beside the folded message. The home fold (M35) still stops at the top level; the group walk here is the peer-address fold's, not the home fold's | peer-IP disclosure when `--ingest` is bound off loopback (B1 information disclosure) | internal/logcfg/logcfg.go, `Remote`, `RedactAddrs`, `RedactHandler`, `redactValue`; server.go, the `ErrorLog` field of the `http.Server`; test internal/logcfg/logcfg_test.go, `TestAddrRedactHandler` |
| M28: Keyboard-interactive answers only a single non-echoing prompt | a hostile sshd harvesting the password across extra or echoing prompts (B4 disclosure) | auth.go |
| M29: Transcript, candidate-walk, and crush paths opened under `os.OpenRoot`; a planted symlink out of the store is refused. The ownership scan is capped at `ownerScanLines` and refused durably when no header is found, so an undecided session is not re-read on every poll. A definition withdrawn from `agents.json` takes its adapter with it: `refreshAdapter` returns without one and `walkCandidates` stops (`adGone`, checked at the head of `walkCandidates` in agentusage/candidates.go), so a reload that drops an agent cannot leave the previous adapter walking the store it disowned for the life of the process. The store slug (`pathSlug`, agentusage/dsh.go) is one component on every filesystem: separators and `:` become `-`, the Windows-invalid bytes and controls fold the same way, trailing dots and spaces are trimmed, and a reserved device stem is dashed before its extension (`isReservedDeviceStem`, `eb1f969`), so a POSIX-spelled project does not name a store the Windows build refuses to open or reads as another project; since `bdc2180` the reserved-stem test itself folds ASCII-only (`core.FoldASCII` in `isReservedDeviceStem`, agentusage/dsh.go) where `strings.ToUpper` folded U+017F long-s onto `S` and U+0131 dotless-i onto `I`, giving a stem no Windows volume treats as a device name a spurious trailing dash and naming a different store than the one on disk. Since `25ba485` the transcript reads surface file-close errors rather than discarding them: `readNew`/`readSnapshot`/`owns` in agentusage/transcript.go close through a deferred audit (`auditRead`/`auditOwns`, latched like `seedBaseline`'s close), so a delayed read error on a network or FUSE mount is reported instead of leaving possibly truncated bytes standing as a committed read | same-user (or writable-store) redirect of `--agents` reads to arbitrary files (B7 disclosure), and a truncated store read read as complete on a lazy mount | agentusage/watcher.go (`os.OpenRoot`); agentusage/candidates.go, `walkTranscripts`; agentusage/dsh.go, `pathSlug`/`isReservedDeviceStem`; agentusage/crush_sqlite.go, `crushDBIn`; agentusage/registry.go, `refreshAdapter`; agentusage/transcript.go, `readNew`/`readSnapshot`/`owns` |
| M30: In-flight POST cap. `eventSlots` (post.go) is a process-wide counting channel of `maxInFlightEvents` 64 acquired before the body is read; a POST that cannot take a slot is refused immediately with 503 and one shared `Retry-After: 1` (RFC 9110 whole seconds) rather than queued. `handleHealth` reports the same degraded state with the same delay, so a probe that keeps saying `ok` while every POST is refused cannot be believed, and the crossing into that state and back out of it is audited once each by `auditHealth` (internal/ingest/health.go, on the `healthMu`/`healthDegraded` latch in server.go): on a box whose senders have all stopped posting, the refused POSTs that would otherwise carry the news never arrive. `stallReason` names which of the two 408 bounds broke (`no body bytes for 1m` vs `stream exceeded the 10m lifetime`), since the raw i/o timeout is identical for both and the two have opposite sender-side fixes | a local pile-up of stalled POST bodies holding an fd and goroutine each for a minute (B1 DoS); a sender or health probe inventing a shorter retry interval than the slots free (B1 DoS); a saturated endpoint whose only symptom is a 503 nobody reads (response readiness) | internal/ingest/post.go, `maxInFlightEvents`, `eventSlots`, `stallReason`, the shared `retryAfterSeconds`, and the 408 body in `handlePost`; internal/ingest/health.go, `handleHealth` and `auditHealth`; internal/ingest/server.go, `healthMu` and `healthDegraded`; tests internal/ingest/server_test.go, `TestHealthzAuditsSaturationCrossings` |
| M31: `--ssh-key` is rejected when set to an empty value (exit 2). An empty value is indistinguishable from the flag never being given: the run silently fell back to `~/.ssh/config` and authenticated with a key the operator did not choose | silent identity substitution from a mistyped or quoted-empty flag (B4 disclosure) | cmd/toktop/validate.go, `validateSSHKeyFlag`; cmd/toktop/main.go, the call from `main` |
| M32: `currentUser` validates `USER` and `USERNAME` through `validTargetField` before handing either to the transport and falls through to the passwd database when either is empty or would fail validation; the passwd name is passed through `basenameLogin` so a Windows `DOMAIN\user` yields `user`. `TOKTOP_SSH_PASSWORD` moved behind the exported `remote.PasswordEnv` constant so the startup warning that names an unusable variable spells it the way the code reads it. Since `bdc2180` `validTargetField` rejects Unicode whitespace (`unicode.IsSpace` -- NBSP, em space, ideographic space), not ASCII space/tab/CR/LF only: a host pasted with one previously reached ssh as a single argv element naming a host that cannot resolve and silently missed its `foldHost` config block, dialing with defaults instead. Since `a01276b` a leading `-` is refused outright (`starts with '-', which ssh would read as an option rather than a host or user`; `strings.HasPrefix(s, "-")` in `validTargetField`, internal/remote/target.go): a host or user spelled `-oProxyCommand=...` in a URL target, an environment login, or the rendered `ssh user@host` retry hint is read as an ssh option -- option injection to command execution under the target account -- rather than a destination, and no DNS label or account name legitimately starts with one | a hostile environment redirecting the ssh connection to a different account, or naming an invalid string the transport would reject later as a password failure (B6); a dash-led host or user taken by ssh as an option rather than a target, redirecting the connection through an attacker-chosen proxy command (B6 elevation); a decomposed (NFD) host from a windows-editor ssh config held as a different identity than the NFC spelling the URL fold names, so the same host pins twice or the pin check misses; a config whose first line carries a UTF-8 BOM losing that first host stanza to the parse. Since `2d8fc0a` the first line's BOM is stripped and a `HostName` value is NFC-folded in `parseSSHConfig` (internal/remote/target.go), so the config's host dedups and pins as the host the URL fold names; since `e79ea98` a set-but-unusable environment login is named at startup (`IgnoredUserEnv` in internal/remote/client.go, named from `warnUnusedEnv` in cmd/toktop/validate.go, which also names the ignored data-dir value) rather than only failing later as a password authentication. Since `8ea37a5` the first-use line itself names both copies a restore can read -- `backupPath` and `displacedPath` in `tofu` (internal/remote/knownhosts.go) -- because a restore reads the freshest copy that parses (`copiesByRecency`), so naming only the backup sent the operator out of the directory with the older file when the displaced copy alone held the pin | internal/remote/client.go, `currentUser`, `IgnoredUserEnv`; internal/remote/target.go, `validTargetField`, `parseSSHConfig`; internal/remote/auth.go, `PasswordEnv`; cmd/toktop/validate.go, the `remote.PasswordEnv` branch of `warnUnusedEnv`. Since `cc859cc` the config read this row's parse consumes is bounded: `configReader` (internal/remote/target.go) reads under `maxSSHConfigBytes` 4 MiB and `lookupSSHConfig` refuses an over-cap config by redacted path, so a padded config is no longer read whole on every connect (the swappable `configReader` test double in internal/remote/remote_test.go still reads a fixture whole, as test code may) |
| M33: A repeated `ssh://` target resolves to one attachment, keeping the first, keyed on ASCII-folded host plus user, port, and key file; `Forward` reuses the listener a port already has and returns the same local port instead of binding a second one that no map entry reaches. Vendor and listing CLI stdout is capped through the one shared writer `core.CappedWriter` (`NewCappedWriter`, `errOutputTooLarge` in internal/core/capwriter.go; the buffer and cap are unexported, so no caller can widen the cap after construction): `maxToolOutput` 1 MiB for vendor tools (`internal/gpu/run.go`, whose `lookup` also refuses a cwd hit with `exec.ErrDot` and absolutizes any other hit before caching, `3ac42bb`, pinned by `TestLookupRefusesCwdHitAndAbsolutizes`) and `maxListOutput` 16 MiB for darwin/windows process listings (`internal/procs/procs_tooling.go`), with the darwin agent exec probe on its own `maxToolOutput` 4 MiB (`agentusage/exec_darwin.go`); the Windows shell behind that listing is resolved per throttled sweep until a lookup succeeds and only then cached (`windowsShell` in internal/procs/procs_windows.go, `fa47370`): `exec.LookPath` can miss transiently (PATH edited elsewhere, a shell installed after launch), and caching the miss as `sync.OnceValue` did pinned the listing to `errNoShell` for the life of the process, so a host that gained `pwsh` after launch read as a host with no processes -- the refusal of a cwd hit (`exec.ErrDot`) and the absolutize before caching are unchanged, and a resolved path still does not move under a running dashboard. The linux uptime parser is gated to linux with its test helper (`parseUptimeBytes`, internal/sysmon/sysmon_linux.go, `3ad63ba`), so a non-linux build carries no dead parse of a `/proc` file it never reads. On Windows a timed-out vendor or listing child loses its whole tree: `core.GroupKill` puts the command in a Job Object with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` (`groupJobs`/`assignToJob`/`KillGroup` in internal/core/procattr_windows.go, `511b303`), the deferred terminate every caller already pairs with `GroupKill` on unix, so a hanging wrapper's grandchildren no longer survive per poll; a platform with neither process groups nor Job Objects (`procattr_other.go`, `!unix && !windows`) keeps the direct-child-only no-op | A failed write closes the tool's read end under it, so output stops at the cap. The macOS identity probe reads `system_profiler` through the same writer rather than `cmd.Output`, which grows an unbounded buffer for whatever the tool prints inside `identityTimeout` and is retried every `identityRetry` for as long as it fails | one host attached twice: a second ssh connection, a second set of loopback relays (widening B3b), and double-counted engine rows, since the UI keys rates by endpoint (B3b availability and dashboard integrity); unbounded memory growth from a wedged or hostile `nvidia-smi` on `$PATH`, sampled several times per tick, or from a `system_profiler` that keeps printing across every identity retry (B5 DoS) | cmd/toktop/main.go, the `remote.ParseTargets` call; internal/remote/target.go, the dedup key in `ParseTargets`; internal/remote/forward.go, the `c.forwards` listener reuse in `Forward`; internal/core/capwriter.go, `CappedWriter`, `NewCappedWriter`, `errOutputTooLarge`; internal/gpu/run.go, `maxToolOutput`; internal/procs/procs_tooling.go, `maxListOutput`; agentusage/exec_darwin.go, `maxToolOutput`; internal/gpu/gpu_darwin.go, `appleGPUs`; internal/core/procattr_unix.go and procattr_windows.go, `GroupKill`/`KillGroup`; internal/core/procattr_other.go, `GroupKill` |
| M34: One bound for every engine-supplied model id: `core.ModelNameMax` 256 grapheme clusters, applied through `core.ModelName` (trim, sanitize, cap) at each place a listing or health response becomes a `ModelInfo`, and reused as the probe's own cap so a name that reached a snapshot is one the probe sends unchanged. How many ids a listing may contribute is bounded too, at `core.ModelsMax` 1024 (`16df3b6`): the listings decode under `jsonBodyMax`, so a hostile or broken engine can pack ~100k one-char ids into 4 MiB, and each one otherwise rides every snapshot, the `--json` report and `SelectModel`'s scan for the life of the run. A `/v1/models` answering with megabyte strings can no longer ride every snapshot, every probe body and the `--json` report at full length, and one answering with a hundred thousand short ones stops at a thousand | a hostile engine using a single field to inflate memory, log, and report size on every poll, or a flood of short ids to inflate every snapshot the run takes (B2 DoS/disclosure) | internal/core/truncate.go, `ModelNameMax`, `ModelsMax` and `ModelName`; call sites the `core.ModelName` folds and the `core.ModelsMax` breaks in internal/provider/openai.go (the `/v1/models` listing and the LM Studio/Lemonade enrichments) and internal/provider/ollama.go, and the one in internal/probe/model.go |
| M35: Redaction in the log handler rather than at each call site. `logcfg.Logger` wraps stderr in `HomeHandler`, which folds `$HOME` to `~` in every record message, in every top-level string attribute, and in every top-level attribute whose value is an `error`, rewriting the error to its folded text (the `slog.KindAny` branch of `foldHomeAttrs`, internal/logcfg/logcfg.go). The error case is the one a stat, open or read failure arrives as: handed over as a value rather than as a string it used to be a kind the walk passed over untouched, so a line reading `"error", err` printed the account's own directory in full (`os.PathError.Error` names the file it failed on) on the very line that exists to explain the failure, while the path beside it folded to `~`. `Handle`'s changed-check now counts an error attribute so the fast path cannot forward a record the fold would have rewritten (the `slog.KindAny` branch of the pre-walk, and the comment on it). `logcfg.Field` sanitizes, collapses whitespace so a payload cannot split a line, and caps an attribute before it is logged. Every audit logger in the tree builds from that one function: the `logcfg.Logger()` call in `newServer` (internal/ingest/server.go), `auditLog` in internal/remote/client.go, internal/gpu/run.go, internal/sysmon/sysmon.go and internal/procs/procs.go, `audit()` over `auditLog` in internal/collector/collector.go, `attachLogSwap` and `configLogSwap` in cmd/toktop/attach.go and cmd/toktop/config.go, the `SwapLogger`s in internal/selfreload/selfreload.go and internal/collector/collector.go — every one a `logcfg.NewSwapLogger(logcfg.Logger)` read under its mutex (`f6172d8`), so a swap from another goroutine cannot tear a two-word func value against a reader still logging, the direct `logcfg.Logger()` calls in cmd/toktop/main.go (ingest startup, the binary-changed restart, and `reportFailure`), and the agentusage package's own logger, handed over by `agentusage.SetLogger(logcfg.Logger())` at cmd/toktop/main.go. So the redaction reaches every subsystem's line, not only the six this row named before; the ssh client's own audit lines additionally run `RedactAddrs` over the text through `logcfg.RedactedField` (the ssh audit calls in client.go). Since `e2f34ae` the home fold composes to NFC unconditionally (`RedactUserHome`/`RedactAnyUserHome` in internal/core/redact.go: the scan and the account are both `norm.NFC.String` before folding, on every platform rather than only where the platform spelling fold composes), so a decomposed peer home that survived the identity fold off macOS no longer reaches the log whole and a message naming no such home is returned composed, which changes nothing a composed producer wrote; pinned by `TestRedactUserHomeFoldsDecomposedSpelling` in internal/core/redact_test.go and `FuzzRedactAnyUserHome` in internal/core/redactany_fuzz_test.go. Documented limits (home fold): group attributes are not walked and attributes bound with `WithAttrs` before the wrap are not reached, since the inner handler owns them; an error carried inside a group or a struct field is not walked either, since only the top level is — the peer-address fold is the wider one since `5bad22f` (`redactValue` in internal/logcfg/logcfg.go walks groups and `WithAttrs` for `RedactAddrs`, M27), and that walk does not fold a home directory out of a group either; a destination the operator typed (an engine `addr`) is not a peer address, so nothing short of the home fold removes it, while an ssh `target` is stripped of its account at the call site before the fold ever sees it (M40); and the one payload that quotes text the process did not author, the recovered panic value and its stack, is folded at the call site instead (M46) rather than by the handler, since `logcfg.Field` alone would not reach the message | the operator pasting a diagnostic line into an issue and publishing the account name inside it, or the names of the hosts and gateways the run polls; a caller-shaped attribute splitting or padding an audit line; a failed stat or read printing the absolute path it failed on (B1/B4 disclosure, response readiness) | internal/logcfg/logcfg.go, `Logger`, `HomeHandler`, `Handle`, `foldHomeAttrs`, `Field`, `RedactedField`; internal/core/redact.go, `RedactHome`; tests internal/logcfg/logcfg_test.go, internal/selfreload/watch_audit_test.go |
| M37: `make release` refuses a non-dev `VERSION` built from a tree that cannot be tied to the bytes shipped. `check-release-source` fails the cut when `git rev-parse HEAD` fails (a source export, where buildinfo has no commit to record and `SOURCE_DATE_EPOCH` falls back to 0, dating every archive member to the epoch) and, unless `ALLOW_DIRTY=1` is passed by name, when `git status --porcelain` is nonempty; a non-numeric `SOURCE_DATE_EPOCH` is refused too. `VERSION=dev` is exempt, since a dev build is a local artifact whose manifest records the tree honestly. This is the reproducibility half of the update channel's trust story: an artifact whose bytes do not match the commit the release page points at cannot be re-derived or audited by anyone who downloads it | a release cut from an uncommitted or non-git tree, shipping binaries that buildinfo names a commit for while the archive members carry something else, against the same trust anchor as summary risk 3 (B5 tampering/repudiation) | Makefile, `check-release-source`, a prerequisite of `release` |
| M38: One watcher per agent store. `discover` stops the trackers of exited processes before it installs a follower onto a store a dead tracker was still tailing (`for _, t := range exited { w.stopOne(t) }` ahead of the install, internal/agentwatch/discover.go, the `exited` loop in `discover`), and `stopOne` reports the dead watcher's final growth first, so the follower's baseline is taken after the stopped tracker's last sample. Two watchers on one store each report the same growth under their own PID, and the collector's id window cannot merge two sample ids, so every token written in the overlap is counted twice | doubled token counts and a follower whose baseline overlaps the partition it replaced: a dashboard-integrity defect on a path a process exit alone triggers, with no hostile input (B7 tampering) | internal/agentwatch/discover.go, `discover`, and internal/agentwatch/agentwatch.go, `stopOne`; test internal/agentwatch/handover_test.go |
| M39: Clocks and callbacks a running goroutine reads are taken under a lock rather than raced. The ingest server's `SetNow` writes `s.now` under `nowMu` and `instant` reads it under `RLock` (internal/ingest/server.go, `nowMu`, `SetNow`, `instant`); the agent watcher guards the two fields `SetNow` and `SetOnError` write with `clockMu`, because every tracker's own reader goroutine stamps events from that clock (internal/agentwatch/agentwatch.go, `clockMu` with `reportError` releasing the lock before calling a caller-supplied sink; with no sink installed since `c9e0c72` that same path audits the failure through the package logger instead of dropping it, so a library caller that never installs a sink still leaves a record); `gpu.Sample` collects its per-tool results under a local mutex; the host-vitals sampler reads its clock through `instant`, which takes `clockMu` before calling the caller's function, so a `SetNow` swap cannot tear against a cache window being aged (internal/sysmon/sysmon.go, `clockMu`, `SetNow`, `instant`). Two more reads ride those same accessors rather than taking a fresh wall-clock reading: the collector's probe wave takes its instant once per wave (`c.instant()`, internal/collector/probe.go, `probeWave`), so the cadence floor, the 429/503 backoff and the wave gap are all compared against one value; and the ingest POST body's read deadlines are now dated on arrival against the wall clock (`progressBody` in internal/ingest/post.go, built with `time.Now` in `handlePost`), with the virtual clock (`s.instant()`) consulted only at the end to name a stall (`stallReason`): a driver that steps its clock no longer steps the bounds it applies to a sender, and a sender that sets the clock cannot extend its own deadline (`a2d5724`; M4 records the split). Two same-clock expiry gates compare elapsed time since `85de1e7` (`Sub`, not `After`, in `forgetAgedAgentSkews` in internal/collector/agents.go and in the probe-landing check in internal/ui/ui.go), so a forward wall step between the stamp and the cutoff cannot retire a live agent-skew offset or leave a probe-landing marker standing, and a backward step cannot hold either past its horizon (matching `core.AgentIDLedger.forget`; `TestForgetAgedAgentSkewsUsesMonotonicOrder` in internal/collector/collector_test.go, `TestProbeLandingAfterWallStepClearsMarker` in internal/ui/ui_test.go) | a data race on the demo clock or the error sink between a handler goroutine and a tracker, which is a correctness and availability fault rather than a boundary crossing, recorded here because the ingest clock is set from demo mode and a race there lands in the same audit surface as B1; a rate limit compared against a clock the run does not step, which under a driver is no rate limit at all (B2 DoS); a sender-supplied clock extending the ingest body deadline it is judged by (B1 DoS); a future-dated stamp read as perpetually fresh instead of stale, pinning a rate window, a cache listing or a lock past its intended life (`b4401a9`; `core.Age` in internal/core/elapsed.go floors a negative age at zero, so the next comparison expires it) | internal/ingest/server.go, `nowMu`, `SetNow`, `instant`; internal/core/elapsed.go, `Age`; internal/agentwatch/agentwatch.go, `clockMu`, `reportError`; internal/gpu/gpu.go, `Sample` (the local mutex around the per-tool results); internal/sysmon/sysmon.go, `clockMu`, `SetNow`, `instant`; internal/collector/probe.go, `probeWave`; internal/ingest/post.go, `handlePost`, `progressBody`, `stallReason`; internal/ingest/middleware.go `wrap`, internal/ingest/health.go `handleHealth` (their audit durations ride `s.instant()` since `d90f54d` like the POST body's, so a stepped demo clock measures the replayed duration the timeline took, not wall time); tests internal/ingest/server_test.go, internal/agentwatch/concurrency_test.go. The chart window span joins the same elapsed-time discipline since `a0f2459`: `windowStart` (internal/ui/ui.go) refuses a width-by-cadence span that would wrap a `time.Duration` instead of returning a wrapped left edge, so a peer-shaped cadence or count cannot draw a chart from a wrapped window (pinned by internal/ui/windowstart_test.go) |
| M43: A JSONL record's own counters bound what it can put in a display. `maxTurnMs` caps a recorded turn length — grok's `apiDurationMs`/`elapsed_ms`, microagent's `elapsed_ms` — before it is multiplied out to nanoseconds, so a record naming a millisecond count near `MaxInt64` cannot wrap its span negative and report the turn's rate with the wrong sign. Every later span addition collapses onto the one saturating sum `core.SatAddSpan` (`internal/core/limits.go`, `c708289`): the sample and transcript rollups (`agentusage/sample.go`, `transcript.go`, `watcher.go`) and the collector's slow-poll and probe-wave gap additions (`slowPollThresholdValue`/`probeWaveGapValue` deleted, `internal/collector/probe.go`) saturate at `MaxEventSpan` instead of each open-coding its own cap check, so an over-ceiling leg cannot wrap a span negative at any one of those call sites while the others stay safe. A session directory name that percent-decodes to a path carrying a NUL byte is refused rather than read as a working directory. agy's `last_conversations.json` winner is chosen by sorted workspace, not by Go's randomized map order, so one conversation named under two workspaces cannot change directory between polls. Pinned by `FuzzParseAgentLines` (every record parser, its negative-counter, determinism, and restatement-refusal invariants), `FuzzAgyIndex`, `FuzzGrokSessionCwd`, and `FuzzGrokSessionPath` | a hostile or corrupt session store steering attribution between workspaces, or reporting a rate of the wrong sign (B1 tampering) | agentusage/grok.go, `maxTurnMs` and `grokSessionCwd`; agentusage/microagent.go, `parseMicroagent`; agentusage/agy.go, `loadAgyLast` and `loadAgyHistory` (a close failure on a network or FUSE mount is a failed read audited through `auditIndexRead`, never a partial index presented as whole, `43dc290`); tests agentusage/fuzz_test.go, agentusage/agy_grok_fuzz_test.go |
| M36: The release guard that refuses a version that is already published now runs `gh` with `GH_TOKEN` from the job token and admits only a 404. Before 9ef37e9 the guard was a bare `if gh release view ... ; then exit 1; fi`: with no token in the environment (the checkout writes no credentials) every call failed on auth, the non-zero status read as "not published", and the guard passed anything. A moved tag then re-runs the job and replaces binaries, checksums and SBOM under a version people have already verified | a repeated or hijacked release replacing artifacts an operator has a recorded checksum for, which is the same trust anchor as summary risk 3 (B5 tampering) | .github/workflows/release.yml, the `refuse a version that is already published` step |
| M40: The ssh account name is dropped where an audit line is written. `Target.LogHost` returns the host alone and every audit call site uses it (every `audit` call in internal/remote/client.go and the four in cmd/toktop/attach.go), and `Target.RedactUser` folds `user@` out of the error text the transport prefixes with the target (target.go, at the connect, forward and connection-lost sites), so a `~/.ssh/config` User or the local login name does not reach the line either. `UserHost` remains what goes into the ssh argv and into the message on the operator's own terminal. The auth-chain lines are folded the same way: a default key path, the `$SSH_AUTH_SOCK` path and both error texts pass through `core.RedactHome`, and the socket through `logcfg.Field`. An error is folded without rewriting it: `redactedError` and its peer-account twin `peerHomeError` (internal/remote/session.go) render with `$HOME` folded to `~` — or the peer account's home folded out — while the cause stays reachable through `errors.Is`/`errors.As`, so a cancelled dial's `context.Canceled` or a missing key's `ErrNotExist` still branches; a `%w` wrap would re-expose the path through the cause's `Error()`, and an `errors.New` rewrite would strip those identities (`1fbae38`) | the account name of the ssh login reaching a line the operator pastes into a public issue, and a key or agent-socket path under `$HOME` naming the account in the same line (B4/response-readiness disclosure); an error folded by rewriting it losing the identity its caller branches on | internal/remote/target.go, `LogHost`, `RedactUser`; internal/remote/auth.go, the `default ssh key unusable` and `ssh agent unreachable` lines in `authMethods`; internal/remote/session.go, `peerHomeError`, `redactedError`; tests internal/remote/audit_test.go |
| M41: The agent definitions file is read under a cap and every diagnostic it produces is folded. `readCapped` reads through `io.LimitReader(f, maxDefinitionsBytes+1)` and refuses a longer file as `errDefinitionsTooLarge`, joined into `ErrInvalidDefinitions` so the caller contract (a missing file is nil, a file that exists but cannot be used is `ErrInvalidDefinitions`) is unchanged; `defsErr` renders every message through `core.RedactHome` and keeps the cause reachable through `errors.Is`/`errors.As` by wrapping rather than rewriting, because a `*fs.PathError` carries its own copy of the absolute path. The startup line that prints it folds again on the way out (cmd/toktop/main.go, the `loadAgentDefs` failure line). Since `25ba485` `readCapped` (agentusage/definitions.go) and `readRootedCapped` (agentusage/rooted.go) close explicitly beside the capped read and report a close failure as the read error, so a delayed error on a network or FUSE mount cannot present truncated bytes as a whole definitions or attribution file | an unbounded read of a file that is only nominally a few kilobytes (`json.Unmarshal` builds a second copy of everything it decodes), and the account name in the one diagnostic an operator pastes into an issue (B7/response-readiness disclosure, DoS) | agentusage/definitions.go, `maxDefinitionsBytes`, `readCapped`, `defsErr` and `redactedError`; cmd/toktop/main.go, the folded startup line; tests agentusage/definitions_test.go |
| M42: The release prerequisites are serialized. `.NOTPARALLEL: release` orders check-changelog, check-release-source, sbom and checksums, `checksums` depends on `sbom` rather than racing it, and `buildinfo` reaches `dist-clean` through `test-dist: dist-clean` rather than listing it as a sibling, so `dist-clean` cannot delete binaries that `test-dist` is writing and the checksums glob cannot miss an SBOM that has not been written yet. `make release-verify` is the outer check that the published asset list matches `PLATFORMS` and re-verifies each download against the release's own `checksums.txt`. The licenses asset carries **every** license file a linked module ships, not only the first name found (`LICENSE_FILES` in the Makefile, `e42a7b0`: `make licenses` copies each listed name a module directory holds and fails the target when a linked module ships none, so a renamed grant file needs a name on that list in the same change or the module's grant does not travel with the binary; modernc.org/sqlite's `LICENSE`/`LICENSE-SQLITE`/`LICENSE-3RD-PARTY.md` split is the case that forced it) | a `make -j release` publishing a `checksums.txt` that covers fewer files than the release ships, leaving an asset (the SBOM above all) with nothing to verify it against, against the same trust anchor as summary risk 3 (B5 tampering); a linked module's license grant silently dropped from the published asset because a first-match pick stopped at its first file | Makefile, `.NOTPARALLEL: release`, `checksums`, `buildinfo`, `release-verify`, `LICENSE_FILES`, `make licenses` |
| M44: A definitions file key this build cannot read is reported, and a home that cannot place an absolute store names none. `unknownUsageKeys` reads the file a second time for the keys its usage block does not decode, so a misspelled `roots` is named at startup instead of leaving the agent with no store (`agentusage.UnknownUsageKeys`, `cmd/toktop` `warnUnknownUsageKeys`); the load still succeeds, since the file is gauntlet's and a newer gauntlet can name a key this build does not read. `agentusage.HomeDir` accepts `os.UserHomeDir` only when absolute, so a relative or unset `$HOME` yields no built-in store rather than one under the working directory (`agentusage/registry.go`, `home`, `DefinitionsPath`, `kimiStore`; `internal/remote/knownhosts.go`, `defaultKnownHostsPath`); the same absolute-only rule gates `GAUNTLET_HOME`, `KIMI_CODE_HOME`, and `XDG_CONFIG_HOME`; relative `XDG_DATA_HOME` instead resolves from the watched agent directory, matching OpenCode. `warnIgnoredUserHome` names a relative HOME when `GAUNTLET_HOME` placed the definitions file and the run continued. Each of the four is named by an exported constant its reader defines (`agentusage.GauntletHomeEnv`, `agentusage.KimiHomeEnv`, `agentusage.XDGDataHomeEnv`, `remote.XDGConfigHomeEnv`), so startup notices spell each name the way its reader does, the rule `remote.PasswordEnv` set in M32; `XDGDataHomeEnv` is declared beside `DefinitionsPath` rather than beside `openCodeDBPath` because that reader is behind the `sqlite` build tag and the warning is not. The two consumers of the frame overrides (`frameEnvVars` in `cmd/toktop`) and the bearer chain (`bearerEnvVars`) are likewise single tables, and `toktopEnvVars`, the `--help` Environment block, and the `--bearer` warning all derive from them. An unread usage key and an unusable home both read as agents that used no tokens, which is what an agent nobody defined also looks like | a misspelled key in the one file an operator hand-writes leaving an agent permanently reporting zero tokens, and a relative or unset home silently resolving a built-in store under the working directory (B6/B7 tampering, disclosure) | agentusage/definitions.go, `UnknownUsageKeys` and `DefinitionsPath`; cmd/toktop/main.go, `warnUnknownUsageKeys` and its call from `main`; cmd/toktop/validate.go, `warnIgnoredUserHome`; agentusage/registry.go, `HomeDir`; agentusage/kimi.go, `kimiStore`; internal/remote/knownhosts.go, `defaultKnownHostsPath` |
| M45: Host guard on the loopback ingest endpoint. `loopbackHostGuard` (internal/ingest/middleware.go) is built in `newServer` from the listener's own address and refuses any `Host` that is not a loopback address, `localhost`, or a name under the reserved `.localhost` suffix, folded ASCII over NFC through `core.FoldASCII` so a U+212A in the name cannot satisfy a compare the operator never wrote. The trailing-dot spelling `localhost.` is the same name (trimmed before the fold), matching the rulings `endpoints.localHost` and `loopbackPort` make (`2050f8b2`), so one engine or endpoint spelled with or without the dot is judged alike everywhere. It is nil for a listener bound to a routable or wildcard address, where the host is whatever the operator's peers call the box and no allowlist is right, and a `Server` built as a literal skips it. The check runs in `wrap` ahead of the routing table and ahead of the method guard, so a rebound request learns nothing about what the endpoint serves: the 404's endpoint list and the 405's `Allow` header are both downstream of it, and `/healthz` is covered along with the POST route | DNS rebinding against the default loopback bind: a page that resolves its own name to 127.0.0.1 for one fetch is same-origin with this endpoint, so it sends no `Origin` and M21 never fires, while the `Host` header it does carry names the attacker's own domain; forging rows from any visited page, and learning the served route table from the 404/405 (B1 spoofing, information disclosure) | internal/ingest/middleware.go, `loopbackHostGuard` and the `s.hostGuard` check at the head of `wrap`; cmd/toktop/endpoints.go, `localHost`; internal/collector/rates.go, `loopbackPort`; tests internal/ingest/server_test.go, `TestIngestRejectsReboundHost`, `TestIngestAcceptsLoopbackHostNames`, `TestIngestSkipsHostGuardOffLoopback`; fuzz target internal/ingest/fuzz_test.go |
| M46: The recovered panic value and its stack are the two audit payloads in the ingest package that reach the line untrimmed, so both are folded before they are logged: the panic text through `foldSenderHome` over `core.Snippet` and the stack through `foldSenderHome` inside the `logcfg.Field` cap (the `debug.Stack` argument on the same call), both in the `recover` branch of `wrap` (internal/ingest/middleware.go). The fold is the sender's, not the local one (M49): a recovered value holds whatever the poster wrote and a stack frame is a path on the machine that built the binary, so either can name an account the local fold would not reach. M35's home fold covers the fields this process authors; this is the one place it quotes text it did not | a panic raised while holding a sender-authored event field carrying whatever the sender wrote, and a stack frame naming the build's file paths or another account, both landing in the stderr the operator pastes into a bug report (B1 disclosure, response readiness) | internal/ingest/middleware.go, the `recover` branch of `wrap`, and `foldSenderHome` (event.go); covered by M35's handler and the `logcfg.Field` cap |
| M48: The release's exported-surface gate cannot pass by comparing nothing. `check-api` reads the declarations `agentusage` exports now and the ones it exported at the last tag, and refuses a `VERSION` that drops one. It resolved that tag from `HEAD^`, and on the release runner `actions/checkout` checked the tree out at the default `fetch-depth: 1`, which carries neither the parent commit nor the tags, so `git describe` failed and the recipe's `|| exit 0` turned the failure into a pass: a tag push could remove an exported symbol, publish it, and report every gate green. The gate now asks whether the clone is shallow and refuses one with a message naming `fetch-depth: 0`, because a shallow clone and a repository's first commit both lack `HEAD^` and only the first of the two has anything to hide; `ALLOW_SHALLOW=1` overrides, and the release workflow checks the tag push out at full depth so the gate has the history it reads | a published release that removes an exported symbol, where a Go caller meets it as a compile error while this repository's own build and tests stay clean, against the same trust anchor as summary risk 3 (B5 tampering/repudiation) | Makefile, `CHECK_API`, a prerequisite of `release`; .github/workflows/release.yml, the `fetch-depth: 0` checkout |
| M47: The two name sets a startup warning prints are folded and capped. `reportedField` runs `core.SingleLine` and then `core.TruncateClusters` at `maxReportedName` 64 on every externally supplied name before it is written: the key out of `~/.gauntlet/agents.json` named by M44's unknown-key warning (`warnUnknownUsageKeys`), and the name out of the environment named by the unknown-environment warning (`warnUnknownEnv`). Both print through `reportedNames`, which is `reportedField` over the list, so `reportedField` is reached from that helper alone. Both are text this program did not write, and both land on the first lines a run prints, so a wrapper script or a supervisor that puts one escape sequence in a variable name would otherwise reach the operator's terminal as a clipboard write or a title change before any other text (B6 spoofing, terminal-integrity asset). The cap cuts between grapheme clusters, so a name ending in an emoji or a decomposed accent is never sliced mid-character, and those two warnings are the only paths that print an untrusted name: every other startup line names a flag, a file, or a value this process parsed | an escape sequence or an oversized key in a name reaching the operator's terminal, and a startup warning spending unbounded bytes on one name (B6, response-readiness disclosure) | cmd/toktop/validate.go, `maxReportedName`, `reportedField`, and the `warnUnknownEnv` call site; tests cmd/toktop/reported_field_test.go |
| M49: Every sender-shaped string reaching retained or reported state is folded for the sender's home as well as the local one. `foldSenderHome` (internal/ingest/event.go) is `core.RedactAnyUserHome` over `core.RedactHome`, and `RedactAnyUserHome` reads the account off the path rather than being told it, trying each of `userHomePrefixes` (`internal/core/redact.go`): `/home/`, `/Users/`, `\Users\`, `/var/home/`, `/export/home/`, `/nfs/home/`, `/srv/homes/`. Since `e2f34ae` both home folds compose the scan to NFC always (`norm.NFC.String` in `RedactUserHome`/`RedactAnyUserHome`, internal/core/redact.go) rather than the platform spelling fold, which is the identity off macOS: a peer's decomposed home beside the composed account the caller read from its ssh target survived every prefix fold and reached the log whole, and composing is the identity on already-composed text, which is what every producer here writes. The local fold alone reaches only the account this process runs as, and the normal case for this endpoint is a client posting from another host or another account, so the account in a client-shaped field is the one the sender chose. It is applied at the points that outlive the request and the run: the event fields (`Agent`, `Model`, `ViaEngine`, `Note`, `Kind`, and the raw line at event.go, 179), the echoed and logged `X-Request-Id` and the request path (middleware.go), and the recovered panic value and stack (M46). The prefix list overlaps, `/home/` being the tail of `/export/home/` and `/nfs/home/`, and one pass can leave a `~` with the rest of the path behind it for the next prefix, so the list is walked until a pass folds nothing: `/export/home/a/home/b` reads `~~` rather than `~/home/b`. Documented limits: a run of more than `maxAccountNameLen` 100 characters after a home prefix is read as a file name rather than an account, so a longer one survives; and the fold reaches only the seven prefixes named, so a sender whose home is spelled outside them is left as it arrived | an account name from a posting peer reaching the retained feed, the live dashboard, the `--once --json` report or a diagnostic line the operator pastes into a public issue (B1 disclosure, response readiness); a field rendered and then stored showing a redacted-once path | internal/core/redact.go, `RedactAnyUserHome`, `userHomePrefixes` and `maxAccountNameLen`; internal/ingest/event.go, `foldSenderHome`; tests internal/core/redact_test.go and `internal/core/redactany_fuzz_test.go`, which pin determinism, idempotence, no-growth and the no-spurious-tilde properties |
| M50: The `/proc` walk decodes the two kernel files it reads through one boundary, and drops what is not text. `procText` (agentusage/discover_linux.go, over `core.DropIllFormedBytes` in internal/core/truncate.go since `eed9cd7`) converts `comm` and `cmdline` to strings on the one shared helper -- a valid-string fast path, ill-formed bytes dropped (not folded to U+FFFD), so a kernel-cut name keys identically at both readers and a valid `Ã` survives whole -- and both call sites in `Discover` read through it rather than converting at each use. Neither file is required to hold valid UTF-8: the kernel fixes `comm` at `TASK_COMM_LEN-1` (15) bytes, so a binary named in a non-ASCII script is cut mid-rune, and `cmdline` holds whatever bytes the process's argv did. An ill-formed byte cannot be left in place because `canonicalTool` (agentusage/definitions.go, `norm.NFC.String`) composes to NFC and x/text leaves a lone 0xc3 in rather than dropping it, so half a rune would enter the agent identity as a key no other reader of the same process can produce, and whether a built-in name still matched would depend on which side of the cut the walk landed. Dropping the byte is the safe direction: a name that lost a byte matches no agent, which is the right answer for a process this walk cannot name, and `resolveAgent` returning "" drops the process from discovery rather than attributing its tokens to an agent the operator never ran (B7 tampering; terminal-integrity and dashboard-integrity assets). Pinned by `TestProcTextDropsIllFormedBytes` and `TestCanonicalToolOverCutNameIsValid` (agentusage/discover_linux_proc_text_test.go). Since `a4ecb9a` the `comm` read trims ASCII only (`core.TrimASCIIWS(core.DropIllFormedBytes(name))` in agentusage/discover_linux.go), so a trailing NBSP or ideographic space cannot alias the built-in name it only Unicode-trims to (`TestCanonicalToolKeepsUnicodeSpaceEdges` in agentusage/discover_linux_proc_text_test.go); since `e2f34ae`/`a4ecb9a` an AMD firmware product name marks each ill-formed byte as U+FFFD at the boundary (`strings.ToValidUTF8` in `scanAmdSysfs`, internal/gpu/gpu_linux.go; `TestScanAmdSysfsMarksIllFormed` and `TestScanAmdSysfsMarksIllFormedProductName`) instead of dropping it inside `ModelName`, and a `/proc` stat field that does not parse contributes zero per-field while an out-of-range value still saturates (`procStatCPUAndRSS` in internal/procs/procs_linux.go, `b27a14d`) | an agent identity keyed on an ill-formed string, or a process whose tokens are credited to whichever built-in name the cut happened to leave matchable (B7 spoofing/tampering) | agentusage/discover_linux.go, `procText` and the two reads in `Discover`; agentusage/definitions.go, `canonicalTool`; agentusage/discover.go, `agentName` and `resolveAgent`. The ps-listing splits that feed this walk take the same ASCII-only cut: agentusage keeps its space-only split (`strings.FieldsFunc` over space in agentusage/discover.go, since `c708289`), and the darwin `ps` listing and the remote `/proc` scan since `629b86c` split through the one `core.SplitASCIIWS` (internal/core/asciisplit.go, space/tab over the raw bytes) -- either way a nonbreaking-space join still separates no fields, so a path holding one is not torn at the Unicode space. The darwin listing reaches that split through `procText` (`listDarwin` in internal/procs/procs_darwin.go), which drops ill-formed bytes the way this walk does; the remote scan coerces with `strings.ToValidUTF8` before its split (`parseProcScan` in internal/remote/discover.go). The split itself is fuzzed since `2521f20`: `FuzzSplitASCIIWS` (internal/core/asciisplit_fuzz_test.go) pins it to the `strings.FieldsFunc` over space/tab oracle plus the no-tear property a caller relies on -- no field carries a separator, joining the fields loses nothing but separator runs, and no Unicode space alone produces a split, over raw ill-formed bytes as `procText` hands them over |
| M51: A retained-append answer stays true of a feed holding more than its window. `AppendRetained` (internal/core/core.go) tests `len(s) >= max` rather than `len(s) == max`, so a feed restored from anywhere else is read as the full case it is. An exactly-max test read a feed over the cap as not-yet-full, inserted an arrival that `AppendSorted` trimmed away on the same call, and answered `true` for an event nothing holds, which is the one answer this function exists to keep out of a caller's id ledger and out of the `stored` count it reports back to a sender (B1/B7 tampering, response readiness). Every caller today builds its feed through this function or `AppendSorted` at the same max, so the two lengths always agree and the distinction is invisible; the at-least form is what keeps the answer true if one does not. The refusal path is already latched and audited: `refuseForWindow` (internal/collector/agents.go) records the run of events the window turned away and `storedForWindow` closes it, so a sender whose clock lags reads "kept nothing" with a reason rather than a replay-shaped gap. Pinned by `TestAppendRetainedRefusesOnAFeedOverTheCap` (internal/core/core_test.go) | a `stored` count reporting an event as retained when the feed holds nothing, so the ingest answer and the collector's id ledger both record an event no dashboard row ever showed (B1 tampering) | internal/core/core.go, `AppendRetained`; internal/collector/agents.go, the `AppendRetained` call in `RecordAgent` and the `refuseForWindow` branch beside it |
| M52: One cross-process lock implementation for both read-modify-writes toktop owns, fail-closed, with the properties that make it a gate rather than a file. `lockfile.With` (internal/lockfile/lockfile.go) creates with `O_CREATE\|O_EXCL` at 0600, so acquisition is atomic on every filesystem toktop runs on, which a flock over the target file is not on Windows; a create that fails for any reason other than `EEXIST` fails the guarded work with `cannot take the lock at ...` and the create error folded in (`ed86ab38`, pinned by `TestWithFailsWhenTheLockCannotBeCreated` in internal/lockfile/lockfile_test.go) — there is no unlocked fallback. It stamps a per-acquisition token (pid plus a process-local counter, `newToken`) and releases only while the file still carries that token, claimed by one rename (`removeIfStillLockedTo` in internal/lockfile/unlink.go, `21c3759`): renaming the lock to a fresh private name takes whichever inode the name points at in one directory operation, so the file read back is the file removed, and a peer recreating the name afterwards creates a different file the remove never names; a mismatch is linked back only while the name is still free (`putBack`/`claimAside` in internal/lockfile/unlink.go), never renamed over a peer's fresh lock; since `2575f7b` the claim rename itself is flushed through `core.SyncDir` before it is acted on (`claimAside` failing the claim when the flush fails, so a crash cannot resurrect the lock beside its claim name, pinned by `TestLockfileClaimRenameIsFlushed` in internal/repogate/lockfile_claim_gate_test.go; M59), and since `9c074b6` the put-back reports its failure to the caller (`putBack` returning `error`, `TestPutBackFailureIsSurfaced` in internal/lockfile/lockfile_test.go) rather than discarding it over a peer's fresh lock. Before `21c3759` the release read the token and then removed the name, so a break landing between the read and the remove handed the section to a peer whose fresh lock the releaser then deleted. The stale break is the same rename-claim (`removeIfStale` in internal/lockfile/unlink.go): it removes the claimed file only while it still carries the mtime judged stale, so a name rebound to a fresh lock between the judge's stat and the claim is put back and the new holder's lock stands (pinned by `TestWithExcludesUnderConcurrentReleaseAndBreak` in internal/lockfile/exclude_test.go). The process that broke a stale lock and handed the section to a peer therefore cannot delete the peer's lock on its way out. The stale break is itself guarded (`f17f9837`): past `Stale` (aged through `core.Age`, internal/core/elapsed.go, which floors a negative age at zero) the lock is broken only when `holderAlive` finds the pid named in its token is not running — `pidAlive` is signal 0 on Unix (any error other than `ESRCH` reads as alive) and `PROCESS_QUERY_LIMITED_INFORMATION` + `STILL_ACTIVE` on Windows (any open/query error reads as alive) — so a forward clock step cannot make a live holder look stale; since `4fc0178` the break also requires the lock's mtime not after now (`!info.ModTime().After(now())` in `With`, internal/lockfile/lockfile.go), so a lock stamped in the future by a stepped clock is not aged into a break under its live holder either. Own pid, an unparsable token, or a foreign pid answer false and leave the age rule in charge. That own-pid answer sets the in-process limit the file lock alone cannot close: past `Stale` a waiter in this same process would read a live peer goroutine's lock -- which also names this pid -- as breakable debris and enter beside the holder, so since `7e7d1c3` `With` first takes a per-path process-local mutex (`acquireInProcess` over `inProcessLocks`, internal/lockfile/lockfile.go) for the acquisition loop plus `fn`, keyed by path so unrelated locks do not block each other and never held while acquiring another path's entry (a nested same-path `With` from one goroutine would self-deadlock; no caller nests -- `lockInstall` and `lockStore` wrap distinct paths); since `a4ba41b` both in-process tables -- this one and the pin store's `acquireStoreMutex` over `storeMuTable` (internal/remote/knownhosts.go) -- are reference-counted and delete their entry when the last user lets go, so a caller minting a fresh path per operation no longer retains one mutex per path for the life of the process (`TestInProcessTableEvictsIdlePaths` in internal/lockfile/evict_test.go, `TestStoreTableEvictsIdlePaths` in internal/remote/storeevict_test.go, each also asserting in internal/remote/remote_test.go that no registry entry survives release; the former `sync.Map` registries `inProcessMutex`/`storeMutex` are gone). Across processes the file still does the excluding, and a peer process's holder names a foreign pid, which `holderAlive` leaves to the age rule for a full `Stale` window. The break is retried only once both the unlink and its `core.SyncDir` flush succeed, and a failure is carried to the give-up as `breakErr` rather than spinning or blaming a peer. `lockStore` creates the store's directory at 0700 before taking `known_hosts.lock`, so a first connect on a fresh install takes the lock instead of failing it. On the install side the section covers the whole replace and not only the rename at its end: `applyTo` (internal/selfupdate/install.go) runs the pre-download recovery under `lockInstall` as well as `installIfChanged`, because `installDisplacing` makes the installed path missing *by design* between renaming the running binary aside and renaming the new one in, so a peer that stat-ed that path without the lock read a live install as the debris of a kill and renamed the peer's displaced binary back over the path the peer was about to write (2c4ec1ad, pinned by `internal/selfupdate/recover_peer_test.go`) | two toktop processes last-writing the host-key store away and forcing a silent re-TOFU, an unsynchronized read-modify-write on an uncreatable lock, or a stale-break (age or clock step) handing two holders the install section at once (B8 tampering, B3 spoofing, B5 repudiation); a future-stamped lock mtime is never broken on age alone (`4fc0178`): the forward-step signature waits out the deadline instead of reading as instantly stale; a future-dated stamp ages as zero through `core.Age` and expires on the next comparison rather than pinning the lock for the life of the run (`b4401a9`; internal/core/elapsed.go, `Age`) | internal/lockfile/lockfile.go, `With`, `holderAlive`, `newToken`, `removeIfStillLockedTo`, `removeIfStale`, `acquireInProcess`, `inProcessLocks`, `Policy`; internal/lockfile/unlink.go, `removeIfStillLockedTo`, `removeIfStale`, `claimAside`, `putBack`; internal/lockfile/lockfile_notwindows.go / lockfile_windows.go, `pidAlive`; internal/core/elapsed.go, `Age`; internal/remote/knownhosts.go, `lockStore`, `acquireStoreMutex` and `storeMuTable`; internal/selfupdate/install.go, `lockInstall`; tests internal/lockfile/lockfile_test.go (`TestWithFailsWhenTheLockCannotBeCreated`), internal/remote/knownhosts_superseded_test.go, internal/lockfile/lock_fuzz_test.go (`FuzzLockTokenRead`), internal/lockfile/exclude_test.go, internal/lockfile/evict_test.go (`TestInProcessTableEvictsIdlePaths`), internal/remote/storeevict_test.go (`TestStoreTableEvictsIdlePaths`) |
| M53: An audit line stderr refused is reported rather than lost in silence. The slog API discards whatever a handler's `Handle` returns, so every line written through `logcfg.Logger()` was dropped with nothing anywhere saying so: a full disk, a closed redirect, or a pipe whose reader had gone left the operator with a log that reads as a run where nothing happened, on the exact lines that exist to say a store backup failed, a store was read back from its copy, or a rename could not be made durable. The logger now writes through a `lossWriter` that counts a refused or short write and `lossHandler` reports the pending count as one line of its own on the next line the channel accepts, naming the first reason. The count is said once rather than per refusal, because a sink that is already failing is the channel the warning would have to travel on, and it is written through the inner handler so M35's home fold still applies to it. The count is reset when reported, so a run that recovers reports the next loss rather than re-reporting an old one. The count is per process rather than per logger (`stderrLoss`): every auditing package holds `logcfg.Logger` as a func value and calls it per line, so a counter built inside the call was read by nothing after the line it counted, and the loss existed only on paper. Documented limits: a run whose channel never takes another line reports nothing, since stderr is the only sink this logger has and reporting into a channel that refuses is how the first line was lost; and a partial write is reported as a loss rather than replayed, since a half-written record is a line no parser can read | an operator reading a log with a hole in it as a run where nothing was reported, and the hole landing exactly on the recovery lines that are the only record a loss happened (B5 repudiation, response readiness) | internal/logcfg/logcfg.go, `Logger`, `lossWriter`, `lossHandler` and `lostNotice`; tests internal/logcfg/loss_test.go |
| M54: The site's one inline script is admitted by a hash, and the hash is the script's own served text rather than a comment beside it. `SCRIPT_HASH` is a `sha256-` base64 digest of the `<script>` body in the page, interpolated into the `script-src` of `SECURITY_HEADERS` (site/worker.js), so `default-src 'none'` stops applying to scripts and exactly one text is allowed. Two tests hold that pair together from the bytes the Worker actually serves: `site/worker.test.js` recomputes the digest from the served page and compares it against the header, and asserts the policy is not opened further (`SCRIPT_SRC_RE`, `SCRIPT_WILDCARD_RE`, and the refusal of `script-src 'unsafe-inline'`); the second asserts the page carries one script, that it is not async, and that it only observes `.bar` and writes an offset, refusing a network call. The Worker's own error lines are capped at whole grapheme clusters since `e8705f2`: `capCodePoints` over the `graphemeSegmenter` (`Intl.Segmenter`, granularity grapheme) in `site/worker.js` cuts `reasonLine` (200) and `stackLine` (2048) cluster by cluster, so a cut that would split a flag, a ZWJ-joined emoji or a decomposed accent no longer prints a lone regional indicator, a stranded joiner or a bare base letter in the JSON log line an operator reads; with no segmenter the fallback drops the strandable tail (trailing joiner, lone trailing regional indicator, base whose combining mark was cut). A reader with scripting off gets the `:root { --bar-h: 20rem }` fallback, so the page stays readable when the admitted script does not run. Since `5724801` the stop-blink button toggles `aria-pressed` instead of disabling itself, so activating it no longer drops keyboard focus to `<body>`; and since `6bdfcaa` the site spec declares the Worker's HTTP-date headers (`Date`, `Last-Modified`) with the `http-date` format and the Worker tests pin that spelling (docs/openapi-site.yaml, site/worker.test.js), so the declared contract matches the header the runtime actually sends | script injection into the only origin in this repository a stranger can reach, from any future path that interpolates a request value into the page, and the quieter failure of the page silently reverting to the over-clearing offset when the script and the header drift apart (B9 tampering; asset: dashboard integrity, extended to the site) | site/worker.js, `SCRIPT_HASH` and the `script-src` entry of `SECURITY_HEADERS`; site/worker.test.js, `SCRIPT_SRC_RE`, `SCRIPT_WILDCARD_RE` and the two tests named above. The capture paths hold the same fail-closed shape for the asset store: only 200 and 304 are answers the surface documents, so any other store status becomes the Worker's own `asset-store-error` envelope -- an error status kept, a 2xx/3xx (a 206 slice, a redirect's `Location`) rewritten to 502 with the store's status named in the audit line, and a store 429/503's `Retry-After` forwarded (`f86141e`; site/worker.js, the `asset.status !== 200 && asset.status !== 304` branch in `handle`); the degraded-health probe is fail-closed the same way now: `captureUnavailable` (site/worker.js) accepts only a 200 or 304 from the asset store's HEAD, where any status under 400 passed before, so a store answering another 2xx or a 3xx -- neither of which serves a capture -- no longer lets `/health` answer `ok` over a site whose every image is a 502 (`3326dd5`); and the security-header set `SECURITY_HEADERS` already sent on every answer is stated in docs/openapi-site.yaml (`3326dd5`), so the documented surface and the served one cannot drift silently (B9). A capture `304` no longer forwards the store's `Content-Length` (`7c4dcdd`; site/worker.js, the `asset.status === 304` branch, `headers.delete("content-length")` on the 304 arm before asking for a body): the not-modified answer carried the length of a body the fresh copy does not have, telling a cache the fresh copy is the size of the stored one, where the OpenAPI had already declared the lengths on 200 answers alone; docs/openapi-site.yaml now states that 502 as well (`e44f1ad`), so the documented image answers are exactly the documented 200/304 pair plus the Worker's own error envelope, and a store status the surface never documented cannot be re-documented by the Worker alone | | M55: A generation that answered nothing is not recorded as one. A model that declines and a host-side content filter that cuts a stream both arrive over HTTP 200 carrying the shape of an ordinary completion, so decoded as one they yield a time to first token and a decode rate for text no model produced, rendered beside real measurements with nothing to tell them apart. `refusalMessage` (internal/probe/refusal.go) reads a choice's own refusal field first and then its finish reason against a deliberately closed set of provider vocabularies (`refusedFinishReasons`: `content_filter`, `refusal`, `SAFETY`, `RECITATION`, `BLOCKLIST`, `PROHIBITED_CONTENT`, `SPII`), on the streaming and the non-streaming OpenAI paths alike (internal/probe/openai.go, the SSE loop and the `postOpenAI` gate) and on Ollama's `done_reason` (internal/probe/ollama.go). The set is closed rather than open, so a spelling a provider adds later is not read as a refusal and a healthy engine is not called broken; the reason is engine-chosen text and takes the same bound and terminal-escape stripping an engine error does (`engineErrorText`). This is the refusal for the answers that carry the failure inside the choices, where the existing engine-error paths could not see it | a filtered or declining engine publishing a throughput and a time to first token for text no model produced, as a real row of the probe pane (B2 tampering; asset: dashboard integrity) | internal/probe/refusal.go, `refusedFinishReasons` and `refusalMessage`; internal/probe/openai.go, the streaming and `postOpenAI` gates; internal/probe/ollama.go, the `done_reason` check; tests internal/probe/refusal_test.go | | M56: One output selection and one failure contract for every invocation shape. `-o`/`--output`/`--json` are peeled before the command word (`peelLeadingOutput`), dropped and recovered after it for the subcommands that parse their own FlagSet (`dropOutputFlagsMode`), and merged with the top-level flags (`mergeOutput`, with `mergeCallerMode` for a forwarded `--json`); a conflict is a usage error. The two after-the-word scans were one bug each and are now one scan (`scanOutputFlags`, with `dropOutputFlagsMode` and `absorbOutput` as its two callers): `mergeOutput` folds the original args through `absorbOutput` so conflicting trailing values the FlagSet would collapse to its last (`-o json -o text`) still conflict, and an explicit trailing `auto` after a leading `json` resolves to json rather than erasing it. A `--plain` replaced by JSON off-terminal is named in both spellings (`warnIgnoredOutput`, cmd/toktop/validate.go): explicit `-o json`, and bare piped `--plain` whose resolved format is JSON without `--json` having been passed. `resolvedFormat` maps `auto` to JSON off a terminal and to text on one, so a piped run and a JSON run are the same format. In JSON mode every failure is the `reportError` envelope as the last stderr line and nothing else — the subcommands suppress their prose usage screens (`isJSONFormat` gates `usageError` and `updateErrMode` in place of the printed screen), so a consumer parsing stderr never has to skip a human screen to find the error. Exit codes are the named constants in cmd/toktop/output.go: `exitFailure` 1, `exitUsage` 2, `exitTTYRequired` 4 (the live-dashboard TTY refusal, entry point 2), and 130 for an interrupted `update`. `schema` is always JSON on success and reads nothing external; its field set is pinned to the report's (`cmd/toktop/clispec_test.go`), so a published name that stops being emitted fails a test rather than drifting silently. A bare `help` word after `schema` filters to the `help` command the spec itself lists, like every sibling, rather than answering the help screen — only a `--help` flag does that (`b57f1cd`; `runSchema` in cmd/toktop/schema.go). `dashboard` and `snapshot` are words on the same switch, not new parsers: `snapshot` sets `once` and then runs the ordinary flag path, `dashboard` leaves it unset. `--json` folds by effective last value, not by presence (`a4f9e0f`): `--json=false` visits `json` in the FlagSet with a false value, so `mergeOutput` and the post-merge `jsonFlag` fold (`absorbedSpec.json || f.jsonOut`, cmd/toktop/main.go) clear it rather than forcing JSON, and `--json=false -o text` is a text run, not a conflict. Since `f2c2aa8` `mergeOutput` derives `jsonFromFlags` from the FlagSet value (`f.jsonOut`, forced true only when called with no scan args and `explicit["json"]` -- there the visit is the only record) and conflicts `(merged.json || jsonFromFlags)` against `--output text`: with scan args the fold already carries the last value including a false one, so presence must not count again or `--json=false` would conflict with `-o text`; the FlagSet bool is the last value either way. The same ruling covers the two bool subcommand spellings: a `<name>=false` spelling of `--help`/`--version` is honored or refused as a value (`dropFalseBoolFlags`, `boolFlagForm`, `isHelpArg`/`isVersionArg` in cmd/toktop/help.go), never answered with the help screen a bare `--help` would get. An unknown flag beside a subcommand is named rather than read as a target (`unknownFlagIn` in cmd/toktop/completion.go, `flagToken` in cmd/toktop/help.go, `unknownFlagIn`/`explicitHelpArg` at the `help`/`version`/`schema`/`completion` entries): the error names the undefined flag as written, with a trailing `=value` dropped, instead of the FlagSet's single-dash spelling or a positional-arg refusal | a scripted consumer reading the wrong format's errors, or a maintenance change that makes one subcommand refuse in prose while the others refuse in JSON, leaving the piped output unparsable in exactly the automation the JSON mode exists for; a TTY refusal that looked like a collect failure (exit 1) and was retried forever instead of being named `tty_required`; `--json=false` forcing JSON (or `--help=false` serving help), a presence-not-value fold that made the documented undo spelling do the opposite of what it says | cmd/toktop/output.go, `peelLeadingOutput`, `dropOutputFlagsMode`, `scanOutputFlags`, `absorbOutput`, `mergeOutput`, `mergeCallerMode`, `explicitHelpArg`; cmd/toktop/help.go, `dropFalseBoolFlags`, `boolFlagForm`, `isHelpArg`, `isVersionArg`, `flagToken`; cmd/toktop/completion.go, `unknownFlagIn`; cmd/toktop/validate.go, `warnIgnoredOutput`, `resolvedFormat`, `reportError`, `usageFail`, `usageError`, `isJSONFormat`, `exitFailure`/`exitUsage`/`exitTTYRequired`; cmd/toktop/schema.go, `runSchema`, `newSchema`; cmd/toktop/help.go, `runHelpMode`, `runVersionMode`, `rejectExtraMode`; cmd/toktop/update.go, `runUpdateMode`, `updateErrMode`; tests cmd/toktop/clispec_test.go, cmd/toktop/main_test.go, `TestJSONBoolSpellings`, `TestMergeOutputConflicts`, the argv/output fuzz targets `FuzzPeelLeadingOutput` (cmd/toktop/argv_fuzz_test.go) and `FuzzOutputArgvScans` (cmd/toktop/output_fuzz_test.go; `5ad6cf9`, `7a9d5a4`) | | M57: The ASCII fold that decides whether a name is local is ASCII-only, and ill-formed UTF-8 is dropped before it is compared or stored. `core.FoldASCII` (internal/core/fold.go) folds A-Z only, where `strings.EqualFold` also folds U+212A onto `k` and U+017F onto `s`: a host named with the Kelvin sign would read as `localhost` under `EqualFold` and is refused as a name this machine is not under the ASCII fold (`loopbackHostGuard` in internal/ingest/middleware.go, which folds the name over its NFC form with `FoldASCII`). The same ruling now decides the other two places that ask whether a name is this machine: `localHost` in cmd/toktop/endpoints.go (routable-bind warning and the cleartext `--add` exemption, NFC-composed then `FoldASCII`, trailing dot trimmed) and `loopbackPort` in internal/collector/rates.go (same-engine process attribution), so a name under the reserved `.localhost` suffix and the fully-qualified `localhost.` spelling attribute alike on every parser rather than only at the ingest guard. The same fold decides the engine-protocol tokens in internal/provider/openai.go (`stream`/`data:` framing), where a long-s spelling must not open a stream. Since `bead5f9` the NFC half of the same ruling decides the probe ordering and the via-engine label too: `ProbeCmp` compares `Addr` and `Model` through `CanonicalAgent` (internal/core/core.go), so the NFC and NFD spellings of one endpoint order as one slot rather than two, and `Summarize` composes `ViaEngine` through `CanonicalAgent` before comparing it (internal/core/agents.go), so the two spellings of one accented endpoint are one engine rather than a split that withdraws the label — the composed spelling is the label kept. `dropIllFormed` (internal/core/truncate.go) then removes every ill-formed byte — a stray continuation, a truncated sequence, a lone surrogate half — inside `core.ClampField` and `core.CanonicalAgent`, so engine answers, CLI fields, agent rows and transcript tails are stored as valid UTF-8 (dropping, the way the sanitizer's slow path drops, rather than replacing with U+FFFD, which would invent a visible character the source never held); the homedir fold in internal/core/redact.go compares on the same ASCII half (`asciiLower`). Bytes that never decode therefore cannot be smuggled past a rune-wise comparison as different text than the check saw. The display locale is POSIX-category aware since `778f3d2`: `LC_NUMERIC` outranks `LC_ALL`/`LANG` for number formatting (`NumericTag`, `numPrinter` in internal/ui/format.go; since `fa98a3a` `core.TrimASCIIWS` (internal/core/fold.go) trims only ASCII whitespace at the config and IDN gates and `core.FoldCase` folds IDN hosts by Unicode case before the ASCII compare, and since `2d8fc0a` a leading BOM is stripped before a token/frame boundary is judged with the composed spelling folded first, so the same logical field spelled either way is one field, `core.NumericTag` in internal/core/locale.go) and `LC_COLLATE` outranks them for agent-name ordering (since `fdc840f` the unexported `collateTagOnce`/`displayTag` pair and `compareNames`, the sort tie-break in internal/core/agents.go; the exported `CollateTag`/`DisplayTag`/`CompareNames` are gone), each falling back through `LC_ALL` then `LANG` then the root locale, with `C`/`POSIX` pinning to root rather than falling through, and since `2624e5d` an unparsable or codeset-only value (`garbage`, `.UTF-8`, `@euro`) falling through to the next variable like an empty one rather than pinning root (`displayTagFromEnvLookup` in internal/core/locale.go), so `LC_NUMERIC=garbage` over a `de_DE` LANG reads `de-DE` instead of silently dropping to the root. `core.LocaleEnvVars()` (a func since `fdc840f`, so no caller can reorder the exported slice) names the whole set `LC_NUMERIC`/`LC_COLLATE`/`LC_ALL`/`LANG`, and `--help` (cmd/toktop/help.go, the Environment block) and the README table document it: a category value re-decimalizes numbers or re-orders names only as the operator-visible tables say it does (known gap 9 closed for the display locale). Ports canonicalise the same way since `595c03d`: `core.CanonicalPort` (internal/core/endpointkey.go) strips leading zeros (all-zero folds to one zero) and every identity fold calls it -- `core.EndpointKey` for the collector poll key and `cmd/toktop/endpoints.go` `addKey` for the `--add` duplicate check, `bearer.originOf` for token admission (M1) and `TrustedReleaseURL` for the update's https-port test (M18) -- so `:0443` and `:443` are one port in every comparison the model makes | a port spelled with leading zeros (`:0443`, `:08080`) read as a different port in one fold and the same port in another, so a trusted-host or https-port test, a bearer origin, a poll key or a duplicate check disagrees with the port actually dialled since `595c03d` (B2 spoofing); a Unicode-fold twin of a trusted name (`localhost`, a protocol token, `$HOME`) admitted as the name itself, or an ill-formed byte sequence that survives a rune-wise check as different text than the check saw (B1 spoofing, B2 tampering); a hostile or stray `LC_NUMERIC`/`LC_COLLATE` silently re-decimalizing numbers or re-ordering names the operator reads as evidence (B6 tampering, low) | internal/core/fold.go, `FoldCase`, `FoldASCII`; internal/core/truncate.go, `dropIllFormed`, `ClampField`; internal/core/agents.go, `CanonicalAgent`; internal/core/truncate_test.go, `TestClampFieldDropsIllFormedUTF8`; internal/ingest/middleware.go, `loopbackHostGuard`; cmd/toktop/endpoints.go, `localHost`, `routableBind`; internal/collector/rates.go, `loopbackPort`; internal/core/redact.go, `asciiLower`; internal/core/endpointkey.go, `CanonicalPort`, `EndpointKey`; internal/provider/openai.go, the `FoldASCII` call beside the framing check; internal/core/locale.go, `LocaleEnvVars()`, `NumericTag`, `displayTag`, `collateTagOnce`, `compareNames`, `displayTagFromEnvCategory`; internal/core/agents.go, `compareNames` call; internal/ui/format.go, `numPrinter` | | M58: Shared collector state a queued run can touch is either serialized or clocked by the run that queued it, and per-run maps do not outlive their run. The dsh zstd decoder is process-wide (`dshDec` in agentusage/dsh.go) and the OpenAI probe shape memo is a package-level cache (`shapeMemo` in internal/probe/openai.go, bounded at `shapeMemoMax` 64 with oldest-first eviction, hence M10's entry); both are now taken under a mutex (`dshDecMu`, `shapeMemoMu`, with `forgetShapeUpTo` dropping a memo only while it names no shape beyond the refused one so a concurrent probe's proof is not discarded). The provider version caches time their retry and refresh windows from `provider.SetNow` (internal/provider/provider.go, `SetNow`, set from `Collector.SetNow` in internal/collector/collector.go at construction) rather than a wall clock, so a replayed run ages its windows in replay time and a fixed gap under a stepped clock keeps the bound it was meant to keep (the same rule M39 records for the ingest bodies). `pruneStaleKeys` (internal/collector/collector.go) drops per-provider state for keys the current provider set no longer holds on a run claim — every history/map field the struct carries (`histOut`, `histIn`, `prev`, `down`, `errFold`, `lastModel`, `kvPct`, `slow`, `scrape`) plus `probeBackoff`/`probeLast`/`probeDown` under `probeMu` — so a long run that re-discovers its providers cannot accumulate counters for hosts it stopped polling, and a stale backoff for a dropped key cannot throttle a later provider that reuses the key. The key itself is NFC-composed (`providerKey`, internal/collector/health.go, `ad0feae3`): the same endpoint spelled NFC and NFD is one key, so the two spellings cannot keep separate baselines, rings and health latches and sum one engine twice. The key also canonicalises the port since `595c03d`: the endpoint folds through `core.EndpointKey`, which runs the port through `core.CanonicalPort`, so `:08080` and `:8080` are one poll key and cannot keep two baselines either (M1, M57); the same fold (`remote.foldHost`) makes the two spellings one dial target, and `sameSpelling`/`uniqueRoots` (agentusage/pathnorm.go, watcher.go) one watch root, with `parseAdd` in cmd/toktop/endpoints.go folding the `--add` endpoint the same way. | a data race on the shared decoder or memo between the poll goroutine and a one-shot report (correctness/availability, the class M39 records for clocks); a version window compared against a clock the run does not step, refreshing or refusing at replay-scrambled times (B2 integrity); unbounded per-provider bookkeeping across a long run (B2/B7 DoS) | agentusage/dsh.go, `dshDecMu`; internal/probe/openai.go, `shapeMemo`, `shapeMemoMu`, `shapeMemoMax`, `forgetShapeUpTo`; internal/provider/provider.go, `SetNow`; internal/collector/collector.go, `Collector.SetNow` wiring, `pruneStaleKeys`; internal/collector/health.go, `providerKey`, `endpointKey`; internal/core/endpointkey.go, `EndpointKey`, `CanonicalPort`; internal/remote/target.go, `foldHost`; agentusage/pathnorm.go, `sameSpelling`; agentusage/watcher.go, `uniqueRoots`; cmd/toktop/endpoints.go, `parseAdd`. Two more bounds landed on the same shared-state rule: the session-baseline map is capped per store at `sourceBaseCap` (= `stateCap`, agentusage/watcher.go `pruneSourceBase`, stalest-last-named released first) so a store that keeps starting sessions cannot retain one baseline per session for the life of a long-lived dashboard (`b5f8844`), and every long-lived engine client shares the one transport pool `bearer.EngineTransport` (internal/bearer/transport.go since `30e9e91`) instead of per-client clones each pinning half-dead idle connections (`b5f8844`; internal/probe/probe.go client); agentusage/watcher.go, `sourceBaseCap`, `pruneSourceBase`; internal/bearer/transport.go, `EngineTransport`; internal/probe/probe.go. Two tails of the same rule landed after this row was written and are recorded here rather than as a new row: a demo run's outage latches age on the simulated timeline (`agentusage.SetNow` over `pkgClock` in agentusage/candidates.go, wired from cmd/toktop/main.go beside `logcfg.SetNow`, `a2a99fe`) and the demo origin no longer pins itself on read (`originPinned` in internal/demo/demo.go: `Origin()` reports zero until `SetOrigin`, the first frame, or the first stamp pins it, and `cmd/toktop/main.go` pins the launch instant with `demoSrc.Now()` before the run goroutine starts, `699f6a8`/`d964d2b`), so a seeded replay's frames and recovery lines alike replay from seed and origin. Hot-reload is likewise off in a demo run (`!f.noReload && !f.demo` at the `runTUI` call), so a replay never restarts into a rebuilt image |
| M61: Concurrent ssh teardown runs once, and every caller waits for it. `Client.Close` (internal/remote/client.go) runs its body under `teardown sync.Once` (`a86fe69`): the connection close, listener reclaim and keepalive join happen in the one caller that wins the `Once`, and a duplicate `Close` blocks until that teardown finishes instead of returning over listeners still being reclaimed or a keepalive goroutine still exiting -- and records no loss for a close the operator asked for. The port fold the teardown's peers share landed with it: `core.CanonicalPort` (internal/core/limits.go) drops leading zeros (`080` is `80`, `011434` is `11434`, non-decimal or overflowing spellings unchanged), folded in `core.EndpointKey` (internal/core/endpointkey.go; `93abcb9`), bearer `originOf` (internal/bearer/bearer.go; `595c03d`), selfupdate `httpsPort` (internal/selfupdate/release.go; `595c03d`) and `addKey` (cmd/toktop/endpoints.go, delegating to `EndpointKey`; `93abcb9`): one engine spelled each way summed twice, polled twice, or held its bearer token home before the fold | a half-torn client observed by a concurrent `Close` -- a listener still tracked, a keepalive still reading pacing -- and one port spelled two ways holding two identities (a duplicate endpoint, a token origin that never matches admission) (B3/B4 tampering, B2 spoofing) | internal/remote/client.go, `Close`, `teardown`; internal/core/limits.go, `CanonicalPort`; internal/core/endpointkey.go, `EndpointKey`; internal/bearer/bearer.go, `originOf`; internal/selfupdate/release.go, `httpsPort`; cmd/toktop/endpoints.go, `addKey`; tests internal/remote/client_test.go (`TestConcurrentCloseRunsOnce`), internal/bearer/originport_test.go, cmd/toktop/addkey_port_test.go |
| M59: Unlinks and rollbacks that follow a rename are flushed like the rename itself. `core.SyncDir` (internal/core/fs.go) now reports why a flush failed, and the callers that remove a file after placing its replacement turn that into the operation's own error: the lockfile's stale-break unlink and its `With` removal (internal/lockfile/lockfile.go) and, since `2575f7b`, the lock rename-claim itself (`claimAside` in internal/lockfile/unlink.go flushing through `core.SyncDir` since `2575f7b` before the remove/put-back acts on the claim name, so an unflushed claim cannot resurrect the lock beside its private name on crash, pinned by `TestLockfileClaimRenameIsFlushed` in internal/repogate/lockfile_claim_gate_test.go; `putBack` failures are returned since `9c074b6`), the known-hosts repair `restoreStore` and the operator-removal settle `settleOperatorRestore` (internal/remote/knownhosts.go), and the self-update rollback `restoreDisplaced` beside the install paths (internal/selfupdate/install.go). A crash between the rename and an unflushed unlink can no longer leave the displaced copy or the stale lock resurrected as if the removal never happened; where the removal is the security-relevant step (the rejected-key settle, the displaced binary put back), the failure is the operation's result rather than a silent best effort. This extends M12's checked flush from the pins and the install to the removals around them. `SyncDir` itself joins a failed close to a successful sync since `c9e0c72` (`errors.Join` in internal/core/fs_syncdir_notwindows.go), so a flush that synced and then failed to close still reports failure to the caller deciding durability Since `4fc0178` the stale-temp sweep beside those flushes keeps a future-stamped staging file for a later sweep (`core.SweepStaleTemps`, internal/core/fs.go: an mtime after now is a forward clock step's signature, not age, so the in-flight file a peer is about to rename is not unlinked under it). | a crash resurrecting a removed lock, a displaced binary or an operator-deleted pin store, so the next run acts on state the operator already discarded (B4/B5/B8 tampering) | internal/core/fs.go, `SyncDir`; internal/core/fs_syncdir_notwindows.go, `SyncDir`; internal/lockfile/lockfile.go, `With`; internal/remote/knownhosts.go, `restoreStore`, `settleOperatorRestore`; internal/selfupdate/install.go, `install`, `installDisplacing`, `restoreDisplaced`; Makefile `sync_path`/`SYNC_PATH_FN` (the Makefile twin of `core.SyncDir` since `cad0dfa`: `perl` flush on POSIX, reported success on Windows where NTFS journals the metadata through, the same reason `core.SyncDir` is a no-op there -- the site markers and `make install` flush each marker write, clear, move and install rename before the recipe reports success, and `make check-durable-markers` in `make check` plus its Linux-only CI step in .github/workflows/ci.yml refuse a recipe that drops a flush; pinned by internal/repogate/durable_markers_test.go; this extends the flush rule from the Go paths to the deploy/rollback and install recipes that carry the same record). The Makefile recipes that carry the deploy record and the installed binary flush the same way since `cad0dfa`: `sync_path` (Makefile, `SYNC_PATH_FN`) is called after every site-marker create, clear and move (`.toktop-site/site.deployed/`, `.toktop-site/site.rolled-back/`, the manifest write), and since `705b3eb` after the two failure-arm clears of the deploy record as well (`rm -rf $(SITE_DEPLOYED) && sync_path $(SITE_STATE)` in both `site-deploy` failure arms, Makefile, pinned by `make check-durable-markers` counting two flushed clears), so an unflushed clear cannot resurrect on crash and send the next rollback after the last deployment that did land and after each `make install` staging and rename, before the recipe reports the step done, and `make check-durable-markers` (Makefile, run by `make check` and as a Linux-only step in .github/workflows/ci.yml) refuses a recipe that drops one, so a crash cannot lose the new marker entry and leave the previous record beside a deploy or rollback the run already reported. The sweep edge of the same flush rule: `core.SweepStaleTemps` (internal/core/fs.go) keeps a future-stamped staging file instead of unlinking it as aged (`4fc0178`) -- a forward clock step between a peer's `CreateTemp` and the sweep made an in-flight file look old at once, and unlinking it deleted the peer's work before its rename; the leftover waits for a later sweep; the lockfile put-back joins the same rule since `198feec` -- `putBack` (internal/lockfile/unlink.go) flushes the directory after linking the claimed file back to its name through `core.SyncDir(filepath.Dir(path))` and returns that flush error to the caller, so a crash cannot lose the restored name and leave the fresh lock it displaced holding no file beside an absent lock (M52; pinned by the lockfile claim gate in internal/repogate/lockfile_claim_gate_test.go) |
| M60: A panic in a background loop is recovered and audited rather than crashing bare. `core.TickWith` recovers in its goroutine, writes the folded value and stack through the default `slog` logger, and still closes `done` so a waiter is not parked forever (`e95ca50`; internal/core/tick.go). The agent watcher does the same on its own loop — `Watcher.Run` recovers, audits through the host-installed agentusage logger, and lets the loop end so the tracker's `done` closes (`agentusage/watcher.go`) — because in `agentwatch` every tracker runs `Run` on its own goroutine, so one bad transcript previously took the whole process down with only a runtime trace under the alt screen. Both re-panic `http.ErrAbortHandler`, the `net/http` sentinel a handler panics with to abort a connection silently, so the recovery does not swallow that contract for any handler-driven pass. The value is folded the way M46 folds the ingest panic (home fold, `core.Snippet`); the stack is the raw `debug.Stack()` text, bounded only by the handler's own record handling, not by `logcfg.Field`. since `47e7fd5` the per-engine poll panic is recovered where it happens (`emit` in internal/collector/collector.go, audited as `engine poll panic` with engine, addr, error and stack and the provider reported down, so the frame still ships for the other engines, and `slog.SetDefault(logcfg.Logger())` in cmd/toktop/main.go routes a `TickWith` panic recovered through `slog.Default` to the audit handler instead of a fresh stderr line under the alt screen); `TickWith` substitutes the wall pacer for a nil pacer and one second for a non-positive interval (`ea7e169`, internal/core/tick.go), and `forward.AcceptBackoff` substitutes its base gap for an empty jitter span, so a zero-value owner cannot panic inside the recovered goroutine before `warm` runs; a probe wave's panic audit is joined (`sync.WaitGroup` in `probeWave`, internal/collector/probe.go) before the wave signals done (`05a82de`), so the record of a panicking wave cannot race a reader past it; since `ff6dae6` four more own-goroutine loops recover the same way -- the agentwatch `Watcher.Run` audits `toktop: agent watcher panic` and returns the panic as its error (internal/agentwatch/agentwatch.go), the demo `Source.Run` recovers into its error return so main audits it as a feed failure (internal/demo/demo.go), the remote vitals `poll` audits `toktop: remote vitals poll panic`, parses off-lock into a fresh value and swaps under the lock only on success so a panicking parse cannot deadlock the recover or clear the failure latch it follows, and `Run` warns `remote vitals polling ended` if the loop ends without error (internal/remote/stats.go), and the hot-reload `Watch` audits `toktop: hot reload watcher panic` and ends the loop so the dashboard keeps running the old image (internal/selfreload/selfreload.go) -- each re-panicking `http.ErrAbortHandler`, with `openSession` (internal/remote/session.go) refusing a nil connection as `net.ErrClosed` so the poll's goroutine has no nil dereference left to recover from | a hostile transcript or a wedged pass turning one background goroutine's panic into a whole-process crash with no audit line naming the loop that died (B7/B5 denial of service, response readiness); a waiter parked forever on a `done` the dead loop never closes | internal/core/tick.go, `TickWith`, `Tick`; internal/remote/forward.go, `AcceptBackoff`; internal/collector/probe.go, `probeWave`; agentusage/watcher.go, `Watcher.Run`; tests internal/core/tick_test.go, agentusage/watch_test.go A nil pacer, a nil collector clock, and a non-positive tick or jitter span fall back to the wall clock / one second instead of panicking inside the recovered goroutine before warm runs (`ea7e169`; `TickWith` and `wallPacer.New` in internal/core/tick.go, `pacer()` in internal/collector/collector.go, internal/agentwatch/agentwatch.go and internal/demo/demo.go), and a probe wave's panic audit is joined before the wave signals done (`probeWG.Done` registered first so the audit write is not still in flight when `Run` returns; `05a82de`; internal/collector/probe.go); internal/collector/collector.go, `emit`; cmd/toktop/main.go, `slog.SetDefault`; internal/collector/pollpanic_test.go; internal/agentwatch/agentwatch.go, `Watcher.Run`; internal/demo/demo.go, `Source.Run`; internal/remote/stats.go, `Run`, `poll`; internal/selfreload/selfreload.go, `Watch`; internal/remote/session.go, `openSession`; tests internal/agentwatch/runpanic_test.go (`TestRunRecoversDiscoveryPanic`), internal/remote/pollpanic_test.go (`TestPollWithoutConnFailsCleanly`), internal/selfreload/watchpanic_test.go (`TestWatchRecoversOnChangePanic`) |

Documentation claims checked against code on 2026-10-02, refreshed
2026-12-11. What this pass
found is in the header; the list below is what holds as written, so the next
pass has something to re-check rather than a record of what used to be wrong.
Corrections are made in place and the wrong version is deleted, never
appended: a diary of past drift is a fourth thing to keep current, and it
reads as a claim about the code when it is not one.

- The latest pass re-checked the commits since `cb1e555` (`3033199`,
  `b84c342`) and folded in `b8c5520`, counted in the range above but left
  undescribed there: the probe scanners reading the body itself with the
  `probeStreamMax`-only drain are M8/M10 (`b84c342`), the one-drawing
  favicon and logos are M20/B9 (`3033199`), and the digest-tool preflight,
  named health-poll failures, `actions/cache` biome step and
  `dist/release-verify` sweep are M20/entry point 13 (`b8c5520`).
  SECURITY.md needed no correction (M18).
- The 2026-12-11 pass re-checked the 59 commits landed after the previous
  pass (`342c2dd`..`68a208d`): the leading-zero port fold `core.CanonicalPort`
  in `EndpointKey`/`originOf`/`effectivePort`/`httpsPort` is M1/M18/M57/M58
  (`595c03d`/`93abcb9`) with the negative GPU index refusal in M9, the probe
  `probeTemp` 0.0 is M10 (`d0796ce`) beside the 401/403 backoff floor, the
  ingest `Idempotency-Key` 128-grapheme cap is M5 and the dash-led ssh
  refusal is M32 (`a01276b`), the Windows Job Object tree kill is M33
  (`511b303`), the paused-tail drain, discovery tail drain and shared
  `EngineTransport` pool are M8 (`86b7c65`/`511b303`/`b5f8844`), the
  future-stamped lock/staging-file guards are M52/M59 (`4fc0178`), the
  poll/forward/pin/probe audit closures are M60 and response readiness
  (`47e7fd5`/`05a82de`), the seeded-origin requirement is M56/M60
  (`38c1bdf`), the wrangler lockfile pin and the Windows `make install`
  displacement are M20 (`929ed6b`/`68a208d`/`7451e5b`), and the `GH_TOKEN`
  fallback widens M18's authenticated fetch without changing its
  verification (`e3f3e5d`). SECURITY.md needed no correction: its
  no-contact, no-support-matrix, latest-release and checksums-only claims
  still hold (M18).
- The 2026-12-08 pass re-checked the nineteen commits landed after the
  previous pass (`17a88ff`..`ff210b4`): the model-listing cap `core.ModelsMax`
  1024 and the probe seed `probeSeed` 0 are M34/M10 (`16df3b6`), the kind
  badge fold and the `redactValue` attribute walk are M2/M27/M35
  (`5bad22f`), the attribution/index audit latch and the `/proc` mid-read
  error are in response readiness (`dfaa844`), the background-panic
  recoveries are M60 (`e95ca50`), the startup probe wave is M10 and the
  `schema help` filter is M56 (`b57f1cd`), `spanMillis` saturation is M9
  (`239fda1`), the NFC widening to `ProbeCmp` and the via-engine label is
  M57 (`bead5f9`), and the half-credential deploy refusal corrects the
  "either alone suffices" text in entry point 13, gap 7 and the site
  paragraph below (`107520a`; M20). SECURITY.md needed no correction: no
  commit since the last pass touched `internal/selfupdate`, and its
  no-contact, checksums-only-updater and `attest` claims still hold (M18).
- The 2026-12-08 pass re-checked the six commits landed after the
  2026-12-07 pass: the id-less dedup derivation now closes the counter-blind
  replay of gap 11 (`c0f853c`; M5 rewritten and gap 11 renamed to carry the
  collision it buys), the vendor-boundary `SatPct`/`SatMilli` clamps fold into
  M9 (`2b42e52`), the monitor latches, `traceparent` join key and lifecycle
  audit lines fold into M25 and response readiness (`c073c82`), the
  `!windows` renames correct M52 and risk 5 in place (`1df4289`), the
  home-fold error identity is M40's twin (`redactedError`, `1fbae38`), and
  SECURITY.md needed no correction (same two load-bearing claims, M18).
- The 2026-12-07 pass re-checked the claims the post-October code moved:
  `help`/`version` no longer take arbitrary trailing arguments (`rejectExtraMode`,
  cmd/toktop/help.go) and the `schema`/`snapshot`/`dashboard` words, the
  `-o` selection, the `tty_required` exit 4 and the JSON envelope are now
  entry point 2 and M56; the constants in the header still hold as written
  (`maxAssetBytes` 256 MiB is a `var` in internal/selfupdate/release.go, the
  rest unchanged), and `make check-wrangler-doc` still holds because both
  mentions of the `bun run wrangler deploy` path above name the command the
  recipes run. SECURITY.md
  needed no correction: it claims no exit code, no subcommand list and no
  output shape, and its two load-bearing claims (latest-release fetch,
  checksums-only verification with the unread attestation beside it) are
  re-verified under M18 and the single-points paragraph below.

- The loopback `Host` guard holds as written (M45). `loopbackHostGuard`
  is nil for a wildcard or routable listener, since a `*net.TCPAddr` with a
  nil IP is not `IsLoopback` and that bind is already the state the startup
  warning names; the check runs in `wrap` ahead of both the 404 and the 405,
  so a refused request learns nothing about the route table; and the accepted
  name forms are the loopback address, `localhost`, and any `.localhost`
  suffix, folded ASCII over NFC. Pinned by
  `TestIngestRejectsReboundHost`, `TestIngestAcceptsLoopbackHostNames`,
  `TestIngestSkipsHostGuardOffLoopback`, and the ingest fuzz target.
- The recovered panic value and its stack are folded (M46). Both audit
  payloads on the `recover` branch of `wrap` pass through `foldSenderHome`
  (M49), the message additionally through `core.Snippet`, which
  is the only place in this package that quotes text the process did not
  author onto the line an operator pastes into an issue.
- The audit stream no longer carries the ssh account. The asset section, M35
  and the response-readiness list were written against `user@host` on the
  `target` attribute; `Target.LogHost` (internal/remote/target.go) is
  what every one of those call sites writes now, and `Target.RedactUser`
  (target.go) takes the account out of the error text beside it, so
  M40 holds and the engine `addr` line is the only operator-named
  destination left in the stream.
- The definitions file is bounded and its diagnostics folded (M41): a
  missing file is still nil, a malformed, colliding or oversize one is
  still `ErrInvalidDefinitions` and still exits 2 with the file named
  (cmd/toktop/main.go, the folded `loadAgentDefs` line), and the message now reads `~` where the
  path used to read the account.
- M42's ordering is in the Makefile at this commit: `.NOTPARALLEL: release`,
  `checksums: sbom buildinfo` and `buildinfo: test-dist` over
  `test-dist: dist-clean`, with
  `release-verify` unchanged as the outer check. The licenses asset now
  carries every license file a linked module ships (`LICENSE_FILES`,
  `make licenses`, `e42a7b0`), and the `require-encoders` gate pins which
  encoder must decode for each image path (`magick` for P6, `avifenc` for
  AVIF); both are Makefile-only and move no ranking.
- This pass also re-checked, with no correction needed beyond the rows
  above: sensor reads to EOF rather than one short read
  (`readMilliCBuf`, internal/sysmon/sysmon_linux.go, `fa6be59`; a hwmon
  file answering short would otherwise drop a temperature the sweep
  already had); simulated stamps rendered in the timeline zone
  (`50cc162`); the site Worker's conditional revalidation and 410
  handling, already in site/worker.js and now declared in
  docs/openapi-site.yaml (`48c287c`; `If-None-Match` weak comparison,
  `410` for a retired capture, 405 via `notAllowedMessage` /
  `ALLOWED_METHODS`); the site spec's `info.version` was `0.28.0` at that pass and is `0.29.0` since v0.29.0 (`4eab478`)
  (`b38e717`), pinned against the CHANGELOG release by
  `internal/repogate/openapi_test.go` so a generated client can tell a
  stale copy from a current one (M54); and the demo microcopy commit
  (`650add6`), which
  moved no surface. SECURITY.md needed no correction this pass.
- Line citations rot without any behavior changing underneath them, which
  is the case the symbol rule below exists for. `site/worker.js`, the
  `Makefile` and `internal/ingest/` were already on it: three commits
  touched the last of them in one day and every line citation this file
  held for it moved, so its references name `ingestEndpoints`, `newServer`,
  `loopbackHostGuard`, `eventSlots`, `maxInFlightEvents`, `stallReason`,
  `handleHealth`, `progressBody`, `setSecurityHeaders`, `maxHeaderBytes`,
  `logRequest` and `nowMu` rather than a line.
- The B1 denial-of-service threat and gap 5 are written against the
  process-wide cap (`maxInFlightEvents` 64, M30): a flood of stalled local
  POSTs is refused at the 65th, not merely bounded at the 1-minute reap. The
  residual is the absence of a sender identity on a slot, not the absence of
  a cap. Gap 10 is written against what `currentUser` validation cannot see
  (any well-formed name is still accepted, and `HOME` is not validated at
  all), with M32 recording the control.
- M31-M42 all exist in the code: the empty `--ssh-key` refusal, the
  `currentUser` validation, the repeated-target and per-port forward dedup
  with the vendor-CLI output cap, the `eval_duration` range refusal folded
  into M10, the shared engine model-name bound, the log handler redaction,
  the authenticated release guard, the release-source gate, the single-watcher
  rule, the lock on the injected clock and error sink, the account-name drop
  at every ssh audit site, the capped and folded definitions read, and the
  serialized release prerequisites; the id-less derivation onto both recorders,
  the latch-and-recovery lines for walk, baseline and listing outages, the
  `traceparent` join key, the vendor-boundary clamps, and the home-fold error
  identity (`redactedError`/`peerHomeError`, internal/remote/session.go, M40).
  None changes the ranking in the summary.
- The cross-process lock holds as written (M52, B8). `With` creates
  with `O_CREATE|O_EXCL` at 0600 and holds the section around the whole
  read-modify-write; a create that fails other than `EEXIST` fails the work
  closed (`ed86ab38`, `TestWithFailsWhenTheLockCannotBeCreated`) — the former
  unlocked fallback is gone. `newToken` plus the rename-claim
  (`removeIfStillLockedTo`/`removeIfStale` in internal/lockfile/unlink.go,
  `21c3759`) make the release and the break conditional on the claimed file
  still carrying that acquisition's token or the judged mtime, so neither
  can unlink a peer's fresh lock rebound into the name between judge and
  remove; the same-process limit the file lock alone cannot close is met since
  `7e7d1c3` by the per-path process-local mutex in `With` (`acquireInProcess`
  over `inProcessLocks`, internal/lockfile/lockfile.go) taken before the file lock, so a waiter in this
  process cannot read a live peer goroutine's lock -- which also names this pid --
  as breakable debris; the break itself requires age past `Stale`
  through `core.Age` (floors a negative age at zero, so a backward step
  cannot break a live lock) **and** a dead named pid (`holderAlive`/
  `pidAlive`, `f17f9837`, so a forward step cannot either), and is retried
  only once the unlink and its flush both succeed (`breakErr`). `lockStore`
  pre-creates the store's directory at 0700 so a first connect cannot reach
  the `ENOENT` case. Both call sites verified: `lockStore` passes
  `lockfile.Raw` and `lockInstall` passes `core.RedactHome`, which is the
  redaction asymmetry the response-readiness note names. The waits and
  stale ages are `storeLockWait`/`installLockWait` 5s and
  `storeLockStale`/`installLockStale` 1 minute at this commit. This boundary
  was absent from the model entirely before this pass, and it gates the two
  files everything else in B8 protects. One thing this section held about
  `lockInstall` needed correcting: it described the install as a rename
  guarded by the lock, and 2c4ec1ad is what made that whole. `applyTo` also
  runs the pre-download recovery under `lockInstall` now, so the section
  covers the read of the installed path, not only the write to it.
- Fixed system tools run by absolute path, so the `PATH` half of risk 5 is
  narrowed to the vendor CLIs: `/bin/ps` (internal/procs/procs_darwin.go),
  `/usr/sbin/system_profiler` and `/usr/sbin/ioreg`
  (internal/gpu/gpu_darwin.go), `/bin/ps` + `/usr/sbin/lsof`
  (agentusage/exec_darwin.go), and the Windows shell resolved through
  `exec.LookPath` + `filepath.Abs` with `exec.ErrDot` refused
  (internal/procs/procs_windows.go, `windowsShell`), and since `3ac42bb`
  the vendor CLIs themselves refuse a cwd hit (`exec.ErrDot`) and are
  absolutized before caching (`lookup` in internal/gpu/run.go, pinned by
  `TestLookupRefusesCwdHitAndAbsolutizes`); the probe drains are
  time-bounded (`DrainAndCloseCtx`, `drainDeadline` 1s, internal/bearer/
  body.go) and every HTTP discard path drains (`bearer.DrainAndClose` in
  probe/provider/discovery/selfupdate, `da1c248`), since `b804133` bounded
  in time on every path (`drain` closes at `drainDeadline` rather than
  copying synchronously until the client timeout), and the shape memo capped (`shapeMemoMax` 64,
  internal/probe/openai.go), and the loopback rulings (`localhost.`,
  `.localhost`, ASCII-over-NFC) agree across `loopbackHostGuard`,
  `endpoints.localHost` and `loopbackPort`. None changes the ranking.
- Site deployment state lives outside `dist/` (`.toktop-site/`, Makefile
  `SITE_STATE`), so a `dist/` sweep cannot delete the deploy lock or the
  `site.deployed` record mid-deploy, and the credential preflight in
  `SITE_GUARD` proceeds only on a complete credential: both
  `CLOUDFLARE_API_TOKEN` and `CLOUDFLARE_ACCOUNT_ID`, or neither with a
  wrangler OAuth store — a token with no account, an account with neither
  token nor store, and neither variable with no store all refuse before
  the lock (`107520a`, pinned by `make check-site-tools`).
  Python tool installs are hash-gated (`--require-hashes --no-deps`).
- The dial-sweep fallback is bounded the way the `/proc/net/tcp` parser
  already was, so the gap this file carried for it is closed. The sweep
  (`probeListeningE`, internal/remote/discover.go) filters every local
  candidate through `usablePort` — the helper `parseNetTCP` calls too, so
  both paths collapse onto the one 1..65535 bound — and dials over SSH
  direct-tcpip with no peer shell, so a remote answering `99999999` cannot
  plant a forward set no local dial could use; the impact that gap named
  was a poisoned tunnel set and failed probes, never execution. The
  earlier shell-probe fallback (`probeScript`/`parseProbeOutput`, `nc`/
  `ruby` arms) is gone: it needed bash's `/dev/tcp` or an `nc` on the peer
  and reported no listening ports on a host with engines running.
- `/health` still answers 503 with the unbound-binding line, and
  `make site-deploy` still polls it with `curl -sS` inside `wait_for_site`
  (Makefile, `wait_for_site`; `-w` status compare, `b8c5520`), so the gate holds. The new `/favicon.ico`
  route is answered from bytes embedded in the Worker (`FAVICON_PATH`,
  `FAVICON_BYTES` and `ICON_ETAG`, site/worker.js) and
  reaches neither `env.ASSETS` nor a compressed body, so it adds no new
  forward to the asset store, and it carries the same `SECURITY_HEADERS` set
  as every other answer (`nosniff` and the CSP among them). Its bytes are a
  compile-time constant in the Worker, so a caller controls the path and
  nothing else about that route.
- The served page stopped being scriptless in commit 11c9820b. What this
  section held about it was re-read against site/worker.js rather than
  carried: `script-src` is now present in `SECURITY_HEADERS` where the policy
  was recorded as refusing every script, and the one inline script it admits
  is named below as a threat (B9) and a control (M54) so no reader is left
  trusting the older text. The static page and the deployment surface bullets
  above were re-read with it.
- `make site-deploy` gained a `check-wrangler-doc` prerequisite (Makefile,
  718, the check at 707-716). It fails the deploy when the `WRANGLER` pin in
  CONTRIBUTING.md and the one this document names have drifted apart, so
  gap 7's unpinned deploy tool cannot be fixed in one place and left stale in
  the other.
- The two surfaces added since the previous pass are documented in README
  as the code behaves, and neither adds a boundary. `toktop completion`
  writes a script built from the live `FlagSet` (`topFlags` reads it rather
  than a written-out list) and nothing else: the shell word is matched
  against `completionShells` and an unknown one is a usage error, so the
  only operator-installed artifact is a redirect of a string this repository
  authored, into a path the operator chose. README states both the stdout
  redirect and the "nothing else goes there" property (README.md, the Shell
  completion section), which is what makes the redirect safe to show. The
  live `--plain` report is described as staying live and keeping every key
  (README.md, the Non-visual output bullet), and `runTUI` drops
  `tea.WithAltScreen` for it, so the linear report scrolls in the normal
  buffer rather than repainting in place; the TTY guard still reads `--once`
  alone, so a piped `--plain` run is refused rather than writing report text
  into a capture.
- M47's two callers are the only paths that print an untrusted name:
  `reportedNames(unknown)` in `warnUnknownEnv` and in `warnUnknownUsageKeys`
  (both in cmd/toktop/validate.go), and `reportedField` is reached from
  `reportedNames` alone, plus the near-miss line `warnMisspelledEnv` writes
  for a misspelled variable outside the `TOKTOP_*` prefix, which is a name out
  of the environment and goes through `reportedField` on its own. The cap is
  64 grapheme clusters and the test pins both the folding and the cut
  (cmd/toktop/reported_field_test.go). The known-key list beside the unknown
  one is `agentusage.UsageKeyNames()`, which is the build's own vocabulary
  rather than file text, so it is printed without the fold.

Other claims checked against code on this pass, all of which hold as written:

- `/health` answers 503 with
  `degraded: no asset binding; the dashboard captures are not served` when
  `env.ASSETS` is unbound, and `make site-deploy` polls it with `curl -sS`
  (Makefile, `wait_for_site`; HTTP 200 plus body `ok` required, `b8c5520`), so a deploy that shipped without its assets fails the
  gate instead of waiting out a green probe. The poll is still only a
  presence-and-binding check: an older live version with its bindings answers
  `ok` for an upload that never took effect.
- Every answer carries `server-timing: edge;dur=<ms>`. It names the worker,
  not an origin, so it adds no disclosure.
- `failRequest` (`requestFields` for the shared field set, `stackLine` for the
  folded stack) adds `error: String(err?.message ?? err)` and the
  folded `stack` to the unhandled-500 line, so a thrown message from the asset
  store or the runtime reaches Workers Logs alongside the caller-controlled
  `cf-ray`, and the deploy that threw can be named from the frames. The
  caller-controlled set is unchanged in kind: JSON-encoded, so still
  caller-chosen strings in a log stream, not injection.
- The bearer call sites re-verified: `Set` at :51, `Allow` at :68,
  `Apply` at :81, `admits` at :125, and `CheckRedirect` at :108
  (internal/bearer/bearer.go); the three `Apply` call sites are the ones in
  provider/discover.go, provider.go, and probe.go.
  `Apply` sets the header only when the request's origin is in the allow map,
  and the only writer to that map is `bearer.Allow` at cmd/toktop/attach.go,
  37, reached solely from `--add` URLs.
- Every engine JSON body is now decoded under a cap, discovery included:
  `decodeScanJSON` (internal/provider/discover.go) passes
  `io.LimitReader(resp.Body, jsonBodyMax)` to `json.NewDecoder`, the same
  bound the poll path applies (the `getJSON` LimitReader,
  internal/provider/provider.go). The
  identification decoders are no longer the one uncapped reader in the
  package (M8).
- M5's unknown-kind rule holds: internal/ingest/event.go, 63-70 keeps a
  nonempty unknown kind (lowercased, sanitized, folded to one line, 24-rune
  cap) and only an empty or sanitize-to-empty kind becomes `turn`.
- M13's ssh algorithm claim was re-checked against
  golang.org/x/crypto v0.61.0 `ssh/common.go` (`supportedHostKeyAlgos`,
  with the ML-DSA append in its `init`) and upheld as amended:
  `ssh.SupportedAlgorithms()` carries RSA-SHA2, ECDSA, Ed25519 and, since
  v0.58.0 (still the shipped ML-DSA set at v0.61.0), ML-DSA (44/65/87, `ssh-mldsa-*`) host keys, still no `ssh-rsa`
  (SHA-1) and no DSA. The ML-DSA addition is a widening of first-contact
  negotiation only; a pinned key change still refuses (M12).
- M29 names three `os.OpenRoot` sites, not two: `walkTranscripts`
  (agentusage/candidates.go) is a third, re-run every second over each
  transcript root.
- M20's supply-chain list holds, including that CI runs
  `permissions: contents: read` while the release workflow holds
  `contents: write` for its whole job and not for the publish step alone,
  because Actions takes permissions on the workflow or the job and has no
  step-level scope (.github/workflows/ci.yml, the workflow-level `permissions`
  block; .github/workflows/release.yml, the `release` job's `permissions`
  block). The workflow itself sets
  none, so a job added beside the publishing one starts from the read-only
  default rather than inheriting the token it needs.
  That job-wide scope is what a workflow or runner
  compromise would use against the update channel of summary risk 3. The three
  CI drift gates (`make check-ci-platforms`, `make check-ci-tags`,
  `make check-ci-env`, each run by the step named for it in
  .github/workflows/ci.yml) are what keeps a
  shipped platform, a vetted one and a pinned build environment the same set.
- The agent-store asset names dsh, crush, and opencode, and the default
  `--agents` path also tails claude, codex, qwen, copilot, kimi, gemini, grok,
  agy, clanker, and the built-in pi, prime-agent, and feynman definitions
  (the `claude`, `codex`, `qwen`, `copilot`, `gemini`, `grok`, `agy`, `clanker` and `dsh` entries of the built-in map in agentusage/registry.go).
- The ingest route registers GET and HEAD on `/healthz`
  (internal/ingest/endpoints.go, the `ingestEndpoints` table and the 405 `Allow`
  header written by the shared method guard); the `help` and `version` subcommands refuse extra
  trailing arguments with `rejectExtraMode` (cmd/toktop/help.go, `runHelpMode`
  and `runVersionMode`), and the `schema`, `snapshot` and `dashboard` words
  are taken on the same switch in `runMain` (cmd/toktop/main.go, `runSchema`
  in cmd/toktop/schema.go).
- `XDG_CONFIG_HOME` is honored only when absolute. A
  relative `XDG_CONFIG_HOME` would write the known_hosts store under the
  working directory, where a later run from another directory would not find
  the pins and would re-TOFU. It is named as ignored at startup. A relative
  `XDG_DATA_HOME` is resolved per agent working directory to match OpenCode
  and is named at startup (agentusage/opencode_sqlite.go).
- README states a malformed `agents.json` "is reported at startup rather than
  silently shrinking the watch" (README.md, the `agents.json` paragraph), which
  matches the loader
  exiting 2 (cmd/toktop/main.go, the `ErrInvalidDefinitions` startup).
  README "Zero vendor libraries",
  "Engines: how discovery works", the SSH auth chain, the loopback relay
  listeners, the Origin-header 403, the stream-resume semantics, and the
  ingest POST audit log all match the code paths cited above.
- README documents the origin-scoped bearer correctly: "--bearer TOKEN ...
  sent to --add endpoints only", and the environment table lists
  `GITHUB_TOKEN` for `toktop update`. The token rides probes as well as
  identification and polls, but only to `--add` origins.
- SECURITY.md states there is no dedicated disclosure contact and no
  supported-version matrix, and that `toktop update` fetches the latest
  release. That matches internal/selfupdate: `Check` always hits
  `/releases/latest`, the named repo defaults to `maci0/toktop`
  (`DefaultRepo`, release.go), and `NewerThan` is exact-tag inequality, so there is
  no channel of old majors to support. It invents no reporting SLA, and its
  link to this file resolves.

Single points of failure: the render-time sanitizer (core/sanitize.go) is the
only control standing between all untrusted text and the terminal, and it now
has to be called from three renderers (frame, text report, JSON report), so a
fourth output path that forgets it is the concrete way this file goes stale
rather than a hypothetical. The text report is the one that moved: with
`--plain` live it renders through the same `PlainTextFrame` on every poll
with the alt screen off, so the same call now feeds a long-lived terminal
stream rather than one report an operator reads once, and a future `--plain`
variant that composes its own view rather than calling `PlainTextFrame`
would split that one path in two without changing a row count anywhere.
`reportedField` (M47) is the only control on untrusted names printed to
stderr at startup, and `loopbackHostGuard` (M45) is the only one on the
rebinding sender class, which `Origin` refusal structurally cannot see. The
TOFU callback is the only ssh
authentication-of-host control. The release checksums.txt is the only
integrity anchor the automatic update channel itself checks, and the
transparency-log attestation the `attest` job publishes sits beside it
without anything in the tree reading it. Each carries several
high-impact threats alone.

## Abuse cases (documented, not demonstrated)

1. **Dashboard poisoning.** A hostile local process (or LAN peer after an
   `--ingest 0.0.0.0` start) POSTs NDJSON naming agent "claude" with huge
   token rates and a plausible note; a browser cannot do this on the default
   bind (M21 refuses the `Origin` it must send cross-origin, M45 refuses the
   attacker's own name in the `Host` a rebinding fetch still carries) but any
   script or agent on the host can, without authenticating, by addressing the
   endpoint under its loopback `Host` and sending no `Origin` at all. Enabling path:
   ingest handlePost -> collector.RecordAgent (collector.go) -> UI
   agents feed. The operator's view of "which agent is burning tokens" is now
   attacker-chosen; nothing distinguishes forged rows from agentwatch-sourced
   ones.
2. **Bearer token capture via operator-named endpoint**: whatever
   listens on an origin the operator `--add`ed receives
   `Authorization: Bearer <token>` on identification, poll, and probe
   requests (bearer.go; cmd/toktop/attach.go, 37). A typo'd or stale `--add`
   URL pointing at attacker-controlled space discloses the gateway key.
   Scanned ports and ssh-forwarded engines never receive the header (M1).
3. **First-connect MITM.** An attacker positioned between operator and target
   before the first ssh connect is pinned as the genuine host; subsequent
   sessions expose vitals polling and port forwarding to them. Enabling path:
   knownhosts.go stores first-presented key without out-of-band
   verification.
4. **Malicious-repo install.** `toktop update --repo attacker/toktop` fetches
   that repo's latest release, whose checksums.txt vouches for the attacker's
   binary; after install, Unix hot-reload executes it (update.go,
   release.go, exec_notwindows.go). Operator-invoked, but the only
   gate between a valid owner/name and code execution is the repo's own word.
   Path traversal, query strings, and off-GitHub asset URLs no longer reach
   Check (ValidateRepo + trustedAssetURL).
5. **Local client of an ssh relay.** While `toktop ssh://user@host` is
   running, a local process connects to `127.0.0.1:<ephemeral>` (the port
   Forward bound) and talks to the remote engine as localhost. Enabling path:
   client.go. The remote engine's own lack of auth is inherited.
   Scanning loopback for newly bound ports finds the listener; it is not
   secret, only ephemeral.
6. **agents.json file-read redirect.** A same-user writer points
   `~/.gauntlet/agents.json` (or `$GAUNTLET_HOME/agents.json`) at any
   readable JSONL; `--agents` tails it every second. Enabling path:
   definitions.go, main.go. Crush needs no such file: a
   watched cwd whose parents contain `.crush/crush.db` is queried
   automatically in sqlite builds (crush_sqlite.go). A symlink out of
   that project is refused (M29); a same-user writer who can place a regular
   file still wins.
7. **Client-side-trust inversion (noted for completeness):** the ingest feed
   trusts the sender entirely; there is no server-side notion of an authorized
   harness. Anything claiming to be an agent is rendered as one.
8. **Lock-file squatting on the host-key store.** A process running as the
   same user creates `known_hosts.lock` beside the store and holds it. Every
   toktop on the machine then waits `storeLockWait` 5s and gives up on its
   first connect to any host, so the operator's dashboard shows a connect that
   fails with no reason to attribute it, for as long as the file is younger
   than `storeLockStale` 1 minute. Enabling path: `lockStore` (internal/remote/knownhosts.go)
   -> `lockfile.With` (internal/lockfile/lockfile.go), the `os.IsExist` wait
   and the `storeLockWait` give-up; the planted file's contents are never
   parsed, so the squatter needs no token. The same file beside the binary
   stalls a concurrent `toktop update` through `lockInstall`. The break is
   what bounds it, and the break is the whole reason the squat is a delay
   rather than a permanent lockout; nothing is audited, so a repeat is
   indistinguishable from a flaky filesystem after the fact (B8).

## Gaps needing sec-review attention (ranked)

Recorded as threats with locations; fixes do not happen in this document:

1. **No origin authentication on ingest** (risk 1, Medium): post.go, middleware.go.
   The routable-bind case is at least announced now (main.go) and the
   browser sender classes are refused rather than trusted: the cross-origin
   one by M21's 403 on `Origin`, and the rebinding one by M45's `Host` guard,
   which is the one M21 structurally cannot see. Every non-browser local
   process still forges rows unchallenged, and a hostile script can simply
   omit `Origin` and address the endpoint by its loopback `Host`, which is
   the accepted form.
2. **TOFU first-contact acceptance** (risk 2, Medium): inherent design
   tradeoff, documented in README; candidate improvements (verification
   prompt, SSHFP/known_hosts import) belong to sec-review.
3. **Unsigned release artifacts** (risk 3, Medium-Low): checksums.txt is
   self-published within the same release, so a compromise of the release
   pipeline would rewrite it along with the binaries. The `attest` job
   publishes an SLSA provenance entry per file into the transparency log,
   which gives a downloader an anchor outside the release pipeline; nothing
   here verifies that entry for them, and `internal/selfupdate` does not read
   it at all
   (.github/workflows/release.yml, internal/selfupdate). Repo path
   traversal and off-GitHub asset URLs are closed (M18); the remaining gap
   is the repo as trust anchor.
4. **Unauthenticated ssh loopback relays** (risk 4, Medium-Low):
   client.go. Binding 127.0.0.1 limits the peer set to the host, not
   to the toktop process. Restricting the listener (unix socket with
   mode 0600, or in-process HTTP instead of a TCP port) belongs to
   sec-review.
5. **Ingest slots are a count, not a per-peer quota** (Low): the endpoint
   refuses more than `maxInFlightEvents` 64 concurrent POST
   bodies and advertises `Retry-After` (M30, post.go, `maxInFlightEvents` and `eventSlots`),
   so a flood is refused rather than absorbed. What the cap does not carry is
   a sender identity: one local process can hold every slot, and the 65th honest sender
   is refused alongside it. Per-peer attribution needs a peer notion this
   endpoint does not have (it redacts non-loopback addresses to `"remote"` on
   the audit line, M27, so even the log could not separate them). Gap 1's
   exposure question still governs whether this matters.
6. **Hot-reload and PATH-based tool execution** (risk 5, Low): acceptable for
   a same-user dev tool; revisit if toktop ever runs privileged. Unix-only
   for the re-exec half. Narrowed 2026-12-07: the fixed system tools no
   longer resolve through `PATH` at all - `ps` is `/bin/ps`
   (internal/procs/procs_darwin.go, `psPath`), `system_profiler` and `ioreg`
   are `/usr/sbin/...` (internal/gpu/gpu_darwin.go, `systemProfiler`/
   `ioregPath`), agentusage's Darwin probes are `/bin/ps` and `/usr/sbin/lsof`
   (agentusage/exec_darwin.go, `psPathDarwin`/`lsofPathDarwin`), and the
   Windows PowerShell is resolved through `exec.LookPath` +
   `filepath.Abs` with an `exec.ErrDot` (current-directory) match refused,
   and a miss is retried on the next throttled sweep rather than cached
   (`fa47370`; internal/procs/procs_windows.go, `windowsShell`), so a binary planted
   in `$PWD` or early on `PATH` is not run for those tools (`ed86ab38`). What remains on `PATH` is the vendor CLI set itself
   (`nvidia-smi`, `rocm-smi`, `xpu-smi` via `lookPath` in internal/gpu/run.go),
   whose stdout is capped (M33) but whose identity is whatever the
   operator's `PATH` offers -- narrowed by `3ac42bb`: `lookup` refuses a
   cwd hit (`exec.ErrDot` returned with the relative path, pinned by
   `TestLookupRefusesCwdHitAndAbsolutizes`) and absolutizes any other hit
   with `filepath.Abs` before caching it, so a vendor-named plant in the
   launch directory is a miss rather than a cached relative path exec
   would re-resolve at poll time. A binary planted early on `PATH` itself
   is still whatever the operator's `PATH` offers, acceptable for the
   same reason.
7. **Site deploy runs from a developer shell** (Low): `make site-deploy`
   runs wrangler from the lockfile-pinned local bin and uses ambient
   Cloudflare credentials (Makefile, the `site-deploy` target; `site/package.json`
   pins `wrangler` 4.126.0 and `bun install --frozen-lockfile` installs the
   tree `site/bun.lock` records, `929ed6b`/`68a208d`). The credential's blast radius
   is a Cloudflare account; the tool tree is pinned now, so a registry compromise
   reaches the site only if the pinned version itself is the compromise, while a
   hijacked developer machine still reaches the published site. The `SITE_GUARD` preflight refuses the deploy when neither
   `CLOUDFLARE_API_TOKEN` nor `CLOUDFLARE_ACCOUNT_ID` is set and no wrangler
   OAuth store exists, and since `107520a` also when exactly one half of
   the pair is set (a token with no account id; an account id with no token
   and no OAuth store) — Makefile, `SITE_GUARD`, the three refusals pinned
   by `make check-site-tools`. The credential's scope itself is still not
   checked here; only its completeness is.
   The `/health` poll and `site-rollback` are the only recovery
   controls: the poll proves the site answers with its asset binding, not
   that this tree is what answers, and `.toktop-site/site.lock` (under
   `.toktop-site/`, outside `dist/`, so no build sweep can take the lock or
   the deploy record mid-run - Makefile, `SITE_STATE`) serializes the two
   make targets against each other but not against a deploy run outside
   them. A rollback run
   twice is the one repeat that does damage here, which is why it needs
   `.toktop-site/site.deployed`: since `8839d9b` a failed rollback is
   retryable, because the recipe moves the record aside to
   `.toktop-site/site.rolled-back` (`SITE_ROLLED_BACK`) before calling
   wrangler and puts it back when the rollback itself fails, so the retry
   undoes the deploy rather than undoing the undo; a successful rollback
   leaves the rolled-back record, and a second run then reports the
   rollback this tree already did and exits 0 (Makefile, `site-rollback`;
   `check-site-rollback-states`).
8. **A watched transcript's own `cwd` decides session ownership** (Low): `owns` reads a working directory out of the session JSON
    and compares it to the watched directory
    (`owns` and `sameDir` in agentusage/transcript.go, the header read on the
    adapter side). A writer of a watched store can therefore claim a
    session belonging to another project, or disown its own, moving token
    counts between directory rows. It is an attribution-integrity issue
    within the operator's own stores, not a boundary crossing, and the
    `ownerScanLines` cap means the scan is bounded. Belongs to sec-review if
    the attribution is meant to be authoritative.
9. **A hostile environment chooses the ssh login account and the
    home path roots** (Low): `currentUser` validates
    `USER` and `USERNAME` before use, so a value that could not be a login
    name is skipped rather than passed to the transport (M32,
    internal/remote/client.go, `currentUser`). What remains is the part validation
    cannot see: any well-formed name is accepted, so a hostile environment
    can still authenticate as a different account on the target, with
    whatever the offered key unlocks there. The blast radius stays bounded
    by the keys the operator already offered. `HOME` / `USERPROFILE` is
    worse and is not validated at all: it relocates `~/.ssh/config`, the
    default identity set, every built-in transcript root, the opencode
    store, and the `~` redaction at once, and a name that passes every
    check still moves all of them. Treating `USER` and `HOME` as trusted
    same-user input belongs to sec-review only if toktop is ever run with a
    less trusted environment. The display locale rides the same
    environment since `778f3d2`: `LC_NUMERIC` and `LC_COLLATE` are read
    ahead of `LC_ALL`/`LANG` (`NumericTag` and the unexported `collateTagOnce`/`displayTag` in
    internal/core/locale.go), and are now named in `--help` and the
    README table beside `LC_ALL`/`LANG` (`core.LocaleEnvVars()` lists
    the whole set): a category value still re-decimalizes numbers or
    re-orders agent names, but the operator-visible tables name which
    variable does it; a `C`/`POSIX` value pins to the root locale
    rather than failing.
10. **The JSON report hands sanitized-for-a-terminal text to an arbitrary
    consumer** (Low): `--once --json` (internal/ui/json.go) sanitizes
    every free-form field with `core.SanitizeText`, which is the right
    control for a person reading a terminal and the wrong one for a program
    reading JSON: it strips control characters, not the structure a
    consumer must not splice. A hostile engine, a hostile ssh remote, or any
    local process allowed to POST to the ingest endpoint chooses the content
    of `label`, `model`, `error`, `addr`, and `note` (M2), and the documented
    consumers are shell pipelines (`README.md`, the "Scripting" section).
    Nothing here is a
    defect in toktop's own rendering, and the fields stay inside a JSON
    string, so a reader using `jq` is fine; the exposure is a consumer that
    evals, re-renders into HTML, or rebuilds a shell command from the values
    without treating them as untrusted. Recording it so a future consumer of
    the report does not mistake sanitized-for-TTY for safe-for-markup.
11. **An id-less turn can collide with its identical twin** (Low, availability
    of the feed's accuracy, not a replay hole): a body carrying neither an
    event `id` nor an `Idempotency-Key` derives its dedup key from its own
    content (`core.DerivedAgentID`, internal/core/agentids.go — agent, model,
    kind, the three counters, span, via-engine, note, and the sender's own
    stamp hashed as `auto:` plus 16 bytes of SHA-256), settled in
    `decodeStream` (internal/ingest/stream.go) before the arrival stamp, and
    re-derived identically by both recorders (internal/collector/agents.go,
    internal/demo/demo.go), so a byte-identical resend after a lost response
    collapses and `stored` falls below `accepted`. The closing of the former
    unkeyed-replay gap (`c0f853c`) costs the collision the derivation names:
    two distinct turns with identical counts at the same sender instant — or
    with no sender stamp, where every such turn hashes alike modulo its
    fields — share a key and the second is dropped; turns are orders of
    magnitude longer than that instant's resolution, and a sender that needs
    them distinguished carries an `id` or an `Idempotency-Key`, both of which
    bypass the derivation. Retention is the ledger's (M5: 15 min horizon,
    7200-entry cap). `X-Request-Id` stays excluded on purpose
    (`clientEventKey`, internal/ingest/post.go): it is reused across distinct
    sends and minted per attempt, so it would collapse unrelated turns or
    fail to collapse retries. A sender who varies one field per resend mints
    a fresh key per send, exactly as a forged `id` always could on this
    unauthenticated endpoint (gap 1); within M5's retention caps that is feed
    inflation by an already-untrusted sender, not a counter-blind replay.
## Response readiness (notes only)

- **Audit trail:** every subsystem that reports a failure writes to stderr
  through a logger built from the one `logcfg.Logger()` function and the one
  floor, `TOKTOP_LOG_LEVEL` (internal/logcfg), so the floor moves for all of
  them at once and none of them is silent because its own endpoint is off. The
  request-per-request recorders are the six this file named before: the ingest
  server, the ssh client, the engine collector, the GPU vendor tools, the agent
  watch and the `--add` attach path. The run-level recorders sit beside them
  and were missing from that list: the ingest lifecycle and the restart in
  `main` (cmd/toktop/main.go), the startup config record (`configLog`,
  cmd/toktop/config.go), the host-vitals sources (`var audit`,
  internal/sysmon/sysmon.go), the process listing (`var audit`,
  internal/procs/procs.go), and the hot-reload watcher (`auditLog`,
  internal/selfreload/selfreload.go). Each is named below with its lines.
  The two cross-process locks are the exception and record nothing at all: a
  wait, a stale break, and a give-up are each only the connect's or the
  install's own error text (`lockfile.With`, internal/lockfile/lockfile.go),
  and neither caller audits them. So a planted `known_hosts.lock` that made
  every connect for a minute give up leaves one error the operator may have
  seen and no record that the lock was ever there (B8). Of the two,
  the store's names its path in full: `lockStore` passes `lockfile.Raw` while
  `lockInstall` passes `core.RedactHome`, so the same class of message folds
  `$HOME` out beside the binary and not beside the store.
  - the ingest server (`logcfg.Logger()` in `newServer`,
    internal/ingest/server.go): POST /v1/events, 404/405, and recovered
    handler panics, all through
    `logRequest` (internal/ingest/middleware.go), which names the request id, method, path, redacted
    peer, status, accepted and stored counts and the elapsed time on every
    line. Default info
    includes successful POSTs; warn/error suppress them, and error also
    suppresses 4xx rejections. A healthy health check is not logged
    (`handleHealth`, internal/ingest/health.go, pinned by
    `TestHealthzIsNotLogged`); a degraded one is, once per episode, at warn on
    the crossing in and info on the crossing out (`auditHealth`, health.go,
    over the `healthMu`/`healthDegraded` latch in server.go), carrying the
    same request
    id, method, path, redacted peer, status and elapsed time as every other
    ingest line plus `in_flight` and `slot_cap`, so a saturated endpoint is a
    recorded event rather than a 503 no one is watching for
    (`TestHealthzAuditsSaturationCrossings`). A probe whose answer never
    reached the prober is the one health failure that used to leave no line at
    all, and is latched the same way: `auditHealthUnwritten` (health.go, the
    `healthUnwritten` latch in server.go) writes one warn on the crossing,
    over the `healthMu` the crossing latch already holds, naming the write
    error beside the same request metadata
    (`TestHealthzRecordsAnAnswerThatWasNotDelivered`). A decode failure that
    is not one
    the decoder classified itself is recorded as a body read failure rather
    than as a malformed object (`decodeFailure` in stream.go, the second
    `body_error` branch, which leaves a `*json.SyntaxError` and a
    `*json.UnmarshalTypeError` on the decoder's own message), so a sender that
    vanished mid-body and a sender that sent the wrong bytes read differently on
    the line. Request ids can be supplied by callers
    (`incomingRequestID`, internal/ingest/middleware.go, over `maxRequestID` 64),
    so they
    provide correlation, not sender identity. A body that trips a deadline
    names which bound it broke, in the 408 body rather than a log line
    (M30, `stallReason` in post.go), so an operator can
    tell a peer that stopped sending from one whose stream outlived the
    10-minute bound without reading the source for which branch fired.
  - the ssh client (`auditLog = logcfg.NewSwapLogger(logcfg.Logger)`, internal/remote/client.go):
    connect failure and success (warn and info, the two lines in `Connect`),
    a peer that stopped answering keepalives, and a lost connection (error,
    carrying the uptime). An unanswered channel open is the fourth
    (internal/remote/session.go). Every one names the target by host
    alone, with the account folded out of the error text (M40); a forward
    failure is a fifth site (`auditForwardFailure`, internal/remote/forward.go;
    since `0d0f5ff` a port `Forward` never bound latches no warn entry,
    so the latch table is bounded by the live forward set);
    an accept that keeps failing adds `consecutive_failures` to that line, so
    one throttled line says whether the port is
    transiently refusing or is not coming back at all. The two
    auth-chain lines written here
    rather than in the client, a default ssh key that is present and will not
    load and an agent socket that refuses the connection
    (the two `authMethods` warn lines in internal/remote/auth.go), fold `$HOME` out of the key and
    socket paths and both error texts for the same reason.
  - the engine collector (`auditLog = logcfg.NewSwapLogger(logcfg.Logger)`
    with `audit()` reading the swapped logger, internal/collector/collector.go),
    one line per
    engine that crossed a boundary: `logChanges` in health.go, called with
    warn for not answering and info for answering again (the two `logChanges` calls in collector.go),
    carrying label, addr, reason and down-for, and warn for a poll that
    answered past `slowPollThreshold` (`slowPollThreshold` in health.go, half of
    provider.PollTimeout) with info when the next one answers in time
    (the two slow-latch `logChanges` calls in collector.go), carrying label, addr, duration and
    slow-for. The recovery line carries the failure that ended under
    `down_reason` rather than `reason` (`logChanges`,
    internal/collector/health.go), so `reason` returns only what is failing at
    the moment the line is read, the same split `auditProbe` makes. Both latches
    are per endpoint, so a run of them writes one line,
    and a failed poll clears the slow latch, because the outage line is the
    loudest signal and the next answer is measured fresh. Events the retained
    window turned away get their own pair of lines from `logWindowRefusals`
    (`logWindowRefusals` in agents.go), so a stored-below-accepted POST reads as a refusal rather
    than a replay.
  - the GPU vendor tools (`var audit = logcfg.Logger`, internal/gpu/run.go):
    a vendor CLI that failed to answer (`noteRunFailure`) and one that answered
    again (`noteRunOK`), carrying the tool name and the reason, so a `$PATH` tool
    that stops working is a recorded event rather than a blank panel.
  - the agent watch (`aw.SetOnError` in cmd/toktop/main.go): a condition
    the
    watcher cannot return, warn, with the error text. The dedup latch that
    keeps it to one line per distinct condition lives in the watcher
    (engines.go, `engineError`), not here. The agentusage package writes
    its own lines through the logger the host installs
    (`agentusage.SetLogger`, cmd/toktop/main.go, over
    `agentusage.SetLogger` at agentusage/candidates.go): a transcript
    walk that could not finish (`auditWalkFailure`, 125), which folds
    `$HOME` out of both the root and the error text before logging, since a
    walk failure is exactly the line an operator pastes into an issue. The
    walk failure latches per root (`walkFailures`, armed in `Snapshot` and
    cleared only by `noteWalkOK` on a completed walk, at either watcher poll
    site) and the baseline-seed failure latches the same way (`baseFailed`
    in `seedBaseline`): a store that stops answering writes one warn per
    outage rather than one per poll, and its recovery names the root and
    how long it was down (`down_for`; `c073c82`). A walk error and a stat
    error on one walked entry name different spans in the newest message
    (`walk ...` / `stat ...`, `walkTranscripts` in
    agentusage/candidates.go), taking the one incomplete signal; a vanished
    file during rotation is silent on both arms. A process-table read that
    fails reads the same way (`auditDiscoverFailure`/`noteDiscoverOK`,
    agentusage/discover.go; `c0b0cb1`): one latched warn per distinct
    error until a read succeeds again, which then names how long discovery
    was down (`down_for`), so a vanished `/proc` or a `ps` that cannot run
    no longer reads as a machine with no agents running. A loss notice
    stderr refuses again puts its count back rather than vanishing with
    the line that carried it (`restoreLoss` in `lossHandler.Handle`,
    internal/logcfg/logcfg.go; `c0b0cb1`), so the count of audit lines a
    full disk refused survives its own failed announcement. A store that opens and
    then will not decode is a third line, from
    `auditRead` (agentusage/watcher.go): the name is latched per file so the
    same file failing on every poll writes one line, a read that commits
    clears the latch, and a file that is simply gone writes none. Every
    caller of `snapshotValue` reaches it, including the tail snapshot
    (`readSnapshot`, agentusage/transcript.go), so an agent whose store is
    unreadable is distinguishable from one that is idle rather than reading
    as zero usage. A present-but-unreadable attribution file is the fourth
    line in this family and latched the same way (`dfaa844`): `auditIndexRead`
    (agentusage/rooted.go) over the `indexReadState` latch capped at
    `maxIndexReads` 256, armed by the agy history/index readers, the gemini
    `.project_root` read, the kimi `state.json` read and the kimi store
    listing, cleared by `noteIndexReadOK` on the next good read, and silent
    for a file that is simply not there yet (`fs.ErrNotExist`) — before it,
    a corrupt or permission-denied index dropped every session it named on
    every poll with nothing naming the file. Beside it, a `/proc` file that
    fails mid-read in the Linux process walk is an error rather than a
    fragment parsed as a whole identity (`procWalk.read` in
    internal/procs/procs_linux.go; `dfaa844`). The two background-loop
    panic recoveries are audit lines too (M60; `e95ca50`): `core.TickWith`
    (internal/core/tick.go) and the agent watcher's `Watcher.Run`
    (agentusage/watcher.go), each with the folded value and the stack beside
    it and `http.ErrAbortHandler` re-panicked.
  - the `--add` attach path (`attachLogSwap = logcfg.NewSwapLogger(logcfg.Logger)`,
    cmd/toktop/attach.go): a refused bearer and an unrecognized endpoint, an
    ssh target that was not attached and one that was, a remote port that
    could not be forwarded, and a remote port skipped for speaking no
    recognized engine API.
  - the run's own lifecycle (`logcfg.Logger()` calls in cmd/toktop/main.go and
    `configLog` in cmd/toktop/config.go):
    the address the ingest endpoint actually bound, which is what makes a
    `--ingest 0.0.0.0:port` start investigable at all, since a `--ingest` on
    port 0 names an ephemeral port only this run knows (`startIngest`, the
    `ingest listening` line); the same start refusing to bind, degraded rather
    than fatal when the operator did not ask for that address (the
    `ingest disabled` warn); the routable-bind warning M15 counts on, which is
    the one state change in a run that widens who can write to this machine's
    feed, written to the audit log because the stderr copy is hidden for the
    life of an alt-screen run (`ingest bound off loopback`); the executable
    that was re-exec'd into (the `binary changed, restarting` info in the
    `selfreload` callback); and the two subsystem deaths nothing else records,
    the collector stopping and the agent watch failing (`reportFailure`, which
    folds the cause for both the audit line and the UI feed; the ingest
    server's own death is not one of them, because `Serve` audits it and the
    UI gets the line alone). Four lifecycle failures that previously reached
    only the terminal the alt screen hid are audit lines now (`c073c82`): a
    hot reload never armed (`hot reload disabled` warn in `runTUI`,
    cmd/toktop/main.go, beside its stderr copy), a dashboard that could not
    run (`dashboard stopped` error, same file), a failed re-exec
    (`hot reload restart failed` in internal/selfreload/exec_notwindows.go),
    and the Windows restart refusal (`hot reload unsupported on this
    platform` in internal/selfreload/exec_windows.go). Since `47e7fd5`
    the poll, forward and pin paths carry audit lines of their own: a
    panicking provider `Poll` is recovered per engine in `emit`
    (internal/collector/collector.go, `engine poll panic`, the provider
    reported down so the other engines still ship the frame), a
    relay-cap refusal rides the same `auditForwardFailure` line as a
    dial failure (`errRelayCap`, internal/remote/forward.go), and a
    first-use TOFU pin is audited with host and fingerprint beside its
    stderr line (internal/remote/knownhosts.go, `tofu`); the default
    `slog` logger is the audit handler (`slog.SetDefault(logcfg.Logger())`,
    cmd/toktop/main.go, `47e7fd5`, M60) and a darwin `lsof` failure that is
    not the ordinary miss is audited once per distinct error
    (`lsofOrdinaryMiss`/`auditLsofFailure`, agentusage/lsof_darwin.go,
    `86b7c65`) where a missing or wedged `lsof` previously dropped every
    agent silently. The startup config
    record sits beside these
    (`configLog`, cmd/toktop/config.go, rendered from one `activeConfig`
    derivation beside the stderr prose line, with secrets named as set/unset
    rather than carried): it records the knobs a run actually applied, and in a
    `--demo` run the seed and the origin the replay is driven from, which is
    the only record a crashed demo leaves that says what would reproduce it.
  - the host-vitals sources (`auditLog = logcfg.NewSwapLogger(logcfg.Logger)`,
    internal/sysmon/sysmon.go): a source that cannot be read and the same
    source becoming readable again (`noteSourceFailure` / `noteSourceOK`),
    latched per source so a `/proc` path or a sysctl name that is gone writes
    one warn per outage rather than one per poll, carrying `source` and
    `down_for`.
  - the process listing (`auditLog = logcfg.NewSwapLogger(logcfg.Logger)`, internal/procs/procs.go):
    a listing that failed with nothing cached is distinguished from one that
    failed with a snapshot on hand, because the second case is the one that is
    invisible on screen (every provider port and process match keeps answering
    from the cache while the engine list goes quietly stale), and both are
    latched for the same reason the transcript reads are: the outage opens a
    dated latch (`listFailedAt`, internal/procs/procs.go) and the first
    listing that succeeds again writes the recovery line with `down_for`,
    so no latch in this section stays open in the log once the source
    answers (`c073c82`).
  - the hot-reload watcher (`auditLog = logcfg.NewSwapLogger(logcfg.Logger)`,
    internal/selfreload/selfreload.go, the `down` latch in `Watch`): an
    executable that cannot be stat-ed means no rebuild is ever picked up, and
    the loop keeps ticking without firing, so a dashboard that simply never
    refreshes is reported once at warn and again at info when the image is
    readable, carrying the folded `path` and the folded `error`. Both values
    went through `logcfg.Field`/`RedactedField` and M35's error fold: handed
    over raw, a `*fs.PathError` kept the absolute path in full and an
    executable path carrying a newline or an escape wrote a second line into
    the log, or a sequence the operator's terminal ran (response readiness;
    B5 tampering is the surface it reports on, and this line is the record of
    it).
  Event bodies, notes, and token counts are not audit attributes; the
  attributes that are written go through `logcfg.Field`
  (sanitize, collapse whitespace, cap) and the whole record through the
  home-folding handler (M35), so a line is postable into an issue, but there
  is no credential-redaction guarantee for arbitrary caller-supplied log
  fields (middleware.go). The subsystems outside ingest carry
  operator-named infrastructure into the same stream: engine `addr` values
  (a `--add` URL, a discovered port, `host:port` for a remote engine,
  `logChanges` in internal/collector/health.go, called from collector.go)
  and ssh `target` labels,
  written as `tgt.LogHost()`, the host alone with the account dropped
  (`Target.LogHost`, internal/remote/target.go; twelve call sites: four each
  in cmd/toktop/attach.go and internal/remote/client.go, two in
  internal/remote/stats.go, and one each in internal/remote/session.go and
  internal/remote/forward.go), with the
  account folded out of the error text beside it (`Target.RedactUser`,
  target.go). Those are destinations the operator typed or the run
  discovered, not peer addresses, so `logcfg.Remote` does not apply to them
  and M27 does not cover them; what bounds them is `logcfg.Field` plus the
  home fold, and for an ssh target the account is already gone before either
  runs (M40). An operator pasting a report therefore publishes the names of
  the hosts and gateways that run, which the frame's own
  redaction-into-`~` work (asset: diagnostic log lines) does not reach; what
  it no longer publishes is the login the account name spelled.
  The
  feed is bounded in-memory state
  (internal/collector/collector.go). After exit, only captured stderr
  remains, without enough payload data to reconstruct poisoning.
- **Reported-vulnerability-to-fix path:** undocumented. SECURITY.md exists
  and states that no dedicated disclosure contact or supported-version
  matrix is published; it invents no SLA. CONTRIBUTING.md covers CI gates
  only. Creating a reporting process is an organizational decision, not
  something this document invents.

## Maintenance rules for this file

- Every entry point, boundary, and mitigation line keeps its file reference so
  the next pass can diff claims against code mechanically.
- A reference into a file that changes often names the symbol, the branch, or
  the make target, not a line. That rule covers `Makefile`, `site/worker.js`,
  `internal/ingest/`, `internal/provider/`, `internal/probe/`,
  `internal/remote/`, `internal/selfupdate/`, `internal/ui/`,
  `internal/collector/`, `internal/lockfile/`, `internal/core/elapsed.go`,
  `cmd/toktop/validate.go`,
  `cmd/toktop/config.go`, `cmd/toktop/main.go`, `internal/agentwatch/` and the
  `agentusage/` package (`definitions.go`, `transcript.go`, `candidates.go`,
  `registry.go`, `kimi.go`) as well as the Go files it was written for: each
  carries hundreds of lines that no review touches, and a line number there
  reads as a claim about the code when it is only a claim about where the code
  was. A line number is kept only where the reference is to a single short
  declaration in a file that is not churning (an `M` row naming one constant),
  and a symbol is named alongside it there too. A symbol can stop existing
  too, which is the other half of the rule: `site/worker.js`'s `/health`
  answer stopped being a named function in the process, so that citation names
  the branch that replaced it.
- New entry point in code => add it here in the same change. Same for a new
  control: a bound, a cap, a validation, or a redaction that did not exist
  when this file was written gets its `M` row in the change that lands it,
  which is what keeps a later pass from finding it instead.
- A correction replaces the wrong line; it does not get a note about the
  correction.
- Editing the site's inline script is a threat-model change, not only a Worker
  change: `SCRIPT_HASH` in site/worker.js and the served `<script>` body are
  one value, and the change that moves one without the other is refused by
  `site/worker.test.js` rather than by anything here. The same goes for
  admitting a second script or interpolating a request value into the page;
  both change what B9 covers and get re-recorded here in the change that lands
  them.
- Fixed vulnerabilities move from "Gaps" into the mitigations table with the
  commit that closed them.
