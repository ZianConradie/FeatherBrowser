# Tests

Normal automated tests must be deterministic and must not depend on live
websites or external providers. Use recorded fixtures, local `httptest`
servers, mocks and in-process data. Live-provider/network checks must be a
separate opt-in suite (not added yet).

## Current deterministic test coverage

- `internal/config`: defaults, TOML parsing, strict unknown-key/table
  rejection, precedence request/CLI > environment > configuration file >
  defaults for every field, malformed input, file-size limit, JSON round-trip
  and fuzz seeds.
- `internal/security`: private/special-use IP classification including reserved
  IPv4/IPv6 ranges, URL validation and normalization, offline check, TLS
  verification/custom CA and CA size limit, cancellation and dial policy, with
  URL fuzzing.
- `internal/network`: local-server success/non-2xx, offline no-request proof,
  private-network blocking, TLS verification/custom CA, response and
  decompression limits (including MaxInt64 boundary), encoding handling, empty
  bodies, redirect limits/validation, cancellation, timeouts including queued
  concurrency waits, concurrency limit, malformed requests and idle connection
  cleanup.
- `pkg/featherbrowser`: public typed API including section/duration aliases,
  context cancellation, structured load/client errors and doctor report.
- `cmd/featherbrowser`: CLI precedence, all common flags, JSON/TOML config
  output, structured errors (including JSON flag-parse errors), doctor and
  not-implemented stubs.
- `tests`: black-box fixture-based precedence and public client smoke test.

Fuzz targets run their seed corpora during normal `go test` runs. Additional
fuzzing can be run explicitly, for example:

```sh
go test -fuzz FuzzParseTOML ./internal/config
go test -fuzz FuzzValidateURL ./internal/security
```

When adding features, add tests for success, malformed/untrusted input,
partial failure, cancellation, limits, offline behavior and cleanup relevant to
the change. Browser-engine changes must use shared compatibility pages, and
extraction/search quality changes must use manually verified examples and
assessed queries.
