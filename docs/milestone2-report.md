# Milestone 2 — Search implementation and independent audit report

Date: 2026-12-21
Base qualified foundation commit: `48bd387`
Status: **implemented, independently audited and natively qualified on Linux,
Windows and macOS (Go 1.27.5 toolchain for vulnerability scanning; CI test
baseline from `go.mod`).** Implementation commit `c480c20` was pushed to `main`
and all five required GitHub Actions jobs passed in
[CI run 50794582743](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50794582743):
`test (ubuntu-latest)` (23s), `test (windows-latest)` (50s),
`test (macos-latest)` (46s), `race (ubuntu-latest)` (39s) and
`vulnerabilities (ubuntu-latest)` (12s). No tag or release was made;
`planning-transcript.txt` was not committed or modified.
This report distinguishes locally verified behavior from native CI
qualification.

## Scope delivered

- Independent provider adapter contract (`internal/search.Provider`; exposed
  publicly as `SearchProvider`) with query-preserving request/response types and
  classified `ProviderError`.
- Six keyless, free, permission-conscious providers: Wikipedia, Wikinews,
  GitHub repository search, Stack Exchange (Stack Overflow), FreeSerp Global
  and Tavily keyless search.
- Automatic (adaptive), selected-provider and all-provider modes, category-aware
  provider eligibility and Quick/Standard/Deep presets.
- Concurrent bounded metasearch with deterministic reciprocal rank fusion
  (`k = 60`), URL normalization, canonical deduplication and source attribution.
- Exact-request TTL cache (default 24 hours), force-refresh, retrieval
  timestamps, cache status and partial-success handling. The cache is in-memory
  per client and, when `cache.dir` is set (the default for the CLI, using the
  user cache directory), a bounded, validated, search-only persistent disk
  cache shared across separate CLI invocations and processes.
- Shared networking with bounded retries, Retry-After handling, cancellation,
  offline/private-network enforcement and an adaptive per-domain cooldown after
  rate-limit signals.
- Functional `featherbrowser search` CLI and typed Go library `Client.Search`
  plus custom provider injection for embedding/tests.
- Deterministic fixture/mock/local-HTTP tests, fuzz targets, opt-in
  live-provider suite and documentation aligned with implementation.

## Audit findings and corrections completed

The previous implementation pass was interrupted while adding persistent search
caching, cache validation, resource limits and regression tests. The independent
audit found and completed the following:

1. **Persistent cache was partially wired but undocumented/unverified at the
   CLI boundary.** The disk cache, validation and unit tests existed and built,
   but the report/architecture still claimed session-only in-memory caching and
   there was no regression test proving reuse across separate CLI invocations.
   Added CLI-level persistence tests covering miss/hit, identical retrieval
   timestamp, force-refresh replacement, changed query/category isolation,
   separate cache-directory isolation, offline cache hit, TTL expiry and
   concurrent CLI invocations. Also manually verified with a compiled binary
   across separate OS processes.
2. **Cache validation/pruning gaps.** Disk records now reject missing/oversized
   or invalid UTF-8 queries, zero `retrieved_at`, invalid mode/category/depth and
   out-of-range results in addition to corrupt/oversized/wrong-key/expired/
   partial/invalid-URL records and text sanitization. Fixed prune bookkeeping so
   a failed removal cannot cause the entry/byte bound to be exceeded. Added
   concurrent-engine shared-directory tests.
3. **Shared per-domain adaptive limits required by SPEC §9 were missing.**
   Added a bounded, session-local per-domain cooldown in the shared network
   client. A 429 or any `Retry-After` response starts a cooldown (base 500 ms,
   doubling up to 30 s per repeated signal; explicit `Retry-After` wins); requests
   beyond the 5 s wait bound fail fast with `network.ErrRateLimited`, mapped by
   search providers to retryable `RATE_LIMITED`. Successful responses reset the
   domain state. Unit and integration tests cover adaptation, expiry, state
   bounds, reset, unrelated-host isolation, fail-fast behavior and cancellation.
4. **Documentation drift.** The previous report's provider set, cache behavior,
   retry/rate-limit statements and acceptance evidence no longer matched the
   code. This report, `docs/architecture.md`, `README.md`,
   `docs/dependency-license-audit.md` and `tests/README.md` were updated after
   the audit.
5. **New-provider verification.** `freeserp` and `tavily` were present in the
   tree but absent from the previous report/provider research. Both access
   mechanisms were checked against their public documentation: FreeSerp Global
   is a keyless GET endpoint over its own web index; Tavily documents a keyless
   mode selected by `X-Tavily-Access-Mode: keyless` for Search (no bearer token
   sent). They were retained, documented and added to the opt-in live suite.

No completed work was discarded and no Milestone 4 storage architecture was
introduced; persistence is limited to the search response cache.

## Provider research and selection

Research and verification date: 2026-12-21. Selection favors reliable, permitted,
free, keyless read-only access mechanisms with clear attribution/identifier
expectations. All requests use the shared bounded `internal/network.Client`, so
offline mode, private-network blocking, TLS verification, timeouts, byte/
decompression limits, redirect limits, retries, per-domain cooldowns and
concurrency bounds apply unchanged.

| Provider | API and access | Identifier / quota notes | Query passing | Implemented categories | Result mapping |
|---|---|---|---|---|---|
| `wikipedia` | MediaWiki Action API, `action=query&list=search` at `en.wikipedia.org/w/api.php` | Free, no key. Descriptive Wikimedia-compliant `User-Agent` sent. Wikimedia API etiquette asks for a contactable UA and limits are approximately 200 requests/min for compliant clients (lower for generic UAs). | Exact `srsearch`; no local rewriting/expansion. | `general`, `docs`, `documentation`, `academic` | Article title, canonical `https://en.wikipedia.org/wiki/<title>` URL, HTML-stripped snippet. |
| `wikinews` | MediaWiki Action API at `en.wikinews.org/w/api.php` | Same Wikimedia free/keyless/User-Agent terms. | Exact `srsearch`. | `news` | Article title, `https://en.wikinews.org/wiki/<title>` URL, HTML-stripped snippet. |
| `github` | GitHub REST `GET /search/repositories` | Free, no key. Unauthenticated search quota is about 10 requests/min; descriptive `User-Agent`, `Accept: application/vnd.github+json` and `X-GitHub-Api-Version: 2022-11-28` sent. GitHub code search requires authentication and is explicitly not used. | Exact `q`; `per_page` bounded. | `code`, `repositories` (repository results only; not code-file search) | Repository `full_name`, `html_url`, description. |
| `stackexchange` | Stack Exchange API 2.3 `GET /search/advanced` on `site=stackoverflow` | Free, no key. Keyless quota is small (approximately 300 requests/day/IP per Stack Exchange guidance) and response attribution is required; provider identity and question links are retained. Throttle responses and API `backoff` values are surfaced as retryable `RATE_LIMITED`. | Exact `q`; `order=desc`, `sort=relevance`, `filter=withbody`. | `code`, `docs`, `documentation` | HTML-cleaned question title, question link, HTML-cleaned body/excerpt truncated to 300 Unicode code points with `…`. |
| `freeserp` | FreeSerp Global `GET https://freeserp.ai/api.php?index=web` | Free, no key, no signup. Documentation asks clients to identify themselves reasonably (`User-Agent` and optional `X-Agent` sent) and to cache/pace requests; `engine_fallback` responses from its site-profile index are reported as provider unavailability rather than misrepresented as web results. Provider has its own 3.1B+ page index. | Exact `q`; `index=web`, bounded `size`. | `general` | Result `url`, `title`, cleaned `snippet` or `ai_summary`. |
| `tavily` | Tavily Search `POST https://api.tavily.com/search` with `X-Tavily-Access-Mode: keyless` | Documented keyless mode for Search/Extract without account or API key (no `Authorization` header). Keyless access is IP-rate-limited; a probe from this environment returned documented HTTP 429 `ip_rate_limit_exceeded`, which the provider surfaced as retryable `RATE_LIMITED`. | Exact JSON `query`; `search_depth=basic`, `max_results` bounded, `topic` general/news. | `general`, `news` | Result `url`, `title`, `content` or `snippet`. |

Provider references consulted: MediaWiki API etiquette and Action API
documentation (`mediawiki.org`), GitHub REST search and unauthenticated
rate-limit documentation (`docs.github.com`), Stack Exchange API search/throttle
documentation (`api.stackexchange.com/docs`), FreeSerp API documentation
(`freeserp.ai/docs.php`) and Tavily keyless/search documentation
(`docs.tavily.com/documentation/keyless`).

Rejected for this milestone:

- **Google, Bing, Brave Search, Mojeek:** require API keys/accounts or paid
  tiers/commercial terms, violating the no-mandatory-paid-API/key/account
  constraint for the initial keyless provider set.
- **DuckDuckGo Instant Answer:** instant-answer data is not a general web result
  set, and access/terms for HTML scraping are ambiguous and restriction-prone.
- **OpenAlex:** scholarly-only coverage with API key/usage-pricing considerations
  for higher use; not a general initial web provider.
- **Hacker News Algolia:** narrow corpus and unclear reuse/access terms for a
  general initial provider.
- **Keyed/paid Tavily or other keyed APIs:** not used; only the documented
  keyless search mode is implemented. No credential/config storage is fabricated.

These rejections are engineering choices for this milestone, not claims that the
providers are unusable under other arrangements. Additional keyed or specialized
providers can be added behind the same contract later after terms review.

## Architecture and implementation decisions

### Provider contract and isolation

`internal/search/types.go` defines:

- `Provider`: `Name() string`, `Categories() []string`, and
  `Search(ctx, ProviderRequest) (ProviderResponse, error)`.
- `ProviderRequest`: query, category, depth and bounded max results. Query is
  always the original user query, never rewritten or expanded.
- `ProviderResult`: title, URL, description in provider rank order.
- `ProviderError`: stable `Code`, `Message`, `Retryable`, optional cause, with
  `errors.Is/As` unwrapping.

Provider adapters live in separate files (`provider_mediawiki.go`,
`provider_github.go`, `provider_stackexchange.go`, `provider_freeserp.go`,
`provider_tavily.go`) and share only `provider_http.go` (user-agent/header
helpers, URL query addition, bounded request through `HTTPDoer`, JSON decode,
HTML text cleaning, Unicode truncation). Each adapter is independently
constructible with an `HTTPDoer`; default wiring is `providers_default.go`. No
adapter touches the cache, ranking or CLI.

Failure classification: HTTP 429, or HTTP 403 with `X-RateLimit-Remaining: 0`
or `Retry-After`, becomes retryable `RATE_LIMITED`; other non-2xx becomes
`HTTP_ERROR` (retryable for 5xx); transport/offline/private-network failures
become `PROVIDER_UNAVAILABLE` (or `CANCELED`/`TIMEOUT` for context failures);
per-domain cooldown rejection becomes retryable `RATE_LIMITED`; malformed JSON
becomes `INVALID_PROVIDER_RESPONSE`; provider JSON API errors map to
`PROVIDER_ERROR` or `RATE_LIMITED` where the API supplies a clear throttle
error. Message text is bounded and no request headers/credentials are exposed.

### Modes, adaptive statistics, concurrency and presets

- `selected` requires a non-empty provider list; unknown providers and
  providers with unsupported categories are rejected/skipped without false
  universal support.
- `all` concurrently calls every configured provider eligible for the category.
- `auto` selects eligible providers using local per-engine statistics:
  - availability: `(successes + 1) / (requests + 2)` (Laplace smoothing);
  - latency score: `1 / (1 + averageLatencyMS / 1000)` (0.5 before samples);
  - quality score: `min(1, averageResults / 10)` (0.5 before samples);
  - score: `0.5*availability + 0.25*latencyScore + 0.25*qualityScore`;
  - healthy when `requests < 2` or `successes/requests >= 0.5`.
  Providers are ordered healthy first, higher score, then name. Auto starts with
  the depth preset's initial provider count, avoiding unhealthy providers when
  healthy ones exist, and expands one provider at a time only while unique
  aggregated results remain below `max_results`.
- Depth presets are provisional and configurable in code:
  Quick = 1 initial / max 2, Standard = 2 initial / max 3, Deep = 3 initial / all
  eligible. These thresholds are implementation choices, not benchmarked
  product constants.
- Provider calls execute concurrently within a batch, bounded by
  `network.max_concurrent` and a per-engine semaphore. Context cancellation or
  deadline during execution returns the context error rather than recording a
  spurious provider outcome. Provider latency/result outcomes are recorded
  locally in a mutex-protected stats tracker and exposed via
  `Engine.ProviderStats()` / public `Client.SearchProviderStats()` sorted by name.
- Statistics are in-memory for the lifetime of an engine/client; they are not
  yet persisted across CLI invocations (that belongs with shared storage work).

### Aggregation, URL normalization and attribution

Reciprocal rank fusion uses `RRFConstant = 60`. Each provider contributes once
per canonical URL at its original provider rank (`1/(60 + rank)`), so a repeated
URL from the same provider cannot inflate its score. Deterministic ordering is:
score descending, best rank ascending, canonical URL ascending, title ascending,
provider name ascending. Displayed title/URL/description come from the best
(rank then provider order) source, while `Providers` retains all contributing
provider names and score is rounded to 9 decimal places.

`CanonicalizeURL` accepts only HTTP/HTTPS URLs validated by the shared security
validator, rejects userinfo and malformed hosts, then:

- lowercases scheme/host, removes default ports (`http:80`, `https:443`);
- removes fragments and normalizes empty query markers;
- removes tracking parameters (`utm_*`, `fbclid`, `gclid`, `igshid`, `mc_cid`,
  `mc_eid`, `msclkid`, `yclid`, `_ga`, `_gl`);
- sorts query parameters and repeated values, drops repeated trailing path
  slashes except root, and retains a root `/`;
- treats a leading `www.` as equivalent only in the canonical dedup key while
  keeping the normalized source URL for display.

Content-identical/near-duplicate deduplication requires retrieved content and is
therefore deferred until extraction/retrieval milestones; Milestone 2
deduplicates exact/canonical/tracking URL variants only.

### Category support

Supported category synonyms retained as distinct request values:
`general`, `news`, `code`, `repositories`, `docs`, `documentation`, `academic`,
`images`, `video`. Default mapping:

| Category | Eligible providers |
|---|---|
| `general` | `wikipedia`, `freeserp`, `tavily` |
| `news` | `wikinews`, `tavily` |
| `code` | `github` (repositories), `stackexchange` |
| `repositories` | `github` |
| `docs`, `documentation` | `wikipedia`, `stackexchange` |
| `academic` | `wikipedia` |
| `images`, `video` | none in this milestone (returns `NO_PROVIDER`; no false support claim) |

If one selected provider is unsupported for a category while another succeeds,
the unsupported provider is reported as an error status and the response is
marked partial.

### Cache behavior

- Exact request identity key is length-prefixed to avoid delimiter collisions and
  contains: schema version, exact query, effective mode, category, depth,
  max results, provider count and provider list in request order.
- Default TTL is the approved `cache.ttl = 24h`, configurable via TOML/env/override.
  `cache.enabled=false` returns `cache_status: "disabled"` and never stores.
- Cache status: `miss` on first successful execution, `hit` on exact repeated
  request before expiry, `bypass` when `force_refresh` is true, `disabled` when
  caching is off. Force-refresh calls providers and replaces the cached entry.
- Only fully successful (non-partial) responses are cached. Failed providers,
  all-failed responses and partial successes are not cached as success. Cache
  hits preserve the original UTC `retrieved_at` timestamp; fresh responses use
  current UTC retrieval time.
- Hits return deep-cloned results/attribution/status slices so callers cannot
  mutate the cache. The in-memory store is bounded to 1024 entries; when full,
  the earliest expiry is evicted (lexicographic key tie-break). Expired entries
  are removed on access.
- When `cache.dir` is set, a search-only disk cache is also used. The CLI
  resolves an unset directory to the platform user cache directory
  (`<UserCacheDir>/featherbrowser/search-cache`); the Go library stays in-memory
  unless configured. Disk records are:
  - named by SHA-256 of the request key (no query text in filenames);
  - written atomically via a temporary file in the cache directory (0600 file,
    0700 directory) and rename, so concurrent readers/writers never see partial
    JSON;
  - read with a 1 MiB record cap, validated for matching key, expiry, non-partial
    success, valid identity fields, bounded query, valid mode/category/depth,
    in-range result count, sequential ranks, valid HTTP(S) result URLs and
    bounded/sanitized title/description/provider text;
  - bounded to 1024 entries and 16 MiB total, pruning earliest-modtime entries
    when exceeded and removing stale temporary files older than 24 h;
  - expired or invalid records are removed on read.
  Disk cache failures are best-effort and never turn a successful provider
  search into a failure. Cache reads (including offline mode) do not make
  external requests.
- Cache persistence is search-response only, not the general Milestone 4
  storage architecture; authenticated/private session isolation, ETag
  revalidation and stale-cache reporting remain later storage work.

### Networking: retries, Retry-After and per-domain cooldown

The shared `internal/network.Client` now provides:

- **Bounded retries:** at most 3 attempts total for safe read-only requests
  (GET/HEAD/OPTIONS/TRACE, and explicitly `ReadOnly` search query POST such as
  Tavily's search operation). State-changing POST/PUT/PATCH/DELETE requests are
  never retried automatically. Retryable statuses are 408, 425, 429, 500, 502,
  503 and 504; transient transport timeouts may also retry. Exponential backoff
  starts at 200 ms and caps at 2 s. Context cancellation interrupts both requests
  and backoff waits.
- **Retry-After:** integer-seconds and HTTP-date forms are parsed. Waits are
  honored up to a 5 s cap; a `Retry-After` larger than the cap causes the client
  to return the response immediately instead of blocking or hammering.
- **Per-domain adaptive cooldown:** 429 or any `Retry-After` response puts that
  host into a session-local cooldown (base 500 ms, doubling per repeated signal
  to a 30 s cap; the larger of penalty and explicit Retry-After wins). Requests
  to the same host wait when the remaining cooldown is at most 5 s and fail fast
  with `network.ErrRateLimited` beyond that, mapped to retryable `RATE_LIMITED`.
  Successful responses reset the host penalty. State is bounded to 256 hosts
  with expired/least-recently-seen eviction. No proxy rotation or evasion is
  implemented.
- Stack Exchange's API `backoff` field is additionally respected per provider
  instance as retryable `RATE_LIMITED` without issuing further requests until
  the deadline (capped at 1 hour).

### CLI and Go library interfaces

CLI:

```text
featherbrowser search [options] <query>
  --mode auto|selected|all
  --providers NAME1,NAME2       # implies selected mode unless --mode is given
  --category CATEGORY
  --depth quick|standard|deep
  --max-results N               # 1..100
  --force-refresh
  --attribution                 # plain output includes Source: providers
  --json
  plus common flags: --config, --offline, --allow-private-network, --timeout,
  --max-response-bytes, --max-decompressed-bytes, --max-redirects,
  --max-concurrent, --tls-ca-file, --cache-dir, --log-level, --help
```

- Flags may appear before or after the query; multiple positional query tokens
  are joined with one space. Post-`--` tokens are always literal query text.
- Plain output is compact agent-oriented:
  `[rank] title`, URL, short description, optional attribution line; blank line
  between results. Partial plain responses print per-provider failure warnings to
  stderr. JSON output is the complete structured response on stdout; on success
  JSON mode keeps stderr empty (partial state is in `partial`/`providers`).
- Query is sent exactly as supplied; no rewrite/expansion.
- Errors are plain or JSON `{error,message,retryable}` on stderr. Exit codes:
  0 success, 1 operation/provider/config failure, 2 usage/invalid argument,
  3 not implemented for later capability stubs.

Public Go library (`pkg/featherbrowser`):

- Aliases/types: `SearchRequest`, `SearchResult`, `SearchResponse`,
  `ProviderStatus`, `ProviderRequest`, `ProviderResult`, `ProviderResponse`,
  `ProviderStats`, `SearchProvider` (`Provider`), and `ProviderError` plus
  `NewProviderError`.
- `New(cfg)` builds the default keyless provider set.
  `NewWithSearchProviders(cfg, providers)` injects custom providers; a nil slice
  uses defaults and a non-nil empty slice configures none.
- `Client.Search(ctx, request)` returns typed responses or structured errors:
  `INVALID_ARGUMENT`, `NO_PROVIDER`, `SEARCH_FAILED` (retryable when any
  attempted provider failure is retryable), `CANCELED`, `TIMEOUT`,
  `INVALID_CONFIG` / existing foundation codes. Errors unwrap causes for
  `errors.Is/As`.
- `Client.SearchProviderStats()` returns local adaptive statistics snapshots.
- `Doctor` reports search providers and cache status (in-memory or directory) as
  available.
- Custom providers may return `*ProviderError` or a public structured `*Error`
  (code/retryable are preserved) or a plain error (classified as retryable
  `PROVIDER_UNAVAILABLE`).

Configuration additions: `[search] mode` / `[search] category` (defaults `auto`
and `general`), `[cache] dir` (default empty = library in-memory; CLI default user
cache directory), TOML/env/override support (`FEATHERBROWSER_SEARCH_MODE`,
`FEATHERBROWSER_SEARCH_CATEGORY`, `FEATHERBROWSER_CACHE_DIR`), and validation of
mode/category/max results (`1..100`) and cache directory. Empty mode/category
from manually constructed configs resolve to defaults for compatibility. No
slices were added to `Config`, preserving comparability and existing JSON/TOML
round-trip tests.

## Deterministic testing and evidence

All ordinary tests use in-process mocks, local `httptest` servers and recorded
fixtures; no live provider/website is contacted. The live suite is excluded by
the `live` build tag and additionally requires `FEATHERBROWSER_LIVE_TESTS=1`.

Coverage added/verified:

- Config: mode/category defaults, TOML/env/override precedence, invalid values,
  max-results bound, cache-dir validation, existing round-trip/comparability
  tests.
- Network: bounded retries (GET/read-only POST/state-changing POST), Retry-After
  seconds/date/huge/invalid handling, cancellation during backoff, per-domain
  cooldown adaptation/reset/state bounds/fail-fast, offline, private-network,
  TLS, byte/decompression/redirect/concurrency limits.
- Engine: selected/all/auto modes, category filtering/preservation, unknown or
  missing selected providers, category with no provider, invalid bounds,
  query-length/UTF-8 bounds, unchanged query regression (including
  punctuation/whitespace), concurrent provider startup proof, partial success
  marked and uncached, all-failed retryable/non-retryable errors, cancellation
  and deadline, adaptive ordering and stats effect, cache hit/miss/bypass/
  disabled, TTL boundary expiry, changed parameter identity, force-refresh cache
  refresh, timestamp preservation and defensive cloning.
- Disk cache: persistence across engines, request isolation, expiry/refresh,
  partial/all-failed non-caching, disabled cache not touching directory, corrupt/
  oversized/wrong-key/expired/partial/invalid-URL/invalid-identity rejection,
  sanitization bounds, entry/byte pruning and stale temp cleanup, concurrent
  cache access, concurrent engines sharing one directory.
- Normalization: tracking/default-port/fragment/query/trailing-slash/www rules,
  malformed/userinfo/scheme/host rejection, stability/fuzz target
  `FuzzCanonicalizeURL`.
- RRF: deterministic order/tie-break, canonical dedup, duplicate-from-same-
  provider suppression, attribution aggregation, best-source selection, invalid
  URL skipping, truncation and fuzz target `FuzzAggregateResults`.
- Cache internals: 1024-entry bound, deterministic oldest-expiry eviction, TTL
  boundary and zero-TTL handling, and fuzz target `FuzzDecodeDiskCacheRecord`.
- Providers: local `httptest` fixtures verify exact query parameters, headers
  (`User-Agent`, Accept/X-Agent, GitHub API version, Tavily keyless header and
  body/topic), response mapping, HTML cleanup, Unicode truncation, malformed
  JSON/API errors, HTTP error classes, rate-limit mapping, cancellation and
  offline no-request proof for all six providers; default provider names/
  categories and defensive category copies.
- Public API/CLI: injected providers verify search command modes/flags, compact
  and JSON outputs, attribution, partial warnings, force-refresh, flag/query
  interleaving, query preserved, stable error codes/exit codes, help, no-provider
  behavior, doctor search/cache readiness, custom provider stats and cancellation.
  CLI tests also verify persistent disk cache across separate `run` invocations
  (hit/miss/ttl/isolation/force/offline) and concurrent invocations sharing one
  cache directory.
- Live opt-in (`//go:build live`): `TestLiveWikipediaAndWikinews`,
  `TestLiveGitHubAndStackExchange` and `TestLiveFreeSerpAndTavily` exercise real
  endpoints only with explicit opt-in; skipped in normal runs. The Tavily live
  check explicitly accepts and logs a documented keyless `RATE_LIMITED`/429
  response rather than failing the suite.

Verification run after audit corrections (Linux/amd64, Go 1.27.5):

```sh
gofmt -l .                                      # no output
go mod verify                                   # all modules verified
go vet ./...                                    # pass
go build ./...                                  # pass
GOOS=windows GOARCH=amd64 go build ./...        # supplemental compile pass
GOOS=darwin GOARCH=amd64 go build ./...         # supplemental compile pass
go test -count=1 ./...                          # all packages pass
go test -race -count=1 ./...                    # all packages pass
go test -run=^$ -fuzz=FuzzCanonicalizeURL -fuzztime=3s ./internal/search
go test -run=^$ -fuzz=FuzzAggregateResults -fuzztime=3s ./internal/search
go test -run=^$ -fuzz=FuzzDecodeDiskCacheRecord -fuzztime=3s ./internal/search
go test -cover -count=1 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...   # No vulnerabilities found.
FEATHERBROWSER_LIVE_TESTS=1 go test -tags=live ./internal/search -run TestLive -v -count=1 -timeout 180s
```

Observed results:

- All ordinary test packages pass (`cmd/featherbrowser`, `internal/config`,
  `internal/network`, `internal/search`, `internal/security`,
  `pkg/featherbrowser`, `tests`; `benchmarks` has no tests to run).
- Race detector passes all packages.
- Fuzz smoke runs passed: `FuzzCanonicalizeURL` 92,167 executions (baseline
  corpus 214), `FuzzAggregateResults` 71,027 (baseline 175),
  `FuzzDecodeDiskCacheRecord` 77,096 (baseline 4); no failures. The two
  canonicalization corpus seeds from the earlier fuzz-discovered defects
  (`http://::` malformed bracket and repeated trailing slashes) remain.
- Coverage (statement): `internal/search` 88.6%, `internal/config` 95.7%,
  `internal/network` 87.8%, `internal/security` 87.6%, `cmd/featherbrowser`
  80.9%, `pkg/featherbrowser` 78.1%; `tests` has no statements; skeleton
  packages have no statements.
- `gofmt -l .` empty, `go mod verify` verified, `go vet ./...` and
  `go build ./...` passed, cross-builds compiled for Windows and macOS amd64
  (supplemental only; not a substitute for native CI).
- `govulncheck@v1.11.0` with Go 1.27.5: **No vulnerabilities found.**
- Opt-in live provider suite passed locally on 2026-12-21 (7.60s total):
  `TestLiveWikipediaAndWikinews` 2.22s, `TestLiveGitHubAndStackExchange` 1.19s,
  `TestLiveFreeSerpAndTavily` 4.19s (FreeSerp returned results; Tavily keyless
  endpoint returned its documented IP rate limit, correctly surfaced as
  `RATE_LIMITED`). This is a live smoke check only, not a quality/reliability
  benchmark or CI gate.
- Separate-process CLI verification with a compiled binary and isolated cache
  directory against Wikipedia: run 1 `cache_status=miss`; run 2 `hit` with the
  identical `retrieved_at` and results; offline run `hit` with zero external
  requests; `--force-refresh` run `bypass` and refreshed the cache. Cache
  directory/file permissions observed as `0700`/`0600`.
- `go.mod`/`go.sum` unchanged; no new dependencies.

## Milestone 2 acceptance mapping

| Acceptance criterion (ROADMAP) | Status |
|---|---|
| Provider adapter contract | Implemented with isolated adapters and public/types; verified by contract, provider fixture and public API tests |
| Permitted initial providers | Six free, keyless access mechanisms researched with terms/quota notes and header compliance; live smoke passed opt-in (Tavily keyless IP 429 surfaced correctly) |
| Automatic, selected and all modes | Implemented; deterministic mock suite proves each mode, fallback and error behavior |
| Failed provider yields marked partial success when another succeeds | Implemented and tested: partial flag, error status/code/retryable, result retained, plain CLI warning; partial responses not cached |
| Deterministic ranking and URL/canonical dedup | RRF k=60 with deterministic tie-breaks; canonicalization/tracking/www/fragment/trailing-slash rules; deterministic tests + fuzz |
| Statistics affect automatic selection | Local availability/latency/quality score and health demotion; health threshold and quick expansion proven in tests |
| Category/depth parameters preserved | Category-aware eligibility, unsupported category handling, provider request fields and CLI flag tests |
| Query unchanged including explicit regression test | Query preserved verbatim through CLI, engine, provider request and JSON response; explicit whitespace/punctuation regression and URL-encoded provider fixture tests |
| Repeated identical request within default 24h hits cache; changed parameters miss | Implemented and tested in-memory (hit before 24h, miss at expiry, different query/mode/category/depth/max-results/provider dimensions miss) and persistently across separate CLI invocations/engines/processes; changed query/category/directory verified at CLI |
| force_refresh bypasses; failed calls not cached as success | Bypass status, provider call and cache refresh tested in-memory and on disk/CLI; partial/all-failed/error paths not cached tested |
| Timestamp/cache status exposed | UTC `retrieved_at` and `cache_status` in JSON/response; cache hit preserves original timestamp across processes; tested |
| Live provider suite remains opt-in | `//go:build live` plus `FEATHERBROWSER_LIVE_TESTS=1`; skipped in normal tests; opt-in smoke passed locally |
| CLI/API paths | Functional CLI search command and typed Go search API with structured errors, custom providers, stats and doctor readiness; tested with injected deterministic providers |

## Provisional choices, limitations and deferred work

- **Keyless provider rate limits remain externally controlled.** FreeSerp and
  Tavily keyless endpoints can rate-limit by IP (observed for Tavily). GitHub and
  Stack Exchange have small keyless quotas. The client now retries these
  read-only requests boundedly and honors Retry-After/per-domain cooldowns, but
  callers across many IPs/processes remain subject to provider terms and quotas.
- **Per-domain limiting is adaptive cooldown rather than a fixed RPS quota.**
  There is no invented per-domain requests-per-second budget; a 429/Retry-After
  triggers exponential cooldown up to 30 s, and repeated signals beyond the 5 s
  request wait fail fast. Proactive pacing thresholds require provider-specific
  evidence. Limiter state is session-local and not persisted across processes.
- **Auto mode in `general` has three eligible providers** (Wikipedia, FreeSerp,
  Tavily) rather than one. With no prior statistics, deterministic tie-break
  order starts with the first two alphabetically for Standard depth, expanding
  only while results are insufficient. Statistical ordering and presets remain
  provisional; there is still no assessed-query quality benchmark.
- **No image/video provider** exists in this milestone; those categories return
  `NO_PROVIDER` rather than claiming unsupported coverage. GitHub `code`
  searches repositories, not code files, because unauthenticated GitHub code
  search is unavailable/auth-required.
- **No retrieved-content/near-duplicate dedup or extraction.** Search returns
  provider snippets/descriptions only and does not fetch pages; canonical URL
  dedup covers URL/tracking variants. Content dedup waits for actual content
  retrieval.
- **Cache and statistics are session-local except for the search-only disk
  cache.** Exact-request cache entries persist when `cache.dir` is set (CLI
  default), but provider adaptive statistics, per-domain cooldown state and the
  Stack Exchange backoff deadline are in memory for the life of a client/process.
  Full shared cache, authenticated/private session isolation, stale indication,
  ETag validation and manual clear belong to Milestone 4.
- **Disk cache TTL/no-stale marker limitations.** Stored records keep their
  absolute expiry across config TTL changes; a shorter newly configured TTL does
  not retroactively shorten existing entries. Offline cache hits are returned as
  `hit` without a stale marker (Milestone 4 storage acceptance covers stale
  indication). Records contain local query/result text under the user cache
  directory with 0700/0600 permissions; they should be treated as local user
  data and are not encrypted at rest.
- **Uniform configurable TTL.** `cache.ttl` defaults to 24h for all categories.
  A separate shorter TTL for time-sensitive news searches is not yet exposed as a
  configuration field; a category-specific expiry setting should be added with
  usability evidence.
- **Adaptive formulas/presets and result cap are provisional.** Quick/Standard/
  Deep counts, scoring weights, smoothing, health threshold, RRF constant,
  retry/cooldown timings and `max_results = 100` bound are documented
  implementation choices without performance claims or regression-gate evidence.
  No formal assessed-query quality benchmark/latency comparison has been recorded
  yet; only functional fixtures and opt-in smoke tests exist.
- **CLI parsing:** search accepts flags before/after positional query by
  reordering; query tokens that begin with `-` require `--` or shell quoting
  standard to the parser. Full CLI/MCP/HTTP interface polish remains later
  milestone work.
- **Native CI qualification:** implementation commit `c480c20` passed all five
  required GitHub Actions jobs in
  [CI run 50794582743](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50794582743):
  Go module verification, gofmt, vet, build and tests on Ubuntu, Windows and
  macOS; race-enabled tests on Ubuntu; and `govulncheck@v1.11.0` with Go 1.27.5
  on Ubuntu (no vulnerabilities found). Cross-builds for Windows and macOS amd64
  also passed locally. The documentation-only follow-up commit is verified by a
  separate CI run reported with the qualification summary. No release
  qualification record or tag has been created; publication remains a later
  release step.
- **Not modified:** `planning-transcript.txt` (remains untracked and unchanged),
  existing milestone 1 baseline evidence/results, and all capabilities outside
  Search (Extract/Browse/Crawl remain `NOT_IMPLEMENTED` stubs).
