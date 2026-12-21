# Tests

Normal automated tests must be deterministic and must not depend on live
websites or external providers. Use recorded fixtures, local `httptest`
servers, mocks and in-process data. Live-provider/network checks are separate and
explicitly opt-in.

## Current deterministic test coverage

- `internal/config`: defaults (including search mode/category), TOML parsing,
  strict unknown-key/table rejection, precedence request/CLI > environment >
  configuration file > defaults for every field, malformed input/validation,
  max-results bound, file-size limit, JSON round-trip/comparability and fuzz
  seeds.
- `internal/security`: private/special-use IP classification including reserved
  IPv4/IPv6 ranges, URL validation and normalization, offline check, TLS
  verification/custom CA and CA size limit, cancellation and dial policy, with
  URL fuzzing.
- `internal/network`: local-server success/non-2xx, offline no-request proof,
  private-network blocking, TLS verification/custom CA, response and
  decompression limits (including MaxInt64 boundary), encoding handling, empty
  bodies, redirect limits/validation, cancellation, timeouts including queued
  concurrency waits, concurrency limit, malformed requests and idle connection
  cleanup; bounded retries (GET/read-only POST vs state-changing POST),
  Retry-After seconds/date/huge/invalid handling, cancellation during backoff,
  and bounded adaptive per-domain cooldown (adaptation, reset, state bound,
  fail-fast and cancellation).
- `internal/search`: provider contract and default provider names/categories
  (Wikipedia, Wikinews, GitHub, Stack Exchange, FreeSerp, Tavily);
  selected/all/auto modes; category eligibility and preservation; Quick/Standard/
  Deep presets and adaptive expansion; local reliability/health statistics;
  concurrent provider execution; partial success marked/uncached; all-failed
  retryable/non-retryable errors; cancellation and deadline; query length/UTF-8
  bounds and query unchanged regression; deterministic RRF ranking/ties/dedup/
  attribution; URL canonicalization/tracking/error cases and stability fuzzing;
  exact-request cache hit/miss/bypass/disabled, TTL boundary expiry, changed
  parameter identity, force-refresh refresh, timestamp preservation, defensive
  cloning and bounded deterministic eviction; persistent disk cache across
  engines/processes, request isolation, expiry, corruption/invalid-record
  rejection, sanitization bounds, entry/byte pruning, stale temp cleanup and
  concurrent shared-directory access; local `httptest` provider fixtures for all
  six providers covering exact query/headers/body/topic/mapping/HTML cleanup/
  Unicode truncation, malformed JSON, API errors, HTTP error/rate-limit
  classification, Stack Exchange `backoff`, cancellation and offline no-request
  proof; aggregation and disk-record fuzzing.
- `pkg/featherbrowser`: public typed API including section/duration aliases,
  default and injected search providers, custom provider stats, stable search
  error codes and cancellation, structured load/client errors and doctor report.
- `cmd/featherbrowser`: CLI precedence, all common flags, JSON/TOML config
  output, structured errors (including JSON flag-parse errors), doctor,
  not-implemented later stubs, and functional `search` command (injected
  providers): modes/providers, category/depth/max-results, attribution,
  compact/JSON output, partial plain warnings, force-refresh, flag/query
  interleaving, unchanged query, help, invalid arguments, no-provider,
  structured exit codes, persistent cache across separate CLI invocations
  (hit/miss/expiry/isolation/force/offline) and concurrent invocations sharing
  one cache directory.
- `tests`: black-box fixture-based precedence and public client smoke test with
  a deterministic provider.

Fuzz targets run their seed corpora during normal `go test` runs. Additional
fuzzing can be run explicitly, for example:

```sh
go test -fuzz FuzzParseTOML ./internal/config
go test -fuzz FuzzValidateURL ./internal/security
go test -fuzz FuzzCanonicalizeURL ./internal/search
go test -fuzz FuzzAggregateResults ./internal/search
go test -fuzz FuzzDecodeDiskCacheRecord ./internal/search
```

## Opt-in live provider suite

Live provider tests are excluded from ordinary runs by the `live` build tag and
additionally require `FEATHERBROWSER_LIVE_TESTS=1`. They are smoke checks for the
real Wikipedia, Wikinews, GitHub, Stack Exchange, FreeSerp and Tavily keyless
endpoints, not deterministic CI gates; live services may rate-limit or change
independently (the Tavily keyless endpoint is IP-rate-limited and the test
accepts a correctly surfaced `RATE_LIMITED` response). Run explicitly:

```sh
FEATHERBROWSER_LIVE_TESTS=1 go test -tags=live ./internal/search -run TestLive -v -count=1
```

Without the environment variable the tests skip even when built with `-tags=live`.

When adding features, add tests for success, malformed/untrusted input,
partial failure, cancellation, limits, offline behavior and cleanup relevant to
the change. Browser-engine changes must use shared compatibility pages, and
extraction/search quality changes must use manually verified examples and
assessed queries.
