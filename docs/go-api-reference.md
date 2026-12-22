# Go API reference

Status: Milestone 7 implementation. Import path:

```go
import "github.com/ZianConradie/FeatherBrowser/pkg/featherbrowser"
```

The public package is a typed, context-aware wrapper over the shared core used
by the CLI. Search, extraction, browsing and crawling are implemented.
See the [crawl guide](crawl-usage.md) and [browser guide](browser-usage.md)
for their APIs.

## Client lifecycle and configuration

```go
cfg := featherbrowser.DefaultConfig()
cfg.Extract.Format = featherbrowser.ExtractFormatMarkdown
cfg.Extract.MaxChars = 12000
client, err := featherbrowser.New(cfg) // or NewWithSearchProviders(cfg, providers)
defer client.Close()
```

- `DefaultConfig() Config` returns default configuration.
- `LoadConfig(LoadOptions) (Config, error)` loads TOML/environment overrides
  with precedence request/CLI > environment > file > defaults and returns
  structured errors (`CONFIG_READ_ERROR`, `INVALID_CONFIG`).
- `New(cfg)` and `NewWithSearchProviders(cfg, providers)` validate config and
  shared security/network foundations. A nil provider slice selects default
  keyless providers; a non-nil empty slice selects none.
- `Client.Config() Config` returns effective configuration.
- `Client.Close() error` releases shared resources.
- `Client.Doctor(ctx) (DoctorReport, error)` reports foundation readiness and
  capability status.

`Config` aliases `internal/config.Config`; extracted-related fields are
`cfg.Extract.Format` (`markdown|plain|json|html`) and `cfg.Extract.MaxChars`
(Unicode code point budget). `Duration`, `LoadOptions`, `Overrides` and section
types are exported aliases.

## Extraction

```go
response, err := client.Extract(ctx, featherbrowser.ExtractRequest{
    URL:               "https://example.com/docs",
    Query:             "configuration variables", // implies focused unless Mode set
    Format:            featherbrowser.ExtractFormatMarkdown,
    Mode:              featherbrowser.ExtractModeMain,
    MaxChars:          4000,
    Page:              0,
    Sections:          []string{"sec_abc123def4"},
    IncludeComments:   false,
    IncludeNavigation: false,
    Diagnostics:       true,
})
```

`Extract` validates the context (nil context and canceled contexts are
structured errors), fetches through the shared bounded network client, and runs
the deterministic staged pipeline. Context cancellation/deadline is honored
through fetch/parse/clean/extract/optimize/render.

### `ExtractRequest`

| Field | JSON | Meaning |
|---|---|---|
| `URL` | `url` | Required HTTP/HTTPS URL. |
| `Query` | `query` | Optional focus query; never rewritten. Non-empty query with omitted `Mode` selects `focused`. |
| `Format` | `format` | `ExtractFormatMarkdown` (default/config), `ExtractFormatPlain`, `ExtractFormatJSON`, `ExtractFormatHTML`. |
| `Mode` | `mode` | `ExtractModeMain` (default when no query is supplied), `ExtractModeFocused`, `ExtractModeFull`, `ExtractModeRaw`. |
| `MaxChars` | `max_chars` | Positive maximum Unicode code points of final `Content`; 0 uses configured default. |
| `Page` | `page` | 0 = optimized single response; >=1 = 1-based character-bounded page. Negative/out-of-range returns invalid argument. |
| `Sections` | `sections` | Optional stable section IDs to retrieve; unknown ID returns invalid argument. |
| `IncludeComments` | `include_comments` | Include comment regions (excluded by default). |
| `IncludeNavigation` | `include_navigation` | Include navigation regions (excluded by default). |
| `Diagnostics` | `diagnostics` | Attach optional diagnostics (omitted by default). |

### `ExtractResponse`

`URL`, `FinalURL`, `DocumentID` (`doc_` hash of normalized final URL),
`Revision` (`rev_` hash of raw response bytes), `Title`, `Author`,
`PublishedAt`, `RetrievedAt` (UTC), `SourceFormat`, `Format`, `Mode`,
`Content`, `Omitted`, `Omissions`, `Sections`, `Page`, `TotalPages`,
`Diagnostics`, `CharacterSize`.

- `ExtractSection`: `ID`, `Index`, `Title`, `Level`, `StartBlock` (inclusive),
  `EndBlock` (exclusive), `Chars`, `Omitted`.
- `ExtractOmission`: `SectionID`, `Title`, `Reason` (`budget`, `not-relevant`,
  `section-not-requested`, `block-limit`, `parser-limit`, `partial-content`),
  `Chars`, `Partial`.
- `ExtractDiagnostics`: `OriginalBytes`, `ExtractedChars`, `OutputChars`,
  `MaxChars`, `Method` (strategy/format/raw name), `SourceFormat`,
  `BlocksTotal`, `BlocksIncluded`, `SectionsTotal`, `SectionsIncluded`,
  `SectionsOmitted`, `TruncatedByBudget`, `QueryMatched`, `BrowserUsed`,
  `CacheHit`, `RawEncoding`, `FetchDurationMS`, `ParseDurationMS`,
  `TotalDurationMS`, `Page`, `TotalPages`, `Warnings`.

Mode constants: `ExtractModeRaw`, `ExtractModeFull`, `ExtractModeMain`,
`ExtractModeFocused`. Format constants: `ExtractFormatMarkdown`,
`ExtractFormatPlain`, `ExtractFormatJSON`, `ExtractFormatHTML`.

Behavior notes:

- Raw mode returns original response bytes as UTF-8 text (or base64 for binary)
  and still enforces `MaxChars` by truncating with an omission marker. Raw mode bypasses format rendering.
- Focused mode is deterministic lexical section scoring with previous-section
  context, explicit omission markers and no paraphrasing or query rewriting.
  Explicit `Mode: ExtractModeFocused` requires a non-empty `Query`.
- Budget selection drops sections/blocks as documented in
  `docs/architecture.md`; successful responses never exceed `MaxChars` runes.
- JSON format remains valid JSON (tiny budgets below minimal wrapper return
  `INVALID_ARGUMENT`); HTML format is semantic `<article>` markup, or an empty fragment when the budget cannot fit it.
- Internal stage interfaces (`extract.Fetcher`, `FormatParser`, `Cleaner`,
  `Strategy`, `Optimizer`, `Renderer`) are exported from `internal/extract` for
  current in-repository use/testing; they are not part of the public package's
  stability promise pre-1.0. Stage replacement is tested in
  `internal/extract`.

## Search

`Client.Search(ctx, SearchRequest)` accepts `Query`, `Mode`, `Providers`,
`Category`, `Depth`, `MaxResults` and `ForceRefresh`. Query is passed unchanged.
`SearchResponse` includes `Results` (`SearchResult`: `Rank`, `Title`, `URL`,
`Description`, `Provider`, `Providers`, `Score`), `Providers` statuses,
`Partial`, `CacheStatus`, `RetrievedAt` and metadata. `Client.SearchProviderStats()`
returns local adaptive statistics. Custom providers implement `SearchProvider`
and can return `ProviderError` via `NewProviderError`.

## Structured errors

`Error` has JSON fields `error` (stable code), `message`, `retryable`, and
unwraps causes for `errors.Is/As`. Extraction error mapping includes:

| Code | Meaning |
|---|---|
| `INVALID_ARGUMENT` | Invalid request/mode/format/budget/section/page/URL or unknown section/out-of-range page. |
| `UNSUPPORTED_FORMAT` | Binary/unknown input format or unsupported output format. |
| `PARSE_ERROR` | Malformed JSON/XML/CSV/PDF/DOCX/PPTX or parser bound failure. |
| `HTTP_ERROR` | Non-2xx fetch response (`retryable` for 429/5xx). |
| `OFFLINE` | Offline mode blocked the request. |
| `PRIVATE_NETWORK_BLOCKED` | Private/loopback destination blocked without explicit allowance. |
| `RESPONSE_TOO_LARGE`, `DECOMPRESSED_TOO_LARGE`, `UNSUPPORTED_ENCODING` | Shared network bounds/encoding errors. |
| `RATE_LIMITED`, `TOO_MANY_REDIRECTS`, `INVALID_REDIRECT`, `NETWORK_ERROR` | Shared network transport/limit errors. |
| `TIMEOUT`, `CANCELED` | Context deadline/cancellation. |
| `SERIALIZATION_ERROR`, `INTERNAL_ERROR` | Response serialization/unexpected internal failure. |

Search/config/CLI add `NO_PROVIDER`, `SEARCH_FAILED`, `INVALID_CONFIG`,
`CONFIG_READ_ERROR`, `UNKNOWN_COMMAND`, `NOT_IMPLEMENTED`.

## Cancellation and security

All operations require a non-nil context and honor cancellation/deadlines.
Shared networking enforces offline mode, private-network blocking, TLS
verification, timeouts, byte/decompression/redirect/concurrency limits, bounded
read-only retries, Retry-After and per-domain rate-limit cooldowns. Fetched and
parsed content is untrusted; no credentials/cookies/auth headers are emitted by
extraction, and no telemetry or remote services are required.

## Local storage

Config.Cache controls storage. The Go library uses client-local memory
unless Cache.Dir is set. Cache.Mode="private" ignores the directory;
"stateless" disables storage. Cache.Enabled=false also disables it.
MaxBytes, MaxEntries and Revisions bound logical storage and revision
retention. Zero limits select defaults.

ExtractRequest.Private keeps a request in client-local memory.
ExtractRequest.Authorization sends an authorization header only to the
original origin and automatically selects private memory. It is excluded
from JSON serialization. Do not put credentials in URLs. Private documents
are not exposed through the shared recall/search APIs.

ExtractResponse.CacheStatus reports miss, hit, validated, offline or disabled.
Offline hits set Stale. StorageStatus reports indexed, private, disabled,
not_cacheable or not_indexed. Indexing is best effort and limited to one
million Unicode code points per document. The original extraction result
remains available when indexing fails.

Context-aware methods include CacheStats(ctx), ClearCache(ctx, expiredOnly),
LocalSearch(ctx, query, limit), Recall(ctx, documentID, revision),
Revisions(ctx, documentID) and DiffDocuments(ctx, documentID, from, to).
An empty recall revision selects the most recently observed revision.
Diff requires two known revisions and returns the contiguous changed line
ranges, which can include unchanged lines between changes. Storage failures
use STORAGE_ERROR, STORAGE_NOT_FOUND or STORAGE_LIMIT.


## Batch and transport adapters

`Batch(ctx, inputs, BatchOptions{Workers: 4, Progress: callback}, fn)`
runs a typed function with bounded concurrency. It returns
`[]BatchItem[T]` in input order, including structured per-item errors and
nonzero partial results. The optional callback receives completed and total
counts and is serialized.

The package `pkg/featherbrowser/interfaces` exposes
`NewHTTPHandler(client, HTTPOptions)` and `ServeMCP(ctx, client, reader, writer)`.
Close the HTTP handler before closing the client. See [interface guide](interfaces.md)
for wire schemas, authentication and lifecycle details.
