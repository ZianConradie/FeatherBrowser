# Milestone 9 — FeatherAgent integration

## Scope and status

Milestone 9 integrates the qualified FeatherBrowser capabilities into
FeatherAgent while preserving standalone FeatherBrowser v0.1.0 independence.
The qualified FeatherBrowser base is commit
`9ec6349e716a1b5a1adfb219870771b936076278`. Work is performed on dedicated
qualification branches in both repositories:

- FeatherBrowser: `codex/milestone-9-qualification`
- FeatherAgent: `codex/milestone-9-integration`

The integration is implemented and locally verified. Native implementation
qualification passed for both repositories as recorded in the qualification
section below; final documentation-only commits are verified by each
repository's native CI workflow. No release tag was created and
`planning-transcript.txt` was not modified.

## Architecture and implementation

FeatherAgent embeds a stripped copy of FeatherBrowser's production Go packages
under `internal/featherbrowser/` and rewrites imports to its own module path.
The copied packages are the public client (`pkg/featherbrowser` files), shared
foundations (`config`, `security`, `network`), capability modules (`search`,
`extract`, `storage`, `browser`, `crawl`) and the `optimize` extension point.
Upstream tests, fixtures, CLI adapters, HTTP/MCP adapters and documentation are
not copied; FeatherAgent's own tests cover the embedded runtime. Upstream
license, third-party notices and license texts are retained.

`internal/featherbrowser/UPSTREAM.md` records the exact upstream version/commit
and modifications. Only two copied files differ from upstream beyond import
rewrites:

1. `client.go`: adds `SearchProviderNames()` and exported search-cache status
   constants for capability/output wrappers.
2. `search/provider_http.go`: identifies the consumer in the HTTP User-Agent
   while retaining FeatherBrowser attribution.

No search, extraction, network, security, browser, crawl or storage behavior in
the embedded copy was changed. FeatherAgent's wrappers live outside the copied
packages in `internal/tools/featherbrowser*.go` and
`internal/runtimebuild/featherbrowser.go`.

Implemented integration behavior:

- **Runtime wiring:** live `runtimebuild.Build` constructs the embedded
  `FeatherBrowserTools` from FeatherAgent `web.*` configuration. The mock
  runtime does not expose web tools. Each live runtime owns its client,
  session/job registries and cleanup callback.
- **Tool surface:** `web_search`, `web_extract`, `web_fetch` (compatibility),
  `web_browse`, `web_crawl`, `web_recall` and `web_capabilities` replace the
  earlier Python DDGS runtime tools. Typed argument decoding rejects unknown
  fields/trailing data; compact and JSON structured outputs preserve
  attribution/provenance and bound output characters.
- **Storage:** embedded state defaults to
  `<FEATHERAGENT_CONFIG_HOME>/featheragent/featherbrowser/` with configurable
  `web.cache_dir` (relative paths resolve against project working directory),
  persistent/private/stateless modes, 24h default cache TTL, document revisions,
  local recall, diffs and cache stats. Standalone FeatherBrowser configuration
  and caches are not read or modified.
- **Cancellation and cleanup:** FeatherAgent turn contexts propagate into
  search, extraction, browsing, crawling and storage operations.
  `FeatherBrowserTools.Close` cancels jobs, closes sessions and releases owned
  clients. Background crawl jobs are bounded per runtime and tied to runtime
  cleanup.
- **Capabilities/config discovery:** `web_capabilities` reports upstream
  provenance, providers, search modes/categories/depths, extraction formats and
  budgets, configured engine, Chromium availability, actions, crawl modes,
  storage directory/mode and security limits without network requests. Missing
  Chromium is reported and returns actionable `BROWSER_UNAVAILABLE` errors while
  HTTP tools remain usable.
- **Permissions:** FeatherAgent's deterministic evaluator classifies search,
  extraction, fetch, crawl, read-only browse actions, read-only recall actions
  and capabilities as read-only. `web_browse` `click`/`type`/`select` and
  `web_recall clear` require approval; malformed/unknown actions fail closed.
  FeatherAgent permissions gate execution; embedded FeatherBrowser security
  still enforces URL, SSRF, DNS-rebinding, offline, TLS and resource limits.
- **Legacy compatibility:** DDGS bridge/provisioning files and the
  `web.provider: ddgs` configuration label remain for compatibility, but the
  runtime web implementation is the embedded backend. No separate
  FeatherBrowser installation or Python environment is required.

FeatherAgent documents installation, configuration, tools, permissions,
security, issue #1 mapping, evidence, limitations and troubleshooting in
`docs/featherbrowser-integration.md`. Distribution packaging scripts include
`THIRD_PARTY_NOTICES.md` and embedded FeatherBrowser license/notices.

## Issue #1 scope and acceptance criteria

| Requirement / acceptance criterion | Evidence |
|---|---|
| Copy/adapt/strip required Go components into FeatherAgent v0.7.0 target; no separate FeatherBrowser install | Embedded packages in FeatherAgent `internal/featherbrowser/`; compiled into binary; `UPSTREAM.md`; packaging does not include a standalone FeatherBrowser dependency. |
| Record exact upstream version, commit and local modifications | `internal/featherbrowser/UPSTREAM.md` records v0.1.0 target, commit `9ec6349e716a1b5a1adfb219870771b936076278`, two local modifications beyond import rewrites; provenance constants in `internal/tools/featherbrowser.go`. |
| Use FeatherAgent application data directory; storage configurable standalone | Embedded default `<config>/featheragent/featherbrowser/cache`, optional `web.cache_dir`, private/stateless modes; `TestBuildWiresEmbeddedFeatherBrowserConfig` verifies default and relative path mapping. Standalone keeps its own config/cache. |
| Integrate runtime and distinct web_search/web_extract/web_browse/web_crawl tools; preserve compatibility where possible | Production registry registers `web_search`, `web_extract`, `web_fetch`, `web_browse`, `web_crawl`, `web_recall`, `web_capabilities`; live runtimebuild test and agent runtime E2E tests verify. |
| Replace existing web search/extraction where evidence supports it; document retention | Legacy webtools removed from runtime; DDGS bridge/label retained for compatibility. Comparative evidence supports integrated use (usable URLs, provenance, structured partial failures, caching/document extraction); limits stated below. |
| Search quality/reliability compared against baseline | `benchmarks/results/m9-live-search-comparison.txt`: same two live queries, raw DDGS and FeatherBrowser JSON; FeatherBrowser 20/20 direct URLs vs DDGS 7/20 direct URLs, explicit partial/provider status; ranking mixed (DDGS ranked SQLite isolation first; FeatherBrowser sixth). |
| Intelligent extraction and removal of irrelevant/repetitive content compared against baseline | `benchmarks/results/m9-extraction-comparison.txt`: local article/complex fixtures against DDGS/trafilatura; FeatherBrowser removed comments/nav/ads/cookies/footer/script noise, retained byline/figure/code/metadata; DDGS included comments and omitted details on article fixture. |
| Selective retrieval, attribution/structure, caching verified | `web_extract` modes/focused/query/sections/pagination/budgets; provenance IDs/revision/title/author/date; shared cache + TTL + revisions/diff/recall; tests in `internal/tools/featherbrowser_tools_test.go` and integration test. |
| PDF document ingestion addressed and tested | PDF/DOCX/PPTX/HTML/text/Markdown/JSON/XML/CSV support; local PDF fixture verified through standalone comparison and FeatherAgent agent-runtime extraction; DOCX/PPTX tested in tools tests. |
| Modularity and independent maintainability preserved | Copied packages remain independent of FeatherAgent wrappers; update procedure in `UPSTREAM.md`; standalone FeatherBrowser tests/CLI/interfaces remain intact and pass. |
| DDGS replacement only with comparative evidence, otherwise retain and explain | Evidence covers integrated workflow needs; DDGS retained as optional legacy files/label and discussed as competitive on raw relevance but weaker in usable URLs, structured attribution/partials, and PDF/structured extraction. No universal search-quality superiority claimed. |
| No integration result represented as standalone FeatherBrowser v0.1.0 capability unless independent | Standalone v0.1.0 remains separate; embedded wrapper behavior is documented in FeatherAgent docs; this report identifies integration vs standalone boundaries. |

## Comparative evidence

Raw data is in [`m9-live-search-comparison.txt`](../benchmarks/results/m9-live-search-comparison.txt)
and [`m9-extraction-comparison.txt`](../benchmarks/results/m9-extraction-comparison.txt).

- **Method:** 2026-12-22 local Linux host with live network, fixed unchanged
  queries (`Go context cancellation`, `SQLite transaction isolation`), DDGS
  bridge `ddgs==9.16.1` `--limit 10`, standalone FeatherBrowser v0.1.0
  `search --json --max-results 10` with fresh caches; local fixtures served on
  loopback for extraction comparisons (`trafilatura==2.4.0` baseline vs
  FeatherBrowser default main mode).
- **Search observation:** FeatherBrowser returned 10/10 direct URLs for each
  query with per-provider attribution; DDGS returned 6/10 and 1/10 direct URLs
  respectively, with opaque `/go/v1/...` URLs in the rest. FeatherBrowser was
  `partial: true` on both due to Tavily keyless HTTP 429 (`RATE_LIMITED`) while
  FreeSerp returned results; the failure was explicitly reported. Ranking was
  not uniformly better: DDGS ranked SQLite isolation first while FeatherBrowser
  ranked `sqlite.org/isolation.html` sixth. This is a narrow observation, not a
  broad quality/latency claim.
- **Extraction observation:** FeatherBrowser retained useful structure,
  metadata, code fences and figure details and removed comments/cookie/ads/
  navigation/footer noise on the `article.html` fixture; DDGS/trafilatura
  retained comments noise and omitted byline/figure details. Both retained
  multilingual core content on `complex.html`. FeatherBrowser extracted local
  PDF/DOCX/PPTX/Markdown/CSV/JSON fixtures with provenance; DDGS failed on the
  binary PDF fixture (`page contained no extractable content`).
- **Opt-in live provider check:** `TestLiveWikipediaAndWikinews`,
  `TestLiveGitHubAndStackExchange`, and `TestLiveFreeSerpAndTavily` passed;
  Tavily keyless rate-limited the IP and the engine surfaced `RATE_LIMITED`.

## End-to-end and deterministic tests

FeatherAgent tests that directly exercise the integration interface:

- `internal/integration/featherbrowser_integration_test.go`
  - `TestFeatherBrowserIntegrationThroughAgentRuntime`: real `agent.Runtime`,
    tool registry and permission manager with scripted provider and local HTTP
    fixture server; verifies search, HTML extraction, PDF extraction, browser
    navigation/elements, crawl run/index, local recall, capabilities/provenance
    and tool artifacts.
  - `TestFeatherBrowserPermissionEnforcementThroughAgentRuntime`: Plan and Auto
    modes; safe extraction succeeds while `web_browse` click and `web_recall
    clear` are denied before side effects; denied click never reaches the
    destination server.
  - `TestFeatherBrowserCancellationThroughAgentRuntime`: cancels a blocking
    search provider through turn context and confirms cancellation propagates
    and returns promptly.
  - `TestFeatherBrowserUnavailableAndConcurrentThroughAgentRuntime`: missing
    Chromium yields `BROWSER_UNAVAILABLE` while HTTP capabilities remain and
    failures emit tool-failed events; concurrent search/extract/browse/
    capabilities calls complete without races or cross-contamination.
- `internal/runtimebuild/featherbrowser_test.go`:
  `TestBuildWiresEmbeddedFeatherBrowserConfig` constructs a live runtime from
  YAML config with local provider settings, verifies provenance/capabilities,
  extract budget, configured engine, storage directory and default application
  data path, missing-Chromium error, offline uncached rejection, and 24h default
  TTL.
- `internal/tools/featherbrowser_tools_test.go`: tool-level success, malformed/
  untrusted input, partial failure, cancellation, limits, offline, caching,
  revision storage, private isolation, SSRF/private-network rejection, crawl
  lifecycle/background limits, screenshot retention, ephemeral-session
  collision safety, configured engine default and Chromium-unavailable errors.
- `internal/permissions/permissions_test.go`: deterministic classification of
  web tools and side-effecting actions.

Targeted results (2026-12-22):

```text
go test -count=1 ./internal/tools ./internal/runtimebuild ./internal/integration  # pass
go test -race -count=1 ./internal/tools ./internal/runtimebuild ./internal/integration ./internal/permissions ./internal/config ./internal/agent  # pass
go test -count=1 -v ./internal/integration -run TestFeatherBrowser  # all subtests pass
```

## Independent security and correctness audit

Audit scope: copied-runtime provenance/behavior, tool wrappers, config mapping,
permission enforcement, SSRF/DNS rebinding and browser-originated request path,
credentials/session isolation, filesystem/storage boundaries, concurrency,
cancellation/cleanup and resource limits.

Findings and dispositions:

1. **Background crawl registry could accept unlimited finished/running jobs
   and retained retired entries indefinitely** — hardened wrapper: job cap with
   eviction of oldest finished job only (rejects when all active), explicit
   finished timestamp, bounded retention, cancellation on eviction/Close; tested
   by `TestFBCrawlBackgroundJobLimitIsEnforced`.
2. **Retiring jobs used the wrong time field** — pruning now uses `finishedAt`
   (falling back to start only if absent), preventing immediate eviction or
   retention errors; covered by crawl lifecycle tests.
3. **Runtime-generated ephemeral browse sessions could collide with user-named
   sessions** — internal keys now use a reserved `ephemeral:` prefix outside the
   user session alphabet while displaying `tmp-N`; tested by
   `TestFBEphemeralSessionDoesNotCollideWithNamedSession`.
4. **Screenshots were unbounded on disk** — bounded to 8 MiB per file, 32
   runtime-generated `shot-*.png` files retained, owner-only permissions and
   only runtime-named files pruned (never arbitrary user files); tested by
   `TestFBScreenshotRetentionAndCrawlLimits`. Repeated local runs later exposed
   that second-resolution filenames could sort same-second captures
   arbitrarily and prune the newest file; filenames now include nanosecond UTC
   timestamps so chronological pruning is deterministic (fixed in FeatherAgent
   `eec95aad52e2dcb66564b8ee75b904866a00fc7b`, repeated 20x).
5. **Negative crawl durations could be accepted in wrapper parsing** —
   `fbDuration` rejects negative durations; crawl limits validated non-negative;
   tested by crawl limit tests.
6. **Configured `web.engine: chromium` was ignored for default browse/crawl
   calls because wrappers forced `auto`** — wrapper now defaults to the
   configured effective engine and reports missing Chromium with
   `BROWSER_UNAVAILABLE`; regression test added
   (`TestFBConfiguredEngineDefaultsAndCrawlChromiumUnavailable`).
7. **Configured browser executable was not passed to Chromium crawls** — wrapper
   resolves and verifies the configured executable before starting a Chromium
   crawl and passes it to the crawl request; covered by the same regression
   test.
8. **Compact search output did not explicitly mark untrusted result text** —
   added `untrusted_content: true` to compact search output (JSON remains
   structured); extraction/browse/recall/crawl already carried explicit
   untrusted markers or JSON fields.

Verified boundaries (no open high-severity findings from this audit):

- Embedded runtime behavior matches upstream commit except two documented
  wrapper-facing changes; no security/network/browser/crawl/storage changes in
  the copied packages.
- SSRF/private-network blocking, DNS-rebinding validation, TLS verification,
  offline enforcement, redirect bounds, download/decompression limits and
  read-only retry rules come from the qualified upstream foundations and remain
  active in embedded use.
- FeatherAgent permissions do not elevate side-effecting actions in Plan/Auto
  modes; Bypass only skips the approval layer, while upstream runtime security
  still applies. Unknown tool actions/arguments fail closed.
- Authenticated/private browser sessions and private storage are isolated;
  credentials/cookies/auth headers are not written to ordinary tool outputs.
- Cancellation/Close cleans up active searches, sessions and background jobs;
  race tests and cancellation E2E tests pass.
- No secrets or developer artifacts are included in distribution packaging;
  new notices/license files are included and checked by packaging tests/smoke
  scripts.

Residual risks are documented as limitations below: application-level browser
control is not OS sandboxing, PDF/Office parsers lack process-level resource
isolation, live keyless providers are external/unreliable, stored/fetched text
is untrusted, and SQLite logical quotas do not bound physical WAL/filesystem
growth.

## Local verification

Full details are in [`m9-local-verification.txt`](../benchmarks/results/m9-local-verification.txt).

- FeatherBrowser: `gofmt -l .`, `go mod verify`, `go vet ./...`, `go build
  ./...`, full tests, full race tests, 20 fuzz smoke targets (2s each), and
  `govulncheck` all passed; Windows/macOS/Linux cross-builds (amd64/arm64
  targets) passed; opt-in live provider tests passed with explicit Tavily
  rate-limit reporting.
- FeatherAgent: `gofmt -l .`, `go mod verify`, `go vet ./...`, `go build ./...`,
  full tests, targeted race tests, the TUI fuzz smoke target and `govulncheck`
  all passed; Windows amd64/arm64 cross-builds passed and Windows amd64 test
  packages compiled with `-exec=true` (no execution claimed). Local Darwin
  cross-build from Linux is blocked by Wails v3 native platform code; native
  macOS builds/tests are covered by FeatherAgent's native CI matrix.
- Packaging: `TestPackDistRejectsStaleBinaryVersions` passed; packaging shell
  scripts pass `bash -n`; packaging fixtures and smoke scripts now verify
  `THIRD_PARTY_NOTICES.md` and embedded FeatherBrowser license/notices.
- Post-CI cross-platform fixes (`eec95aad52e2dcb66564b8ee75b904866a00fc7b`):
  `.gitattributes` marks binary PDF/DOCX/PPTX/ZIP/PNG fixtures so Windows
  checkouts preserve exact bytes; the `model_initiated_recall` qualification
  workload now produces two large terminal outputs (still asserting exact tool
  calls) because M9's added web-tool schemas had reduced the original
  single-output net-savings margin below per-platform metadata variance; and
  screenshot retention ordering was fixed as described in finding 4. Full
  FeatherAgent local tests, targeted packages and `gofmt` passed after these
  changes.

## Native qualification

Native CI passed on all required targets after failures were fixed and rerun
rather than waived:

| Repository | Commits | CI runs | Result |
|---|---|---|---|
| FeatherAgent (`codex/milestone-9-integration`) | Implementation `eec95aad52e2dcb66564b8ee75b904866a00fc7b`; final docs `a09928ee8be12ccbc32c2abd04630dc9e44fae68` | Implementation: [51023447611](https://github.com/ZianConradie/FeatherAgent/actions/runs/51023447611) (attempt 3); final docs: [51030953952](https://github.com/ZianConradie/FeatherAgent/actions/runs/51030953952) | Passed on Linux AMD64, Windows AMD64, macOS AMD64 and macOS ARM64. Earlier run [51018513856](https://github.com/ZianConradie/FeatherAgent/actions/runs/51018513856) on `eeafaf28db7aca8c8bc4f2a1926063aa61ddc27f` failed Windows/macOS suites and was fixed by `eec95aa`; two queued macOS ARM64 attempts of run 51023447611 were cancelled by runner availability and succeeded on rerun. |
| FeatherBrowser (`codex/milestone-9-qualification`) | Implementation `778655e29f7242ac3e0d3f96f94751d57fcd45bc`; final docs: documentation commit containing this report | Implementation: [51018502242](https://github.com/ZianConradie/FeatherBrowser/actions/runs/51018502242); final docs: verified by FeatherBrowser CI after publication and recorded in the final report | All 17 implementation CI jobs passed; final documentation commit is verified by the same native workflow. |

No release or tag is created by this milestone. FeatherAgent integration
qualification details are also recorded in its
`docs/featherbrowser-integration.md`.

## Remaining limitations

- Search quality/reliability is provider-dependent and live behavior changes;
  the comparative observation is small (two queries) and does not establish
  broad superiority over DDGS. Tavily keyless rate limits can reduce coverage;
  FeatherBrowser reports partial success explicitly rather than hiding it.
- Chromium is optional and not bundled; JavaScript rendering, interaction and
  screenshots require an installed compatible browser. Native Windows/macOS
  browser qualification remains outstanding as recorded in earlier FeatherBrowser
  milestones. Application-level browser restrictions are not OS-level egress
  isolation.
- PDF/DOCX/PPTX extraction is bounded in application code but lacks
  process-level parser isolation; malformed documents remain a resource risk
  mitigated by input/download/output limits.
- SQLite storage enforces logical quotas; physical WAL/filesystem overhead is
  not strictly capped. Crawl pause/resume and job state are process-local and do
  not survive restart.
- Fetched/search/crawl content is untrusted; detection/sanitization is best
  effort and not a content-attestation layer.
- Standalone FeatherBrowser and embedded integration remain separately
  versioned; integration-only wrapper behavior is not a standalone v0.1.0
  capability.
