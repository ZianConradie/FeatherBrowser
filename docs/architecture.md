# Architecture

Milestones 1–6 provide the shared foundation, search, extraction, local
storage, browsing and crawling. See [Milestone 4 evidence](milestone4-report.md) and
[Milestone 3 limitations](milestone3-report.md). HTTP and MCP adapters share the public client.
Milestone 9 embeds a stripped copy of these capabilities into FeatherAgent
while preserving standalone FeatherBrowser independence; see
[FeatherAgent integration](#featheragent-integration).

## Module layout

```text
FeatherBrowser/
├── cmd/featherbrowser/       # CLI for shared capabilities
├── internal/
│   ├── config/               # Shared configuration model, TOML loading, precedence, validation
│   ├── security/             # Offline policy, private-network blocking, URL/TLS validation
│   ├── network/              # Shared bounded HTTP client (HTTP/1.1 and HTTP/2 via Go transport)
│   ├── search/               # Search providers, adaptive orchestration, RRF, URL normalization, TTL cache
│   ├── extract/              # Staged extraction/conversion pipeline, format parsers, strategies, renderers
│   ├── storage/              # Transactional SQLite cache, revisions and local FTS
│   ├── browser/              # HTTP and Chromium browser sessions
│   ├── crawl/                # Bounded crawling and scheduling
│   └── optimize/             # Skeleton for later character optimization work
├── pkg/featherbrowser/       # Public typed, context-aware Go library
├── benchmarks/               # Local deterministic foundation benchmarks
├── tests/                    # Black-box deterministic fixtures/smoke tests
├── docs/                     # Architecture, methodology, audits and reports
└── licenses/                 # Third-party license texts
```

Dependency direction: `cmd` and `pkg/featherbrowser` depend on shared
foundations (`internal/config`, `internal/security`, `internal/network`) and the
independent capability modules `internal/search` and `internal/extract`.
Capability modules stay independent behind shared foundations while interfaces
wrap the same core. `pkg/featherbrowser` is the primary intended integration
surface for FeatherAgent. Search provider adapters are isolated from
cache/ranking/CLI and communicate only through `search.Provider` and shared
`network.HTTPDoer`. Extraction fetches only through its `Fetcher` interface
(backed by shared `network.Client`) and keeps parsing, cleaning, strategy,
optimization and rendering stages independently replaceable.

## Configuration

Approved precedence is implemented in `internal/config.Load`:

1. Request/CLI overrides (`Overrides` or CLI flags)
2. Environment variables (`FEATHERBROWSER_*`)
3. Configuration file (TOML, optional; selected by `--config` or
   `FEATHERBROWSER_CONFIG`)
4. Built-in defaults

No configuration file is required. TOML uses `github.com/BurntSushi/toml`
v1.6.0 (MIT) with strict rejection of unknown keys, a 1 MiB file-size limit and
validation of all values. Supported environment overrides include:

```text
FEATHERBROWSER_CONFIG
FEATHERBROWSER_NETWORK_TIMEOUT
FEATHERBROWSER_NETWORK_MAX_RESPONSE_BYTES
FEATHERBROWSER_NETWORK_MAX_DECOMPRESSED_BYTES
FEATHERBROWSER_NETWORK_MAX_REDIRECTS
FEATHERBROWSER_NETWORK_MAX_CONCURRENT
FEATHERBROWSER_SECURITY_OFFLINE
FEATHERBROWSER_SECURITY_ALLOW_PRIVATE_NETWORK
FEATHERBROWSER_SECURITY_TLS_CA_FILE
FEATHERBROWSER_SEARCH_DEPTH
FEATHERBROWSER_SEARCH_MAX_RESULTS
FEATHERBROWSER_SEARCH_MODE
FEATHERBROWSER_SEARCH_CATEGORY
FEATHERBROWSER_EXTRACT_FORMAT
FEATHERBROWSER_EXTRACT_MAX_CHARS
FEATHERBROWSER_CACHE_ENABLED
FEATHERBROWSER_CACHE_TTL
FEATHERBROWSER_CACHE_DIR
FEATHERBROWSER_CACHE_MODE
FEATHERBROWSER_BROWSER_ENGINE
FEATHERBROWSER_BROWSER_HEADLESS
FEATHERBROWSER_LOGGING_LEVEL
```

Search config fields are `search.depth` (`quick|standard|deep`, default
`standard`), `search.max_results` (1–100, provisional default 10),
`search.mode` (`auto|selected|all`, default `auto`) and `search.category`
(default `general`). Providers are supplied per request/CLI or injected into the
engine rather than stored in config, keeping `Config` comparable and JSON/TOML
round-trippable. Defaults not approved in the transcript are provisional
implementation choices documented in `docs/milestone1-report.md` and
`docs/milestone2-report.md`; cache TTL default 24 hours is approved.

## Shared networking and security

`internal/security.Policy` and `internal/network.Client` enforce:

- **Offline enforcement:** offline mode rejects requests before DNS resolution,
  dialing or HTTP work, including intercepted browser-engine traffic and all
  provider HTTP traffic in search. Offline is enforced, not advisory.
- **Private-network protection:** loopback, private, link-local, multicast,
  unspecified, carrier-grade NAT, documentation, benchmarking and reserved
  ranges are blocked by default. Explicit `security.allow_private_network` (or
  `--allow-private-network`) is required for trusted local services; live
  providers are public and use the default blocked-private policy.
- **DNS-rebinding protection:** the dialer resolves destinations and validates
  every resolved address before connecting to a validated IP address.
- **TLS verification:** certificate verification is always enabled (TLS 1.2
  minimum); `security.tls_ca_file` adds trusted certificates to the system pool.
  There is no insecure-skip-verify switch.
- **Bounded requests:** per-request timeout, maximum downloaded bytes, maximum
  decompressed expansion, maximum redirects, per-host connection bounds and a
  global concurrency semaphore. Context cancellation propagates through waits,
  dialing, HTTP work and response reads.
- **Bounded retries and rate limits:** read-only requests are retried at most
  three times total on retryable statuses/transient timeouts with exponential
  backoff (200 ms base, 2 s cap); state-changing requests are never retried
  automatically. `Retry-After` (seconds or HTTP date) is honored up to 5 s. A
  bounded session-local per-domain cooldown reacts to 429/`Retry-After` signals
  with exponential penalty; longer cooldowns fail fast as `ErrRateLimited`.
  Retries/waits honor context cancellation. No proxy rotation or restriction
  evasion exists.
- **Safe redirects:** redirect targets are limited and validated to HTTP/HTTPS.
- **Response decoding:** gzip is decoded with an independent expansion limit;
  unsupported encodings and malformed gzip are rejected.
- **No proxy bypass:** proxy support is intentionally not enabled yet. When
  added, proxy connections must use the same validation policy.

Fetched content is treated as untrusted. No remote telemetry, analytics or
automatic crash reporting exists. Credentials/cookies/auth headers must never
appear in ordinary output or logs.

## Search capability

`internal/search` is independent behind shared networking/config:

- **Provider contract:** `Provider` (`Name`, `Categories`, `Search`),
  query-preserving `ProviderRequest`/`ProviderResponse`/`ProviderResult`, and
  classified `ProviderError` with stable codes/retryability.
- **Initial providers:** keyless read-only Wikipedia and Wikinews (MediaWiki
  Action API with compliant User-Agent), GitHub repository search (keyless
  unauthenticated endpoint, no code search), Stack Exchange/Stack Overflow
  search (keyless, attribution retained, HTML-cleaned body, 300-rune truncation),
  FreeSerp Global web search (keyless GET, provider identifier headers, bounded
  size) and Tavily Search in its documented keyless mode (`POST` with
  `X-Tavily-Access-Mode: keyless`, no bearer credential). Adapters share
  HTTP/JSON/HTML helpers only. Wikipedia/Wikinews require Wikimedia-compliant
  user agent; GitHub requires user agent; none require paid APIs, accounts or
  keys. Rate-limit responses are surfaced as retryable `RATE_LIMITED` and
  per-domain cooldowns fail fast with the same classification; retry attempts
  (if any) are performed only by the shared network client for safe read-only
  requests, never inside adapters.
- **Modes:** `auto` (default adaptive selection), `selected` (explicit provider
  list), and `all` (all category-eligible providers). Auto orders providers by
  locally collected availability/latency/quality score and health, starts with
  the depth preset initial count (Quick 1, Standard 2, Deep 3), expands one at a
  time only while unique results are below `max_results`, and avoids unhealthy
  providers while healthy alternatives exist. Provider calls run concurrently
  within `network.max_concurrent` and engine semaphore bounds; cancellation
  propagates and returns context errors.
- **Aggregation/dedup:** deterministic reciprocal rank fusion with `k = 60`;
  ordering by score, best rank, canonical URL, title and provider; canonical URL
  normalization removes fragments, default ports, tracking parameters, query
  ordering differences and trailing slashes (except root), and strips `www.`
  only for the canonical key. Results retain provider attribution (`Provider`
  primary + `Providers` list) and score. Invalid/userinfo URLs are rejected.
  No page content dedup until retrieval/extraction.
- **Categories:** `general`, `news`, `code`, `repositories`, `docs`,
  `documentation`, `academic`, `images`, `video` are accepted request values;
  category-aware provider eligibility is enforced. Images/video currently have
  no provider and return `NO_PROVIDER` rather than false support. Wikipedia/
  Wikinews/GitHub/Stack Exchange/FreeSerp/Tavily mappings are documented in
  `docs/milestone2-report.md`.
- **Cache:** exact request identities include query, mode, category, depth,
  result count and providers. Successful non-partial responses use the shared
  store, default TTL 24h. Force refresh bypasses the cache. Offline hits may be
  expired and are marked stale; offline misses never invoke providers.
- **Networking:** shared client applies timeouts, byte/decompression/redirect/
  concurrency limits, offline/private-network blocking, bounded retries for safe
  read-only requests (max 3 attempts, 200 ms base backoff capped at 2 s;
  state-changing requests never auto-retried), Retry-After handling capped at
  5 s, and a session-local adaptive per-domain cooldown after 429/Retry-After
  signals (500 ms base doubling to 30 s, bounded to 256 hosts, fail fast with
  `ErrRateLimited` beyond the 5 s wait). Stack Exchange API `backoff` is also
  honored. No proxy rotation/evasion is implemented.
- **Output model:** compact plain CLI output (rank/title, URL, description,
  optional source attribution); structured JSON response includes query, mode,
  category, depth, max_results, results with rank/url/title/description/
  provider(s)/score, partial flag, UTC `retrieved_at`, `cache_status` and
  per-provider status/error codes/durations. Query is never rewritten or
  expanded.

## Extraction capability

`internal/extract` implements the approved staged pipeline
`fetch → parse → clean → extract → normalize → optimize → render`:

- **Fetch:** `Fetcher` abstraction; the storage-aware fetcher wraps the shared bounded
  `internal/network.Client`, so offline mode, private-network blocking, TLS
  verification, timeouts, byte/decompression/redirect/concurrency limits,
  retries, Retry-After and per-domain limits apply unchanged. Non-2xx responses
  become `HTTPStatusError` wrapping `ErrHTTPStatus` (retryable flag for 429/5xx).
- **Format detection and parsing:** `detectFormat` uses content type, URL
  extension, bounded magic/sniffing and ZIP OOXML sniffing. `FormatParser`
  implementations cover HTML (`golang.org/x/net/html` HTML5 parsing plus charset
  decoding), plain text, Markdown, JSON, XML/RSS/Atom, CSV, PDF
  (`github.com/ledongthuc/pdf`), DOCX and PPTX (`archive/zip` + `encoding/xml`).
  Each parser has explicit bounds and returns sentinel `ErrParse` for malformed
  input; office/PDF parsers recover panics as `ErrParse`.
- **Cleaning:** `Cleaner` receives the parsed document. `DefaultCleaner` removes
  scripts/styles/noscript/template/iframe/media/embedded elements, hidden nodes
  (`hidden`, `aria-hidden=true`, `display:none`, `visibility:hidden`, hidden
  inputs), navigation, footers outside content containers, ads/cookie/modal/
  social/sidebar/related noise, and comments by default. `--include-comments`
  and `--include-navigation` opt back into those regions; comments are never
  mixed into default article output.
- **Strategies:** `Strategy` implementations score parsed documents from
  structural signals and select an extraction container:
  `ArticleStrategy` (articles/readability), `DocsStrategy` (documentation/code/
  reference structure), `ForumStrategy` (threads/posts/answers),
  `FullStrategy` (explicit full mode, body content after cleaning) and
  `GenericStrategy` fallback. Selection is deterministic with fixed tie-break
  order and exposed via diagnostics `method`.
- **Normalized model:** blocks cover headings, paragraphs, lists (nested items,
  ordered/unordered), tables (header flag and rows), code (language), quotes,
  images (URL, alt text, title) and explicit omission markers. Sections are
  derived from headings (pre-heading content forms `Overview`), with stable
  IDs `sec_<hash>` and inclusive/exclusive block ranges. Document IDs
  `doc_<hash>` derive from the normalized final URL (fragment-insensitive) and
  revisions `rev_<hash>` from raw response bytes.
- **Output formats:** Markdown (default), plain text, JSON and clean semantic
  HTML `<article>` output. Raw mode returns original response bytes (UTF-8 text
  or base64 for binary) and overrides conversion. JSON output carries document
  metadata and Markdown `content`; HTML output is a sanitized rendered article
  fragment (not the original page markup; use `--mode raw` for source bytes).
- **Modes:** `raw` (original response, still budget-bounded), `full` (all cleaned
  body content), `main` (default strategy-selected content), and `focused`
  (deterministic lexical section scoring with previous-section context and no
  model/query rewriting; unspecified mode becomes focused when a non-empty
  `query` is supplied; explicit focused requires a query). Focused selections
  keep source wording unchanged and emit explicit `[... section omitted ...]`
  markers and omission metadata for excluded sections. Selected sections that do
  not match are omitted with markers; explicit section filters are reflected in
  metadata without inserting focused markers.
- **Character budgets:** `MaxChars` is a maximum Unicode code point count of the
  final rendered `Content` (not bytes or model tokens). Selection drops
  selected sections first (lowest relevance then later section in focused mode;
  last section otherwise), then keeps whole blocks from the start of the
  remaining section and splits oversized blocks/pages where possible. Omitted
  ranges are marked in output and recorded in `Response.Omissions`; diagnostics
  set `truncated_by_budget`. JSON output is never truncated into invalid JSON
  (tiny budgets below the minimal JSON wrapper return `ErrInvalidBudget`); HTML
  fallback may be an empty fragment. Budget fitting never paraphrases source text.
- **Pagination and sections:** `Page >= 1` returns character-bounded pages
  (1-based, cap 1000 pages; out-of-range/negative values return `ErrInvalidPage`)
  derived from selected blocks; `Page=0` returns one budget-optimized response.
  `Sections` may request specific stable section IDs (unknown IDs return
  `ErrUnknownSection`), emitted in document order. Oversized single blocks
  (text, lists, tables, sections) are split across pages.
- **Provenance and diagnostics:** responses retain requested URL, final URL,
  document ID, revision, title, author, publication date when present, UTC
  retrieval timestamp, source format, output format/mode, section metadata,
  omission list, page/total pages and character size. Optional diagnostics are
  omitted by default and include original bytes, extracted/output characters,
  budget, strategy method, source format, block/section counts, budget
  truncation flag, query match flag, browser/cache flags, fetch/parse/
  total durations, raw encoding and warnings. No authentication material is
  exposed by extraction; fetched content (including prompt-injection-like text)
  is treated as untrusted data and emitted only as escaped/Markdown content.

Known Milestone 3 extraction limitations are recorded in
`docs/milestone3-report.md`: no browser/JS rendering, no OCR for scanned PDFs,
no legacy binary `.doc`/`.ppt` or ODT support, no embedded-object/media binary
extraction, and PDF parser resource isolation is not guaranteed.

## Interfaces

- CLI: `featherbrowser search`, `extract`, `cache`, `config`, `doctor`, `version` are
  functional, including browse, session, crawl, serve, MCP and batch.
  Search flags: `--mode`, `--providers`, `--category`, `--depth`,
  `--max-results`, `--force-refresh`, `--attribution`, `--json` plus common
  flags (`--config`, `--offline`, `--allow-private-network`, `--timeout`,
  byte/redirect/concurrency limits, `--tls-ca-file`, `--log-level`, `--help`).
  Extract flags: `--format markdown|plain|json|html`, `--mode
  raw|full|main|focused`, `--query TEXT`, `--max-chars N`, `--page N`,
  `--section ID` (repeatable), `--include-comments`, `--include-navigation`,
  `--diagnostics`, `--json` plus common flags. Flags may appear before or after
  the query/URL. Results go to stdout; errors, partial warnings and diagnostics
  go to stderr (plain `extract --diagnostics` writes diagnostics JSON to stderr
  and content to stdout; `--json` returns the full response envelope on
  stdout). Exit codes: 0 success, 1 operation failure, 2 usage/invalid argument,
  3 not implemented. See `docs/cli-reference.md`.
- Public Go library: `featherbrowser.New(config)` (default keyless providers),
  `NewWithSearchProviders(config, providers)` (nil = defaults, non-nil empty =
  none), `Config` (exported section aliases and `Duration`), `LoadConfig`,
  `Doctor`, `Search` plus search/provider types and stats (`SearchRequest`,
  `SearchResult`, `SearchResponse`, `ProviderStatus`, `ProviderRequest`,
  `ProviderResult`, `ProviderResponse`, `ProviderStats`, `SearchProvider`,
  `ProviderError`, `NewProviderError`, `Client.SearchProviderStats`).
  Extraction exposes `ExtractRequest`, `ExtractResponse`, `ExtractSection`,
  `ExtractOmission`, `ExtractDiagnostics`, mode/format constants and
  `Client.Extract(ctx, request)` using the same pipeline and shared network
  client. Browse exposes typed sessions and operations through the same
  browser core as the CLI. Crawl uses the same shared core through typed jobs.
  See `docs/go-api-reference.md`.
- Structured errors expose JSON fields `error` (stable code), `message` and
  `retryable`, and unwrap causes. Current codes include `INVALID_ARGUMENT`,
  `INVALID_CONFIG`, `CONFIG_READ_ERROR`, `UNKNOWN_COMMAND`, `NOT_IMPLEMENTED`,
  `CANCELED`, `TIMEOUT`, `NO_PROVIDER`, `SEARCH_FAILED`, `SERIALIZATION_ERROR`,
  `UNSUPPORTED_FORMAT`, `PARSE_ERROR`, `HTTP_ERROR`, `RESPONSE_TOO_LARGE`,
  `DECOMPRESSED_TOO_LARGE`, `UNSUPPORTED_ENCODING`, `RATE_LIMITED`,
  `TOO_MANY_REDIRECTS`, `INVALID_REDIRECT`, `OFFLINE`,
  `PRIVATE_NETWORK_BLOCKED`, `NETWORK_ERROR` and `INTERNAL_ERROR`; provider
  statuses expose codes such as `RATE_LIMITED`, `HTTP_ERROR`, `TIMEOUT`,
  `CANCELED`, `PROVIDER_UNAVAILABLE`, `PROVIDER_ERROR`,
  `INVALID_PROVIDER_RESPONSE` and `UNSUPPORTED_CATEGORY`.

## Shared storage

`internal/storage` uses SQLite transactions, a versioned schema, FTS5
and compressed, checksummed payloads. Schema v2 prevents older in-flight writes
from undoing a clear or no-store invalidation. One process-local connection serializes
operations, while SQLite WAL coordinates local processes. A separate anchored
in-memory database holds private requests and authorization-specific entries.
Private mode keeps all storage in memory. Stateless mode and disabled caching
bypass storage. The library defaults to memory when no directory is specified;
the CLI uses the user cache directory. Existing Milestone 2 JSON cache files
are left untouched and are not imported.

Extraction validates cached HTTP responses using ETag and Last-Modified when
available, and otherwise observes the configured TTL and supported cache
controls. Responses marked no-store, private on a public request, or varying
on unsupported headers are not indexed. Document revisions contain cleaned
full plain text and provenance. Search uses FTS5 literal terms and returns
bounded excerpts. Revision retention and LRU eviction run in the same
transaction as writes. Explicit recall returns complete indexed text.
Offline extraction reads cached source data and marks it potentially stale.
Offline HTTP browsing uses cached sources and marks stale responses. Chromium
startup is refused offline, so it cannot initiate browser traffic.

Chromium controlled tabs disable their HTTP cache and bypass service workers.
CDP Fetch interception brokers HTTP(S) through the shared network client, with
connection-time address checks. A rejecting proxy and browser flags provide
defense in depth for traffic outside interception. These controls do not
provide an OS network sandbox. Explicit POST approval requires an exact
same-origin destination, one tab and a short-lived one-use grant. Page scripts
can still choose the body of a matching request. See [browser usage](browser-usage.md).

Limits apply to logical entries, payloads, expansion and database pages.
SQLite WAL, indexes, free pages and filesystem overhead can exceed the logical
quota. Clear removes logical records, including private records in that client.
It does not promise secure erasure from disk, backups or other processes.
Use a local filesystem with working SQLite locking. A corrupt database is
reported without automatic deletion. Back it up before manually moving it
and its SQLite sidecars aside.

## Intentionally not implemented yet

Proxy support, persistent adaptive
statistics, image/video search providers, OCR and legacy binary Office
formats remain future work. PDF parsing retains the resource-exhaustion
limitation documented in [Milestone 3](milestone3-report.md).

## Browsing

The browser package exposes HTTP and optional Chromium sessions through the
same public client and CLI. Automatic selection uses HTTP; it never escalates
after an access denial. Chromium requests intercepted through CDP Fetch are
fulfilled by the shared bounded network client, which resolves and validates
addresses when dialing. Redirects are checked individually. A rejecting proxy,
DNS rules, disabled QUIC and WebRTC UDP restrictions provide additional
defense when a target is not intercepted. Popups are closed, downloads are
denied inside Chromium, and explicit downloads use the shared client.

These controls do not constitute an OS network sandbox. Browser bugs,
unintercepted protocols and future Chromium changes may require external
process-level egress controls. See the [browser guide](browser-usage.md) for
session, authorization and resource boundaries.

## Crawling

The crawl core owns a cancellable job, a bounded frontier, normalized visited
URLs, per-origin robots policies and pacing, request/byte budgets, and a compact
provenance index. BFS and relevance use bounded concurrent batches. DFS
dispatches one page at a time so descendants are discovered before siblings.
Relevance uses the supplied query and link labels without query rewriting.

Every HTTP redirect and browser-originated request goes through the crawl
scope/robots gate and the shared network client. The latter validates resolved
addresses at connection time. Robots retrieval is restricted to the same
origin. A separately installed Chromium is optional and uses a new isolated
session per page. The browser broker rejects non-GET traffic. These controls
are application-level and do not guarantee OS-level isolation.

Sitemaps are bounded XML documents, with DTDs rejected. Canonical hints are
recorded without trusting them to replace distinct content. Identical response
bodies are deduplicated after retrieval. Extraction and indexing use the
existing pipeline and storage generation checks. Private and noindex responses
are not indexed. Jobs are held in memory and pause/resume within the process.
See [crawl usage](crawl-usage.md) for limits and interface examples.


## Interface adapters

The public client owns capability execution. The CLI calls its typed methods;
`pkg/featherbrowser/interfaces` decodes bounded JSON and calls the same
methods for HTTP and MCP. HTTP uses loopback checks, optional bearer
authentication and TLS for non-loopback CLI listeners. Its bounded session
and crawl registries are process-local and close with the handler. Remote
callers cannot choose executable or profile paths. MCP uses newline-delimited
JSON-RPC over stdio, with per-call cancellation and bounded concurrency and
invocation rate. The Go batch helper preserves input order and reports
per-item errors with optional serialized progress. See [interfaces](interfaces.md).

## FeatherAgent integration

FeatherAgent v0.7.0 is a separate consumer, not a bundled feature of the
standalone product. At the qualified base commit
`9ec6349e716a1b5a1adfb219870771b936076278`, its repository embeds a
stripped copy of the production Go packages from this repository under
`internal/featherbrowser/`:

- public client files (`pkg/featherbrowser`: batch, browser, client, crawl,
  storage),
- shared foundations (`internal/config`, `internal/security`, `internal/network`),
- capability modules (`internal/search`, `internal/extract`, `internal/storage`,
  `internal/browser`, `internal/crawl`) and the `internal/optimize` extension
  point skeleton.

Import paths are rewritten to the FeatherAgent module path. Upstream tests,
fixtures, CLI entry points, HTTP/MCP adapters and documentation are stripped;
upstream license/notices/license texts are retained. Only two copied files
differ beyond import rewrites: `client.go` exposes provider names and cache
status constants for capability/output wrappers, and `search/provider_http.go`
changes the consumer User-Agent while retaining FeatherBrowser attribution.
Exact provenance and the update procedure are recorded in FeatherAgent
`internal/featherbrowser/UPSTREAM.md`.

FeatherAgent's wrappers (`internal/tools/featherbrowser*.go` and
`internal/runtimebuild/featherbrowser.go`) expose distinct `web_search`,
`web_extract`, `web_fetch`, `web_browse`, `web_crawl`, `web_recall` and
`web_capabilities` tools through the agent tool registry. Typed inputs and
structured/compact outputs wrap the same core client; cancellation propagates
from FeatherAgent's turn context, and per-runtime registries bound browser
sessions, background crawl jobs and screenshots. Embedded state defaults to
`<FEATHERAGENT_CONFIG_HOME>/featheragent/featherbrowser/` (with configurable
`web.cache_dir` and persistent/private/stateless modes); standalone
FeatherBrowser configuration and caches are not read or modified by the
embedded runtime. FeatherAgent's permission evaluator classifies side-effecting
browser actions (`click`/`type`/`select`) and `web_recall clear` as requiring
approval, while embedded FeatherBrowser still enforces its own URL, SSRF,
DNS-rebinding, offline, TLS and resource limits.

The legacy DDGS bridge/provisioning files and `web.provider: ddgs` label remain
in FeatherAgent for compatibility, but the integrated runtime uses the embedded
backend. The choice was supported by local comparative observations (same
fixtures and two live search queries) recorded in the
[Milestone 9 report](milestone9-report.md): FeatherBrowser produced directly
usable URLs, explicit partial/provider status, provenance and PDF/Office
conversion, while DDGS/trafilatura often returned opaque redirect URLs, retained
comments noise in default extraction and failed on the PDF fixture. This is a
narrow observation, not a claim of uniformly better search relevance.

## Measured optimization

HTML link statistics count Unicode text without materializing each link's
text. The fallback preserves behavior for invalid UTF-8. Search cache entries
remain immutable and callers receive independent copies, cloned outside the
cache lock. Character budgeting stays in the extraction pipeline. The
`internal/optimize` package remains an extension point. See the
[qualification report](milestone8-report.md) and
[benchmark methodology](benchmark-methodology.md).
