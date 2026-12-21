# Milestone 1 — Foundation implementation report

Date: 2026-12-21
Implementation commit: `aea7c1e` (initial foundation)
CI repair/qualification commit: `fda7518`
Audit: independent implementation audit completed 2026-12-21 (local Linux/amd64)
Native qualification: GitHub Actions run 50770431496, all required jobs successful
on Linux, Windows and macOS

Status: **implemented, audited and natively qualified on Linux, Windows and
macOS.** No tag or release was made. The planning transcript was not modified
and remains untracked/unchanged. No Milestone 2 or later capability behavior was
added.

## Implemented deliverables

### Modular Go project architecture

- Go module `github.com/ZianConradie/FeatherBrowser`, language version Go 1.24.0.
- Layout: `cmd/featherbrowser`, `internal/{config,security,network,search,extract,
  storage,browser,crawl,optimize}`, `pkg/featherbrowser`, `benchmarks`, `tests`,
  `docs`, `licenses`.
- Capability packages for later milestones are empty documented skeletons only;
  no subsequent milestone behavior was implemented.
- One direct third-party dependency (`github.com/BurntSushi/toml v1.6.0`) is
  retained because strict TOML decoding/unknown-key reporting is required.

### Shared configuration system

- Approved precedence implemented in `internal/config.Load`:
  request/CLI overrides > `FEATHERBROWSER_*` environment > TOML configuration file
  > built-in defaults.
- Works with no configuration file; `--config` or `FEATHERBROWSER_CONFIG` selects
  an optional file.
- TOML via `github.com/BurntSushi/toml v1.6.0`; unknown keys/tables, malformed
  TOML, invalid durations (including numeric TOML values), invalid enums and
  out-of-range limits are rejected.
- Configuration file reads are bounded to 1 MiB; CA files are bounded to 4 MiB.
- `config.Duration` supports TOML/JSON string round-tripping (`"30s"`, `"24h"`).

### Shared networking and security foundations

- Offline mode rejects requests before DNS resolution, dialing or HTTP work, and
  is enforced in the shared dialer and client.
- Private-network protection blocks loopback, RFC1918/unique-local, link-local,
  multicast, unspecified, carrier-grade NAT, documentation, benchmarking,
  reserved and special-purpose ranges by default, including `0.0.0.0/8`,
  `192.88.99.0/24`, `64:ff9b::/96`, `64:ff9b:1::/48`, `100::/64`, `2001::/32`,
  `2001:2::/48`, `2001:10::/28`, `2001:20::/28` and `2002::/16`. Trusted
  local/private destinations require explicit `security.allow_private_network` /
  `--allow-private-network`.
- Destination hostnames are resolved and every resolved address is checked before
  dialing a validated IP, preventing DNS-rebinding bypass of address checks.
- TLS verification is always enabled (TLS 1.2 minimum) with system roots by
  default and optional additional trusted CA certificates via PEM file. There is
  no insecure-skip-verify configuration.
- Per-request context cancellation, timeout (including time waiting for a
  concurrency slot), response-byte limit, independent decompression-expansion
  limit, redirect limit, per-host connection bounds and global concurrency
  semaphore are enforced. Byte-limit reads handle the `MaxInt64` boundary without
  overflow.
- Redirect targets are validated as HTTP/HTTPS; unsupported/malformed content
  encodings and malformed gzip are rejected. Empty response bodies are accepted
  regardless of content-encoding metadata. Non-2xx responses are returned as
  responses for caller-level partial-result handling.
- `Client.Close` releases idle connections; response bodies and gzip readers are
  closed on all paths.
- Cancellation errors during address resolution remain discoverable through
  `errors.Is` rather than being flattened.

### Initial CLI and public Go library

- Public package `pkg/featherbrowser` exposes typed `Config`, exported config
  section aliases, `Duration`, `LoadOptions`, `Overrides`, `DefaultConfig`,
  `LoadConfig`, `New`, `Config`, `Close`, `Doctor`, structured `Error` (`error`,
  `message`, `retryable`) and typed context-aware skeletons: `Search`, `Extract`,
  `Browse`, `Crawl`. Skeletons return structured `NOT_IMPLEMENTED`;
  canceled/nil contexts are handled explicitly.
- `LoadConfig` returns structured `Error` values with stable codes
  (`CONFIG_READ_ERROR`, `INVALID_CONFIG`) and wrapped causes.
- CLI `featherbrowser` exposes:
  - `config` (TOML default, `--json` option)
  - `doctor` (plain or JSON foundation report)
  - `version`
  - explicit `NOT_IMPLEMENTED` stubs for `search`, `extract`, `browse`, `crawl`,
    `cache`, `session`, `serve`, `mcp`
- Common CLI flags override environment/file settings: `--config`, `--json`,
  `--offline`, `--allow-private-network`, `--timeout`,
  `--max-response-bytes`, `--max-decompressed-bytes`, `--max-redirects`,
  `--max-concurrent`, `--tls-ca-file`, `--log-level`.
- Results go to stdout; errors/progress/diagnostics go to stderr. JSON errors use
  stable codes, including when flag parsing fails after `--json` is requested.

### Deterministic testing infrastructure

- Unit and black-box tests use only in-process fixtures, local `httptest` servers
  and mock inputs; no live websites or providers are contacted.
- Tests cover config precedence for every field, malformed/unknown config
  (including unknown tables and JSON round-trip), environment/CLI precedence,
  no-config startup, URL validation/normalization, private-network classification
  and blocking including reserved IPv4/IPv6 ranges, offline no-request proof,
  TLS verification/custom CA/CA size bound, response/decompression limits
  including `MaxInt64`, encodings and empty bodies, redirects, cancellation and
  resolution cancellation, timeout including queued semaphore wait, concurrency
  limit, malformed requests, idle-connection cleanup, public API errors/context
  and CLI behavior including all common flags.
- Fuzz targets: `FuzzParseTOML` and `FuzzValidateURL` (seeds run in normal tests;
  short live fuzz smoke runs executed).

### Benchmark methodology and baseline scaffolding

- Foundation benchmarks in `benchmarks/foundation_bench_test.go` use local
  loopback/in-process data only.
- Methodology and environment/raw-result capture commands are documented in
  `docs/benchmark-methodology.md`, now including working-tree state and Go build
  environment capture and dated environment/result filenames.
- Pre-audit local baseline remains in
  `benchmarks/results/20261221-linux-amd64-environment.txt` and
  `benchmarks/results/20261221-linux-amd64-foundation.txt` (HEAD `b4d417e` plus
  uncommitted Milestone 1 changes; environment file predates dirty-tree capture).
- Post-audit local baseline captured using the documented procedure in
  `benchmarks/results/20261221T091450Z-environment.txt` and
  `benchmarks/results/20261221T091450Z-foundation.txt` (HEAD `b4d417e`,
  working tree dirty; `-count=5`).
- No numerical speed target, regression gate or superiority claim is asserted.

### Native CI

- `.github/workflows/ci.yml` runs on `ubuntu-latest`, `windows-latest` and
  `macos-latest`: module verification, gofmt check, `go vet`, `go build` and
  `go test ./...`; a separate Ubuntu job runs `go test -race ./...`; a separate
  Ubuntu vulnerability job runs pinned `govulncheck@v1.11.0` with pinned Go
  1.27.5 (govulncheck v1.11.0 requires Go 1.26+, while project tests remain on
  the Go 1.24.0 module baseline).
- `.gitattributes` enforces LF working-tree line endings on every platform so
  the gofmt check is identical on Windows. `TestGoSourcesUseLFAndAreFormatted`
  provides a cross-platform regression guard against CRLF or formatting drift.
- Actions use Node 24-compatible majors `actions/checkout@v7` and
  `actions/setup-go@v7`.
- First CI run on implementation commit `aea7c1e` (run 50768712023) passed the
  Ubuntu test and race jobs but failed two jobs:
  - `test (windows-latest)` failed at `Check formatting`: Git for Windows
    checked out CRLF line endings for every Go file because the repository had
    no `.gitattributes`, so `gofmt -l .` listed all Go sources as unformatted.
    This was a repository line-ending defect, not a Go formatting defect.
  - `vulnerabilities (ubuntu-latest)` failed because the job pinned Go 1.26.0;
    govulncheck v1.11.0 reported 30 Go standard-library vulnerabilities in
    `net/http`, `crypto/tls`, `crypto/x509`, `net/url`, `encoding/asn1`,
    `mime/multipart`, `net/textproto` and `net`, fixed in Go 1.26.1–1.26.12. No
    project-code defect was implicated; local Go 1.27.5 reported no
    vulnerabilities.
  - The run also emitted Node.js 20 deprecation warnings for the old action
    versions.
- Repair commit `fda7518` added `.gitattributes` and the source-hygiene test,
  upgraded both actions to Node 24 majors, and pinned the vulnerability job to
  patched Go 1.27.5.
- Qualification run 50770431496 on `fda7518` passed all five required jobs (no
  Node.js deprecation warnings):

| Job | Runner | Result | Completed (UTC) |
|---|---|---|---|
| `test` | ubuntu-latest | success | 2026-12-21T09:30:47Z |
| `test` | windows-latest | success | 2026-12-21T09:31:15Z |
| `test` | macos-latest | success | 2026-12-21T09:31:00Z |
| `race` | ubuntu-latest | success | 2026-12-21T09:30:49Z |
| `vulnerabilities` | ubuntu-latest | success | 2026-12-21T09:30:45Z |

Run URL: https://github.com/ZianConradie/FeatherBrowser/actions/runs/50770431496

### Dependency licensing and attribution

- Only direct dependency: `github.com/BurntSushi/toml v1.6.0`, MIT, Copyright (c)
  2013 TOML authors. Pinned in `go.mod`/`go.sum`; license copied to
  `licenses/BurntSushi-toml-COPYING.txt`; recorded in `THIRD_PARTY_NOTICES.md`
  and `docs/dependency-license-audit.md`.
- `go mod verify`: all modules verified.
- `govulncheck` (via `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`,
  tool v1.11.0, no system-wide install, `go.mod`/`go.sum` unchanged):
  **No vulnerabilities found.** CI also pins this tool version and runs it with
  patched Go 1.27.5.
- No other third-party dependencies; Go standard library used otherwise.

## Independent audit findings and corrections

The independent audit reviewed all Milestone 1 code, documentation, tests,
benchmarks and CI configuration against `SPEC.md`, `ROADMAP.md` and `AGENTS.md`.
No configuration-precedence, offline-before-DNS, TLS-verification or
dependency-necessity defects were found. The following verified defects were
corrected with regression tests:

| Finding | Correction | Regression coverage |
|---|---|---|
| Per-request timeout began only after acquiring the concurrency semaphore, allowing total operation time to exceed the configured timeout while queued. | Timeout now starts before semaphore acquisition and covers queue wait plus HTTP work. | `TestTimeoutCoversSemaphoreWait` (blocking RoundTripper; deterministic). |
| DNS resolution errors were formatted with `%v`, losing `context.Canceled`/`DeadlineExceeded` through `errors.Is`; canceled context was not rejected before resolution. | Wrapped resolution errors with `%w` and added an early context check after offline enforcement. | `TestDialContextHonorsCancellationAndRejectsInvalidAddress`. |
| Several reserved/special-purpose ranges were not blocked (`0.0.0.0/8`, `192.88.99.0/24`, NAT64 prefixes, discard-only, Teredo, benchmarking, ORCHID/ORCHIDv2, 6to4). | Added explicit prefixes and retained public-address allow cases. | Extended `TestIsBlockedIP` (including public IPv6 controls). |
| `MaxResponseBytes`/`MaxDecompressedBytes == MaxInt64` overflowed `max+1` in `io.LimitReader`, silently returning empty/truncated bodies. | Added overflow-safe limit helper; final length checks still enforce configured bounds. | `TestMaximumInt64LimitsDoNotOverflow`. |
| Empty response bodies with `Content-Encoding: gzip` (for example HEAD/204-style responses) failed decoding. | Empty bodies return success before decoding; malformed non-empty gzip still rejected. | `TestDecompressionLimitsAndEncodings` `/empty-gzip` case. |
| Public API aliased `Config` from `internal/config` but did not expose `Duration` or nested section types, making composite configuration values unusable outside the module; `LoadConfig` returned unclassifiable internal errors. | Exported `Duration` and section aliases; `LoadConfig` now returns structured `Error` values with stable codes and wrapped causes. | `TestDurationAndSectionAliasesAreUsable`, `TestLoadConfigReturnsStructuredErrors`. |
| CLI flag-parse errors ignored `--json` and emitted plain text. | Added raw-argument JSON detection for parse-error output; JSON error shape consistent. | `TestFlagParseErrorsUseJSONWhenRequested`. |
| Dial port validation accepted numeric ports outside 1–65535. | Added range validation. | `TestDialContextHonorsCancellationAndRejectsInvalidAddress`. |
| Test/coverage gaps for all environment/override mappings, unknown TOML tables, CA size limit, idle connection cleanup and flag wiring. | Added deterministic table/unit tests; CI now automates pinned vulnerability scanning. | Full suite/coverage below. |

Also verified by inspection and tests: TOML numeric durations are rejected;
offline mode returns before DNS on an unresolvable name; TLS verification cannot
be disabled; redirects are bounded and scheme-validated; benchmarks use only
local loopback/in-process workloads.

## Provisional defaults chosen

These numeric defaults are implementation choices, not approved or benchmarked
product targets, except cache TTL 24 hours which is an approved requirement:

| Setting | Default | Status |
|---|---:|---|
| `cache.ttl` | `24h` | Approved |
| `cache.enabled` | `true` | Illustrative approved config shape |
| `search.depth` | `standard` | Approved default |
| `search.max_results` | `10` | Provisional; config example was illustrative |
| `extract.format` | `markdown` | Approved default |
| `extract.max_chars` | `12000` | Provisional; config example was illustrative |
| `browser.engine` | `auto` | Approved auto default; engine choices provisional |
| `browser.headless` | `true` | Approved default |
| `network.timeout` | `30s` | Provisional |
| `network.max_response_bytes` | 10 MiB | Provisional |
| `network.max_decompressed_bytes` | 10 MiB | Provisional |
| `network.max_redirects` | `5` | Provisional |
| `network.max_concurrent` | `8` | Provisional |
| `security.offline` | `false` | Approved default |
| `security.allow_private_network` | `false` | Approved default (private blocked) |
| `logging.level` | `warn` | Approved default |

## Verification run after audit corrections (Linux/amd64, Go 1.27.5)

Commands executed successfully:

```sh
gofmt -l .                      # no output
go mod verify                   # all modules verified
go vet ./...                    # pass
go build ./...                  # pass
go test -count=1 ./...          # all packages pass
go test -race -count=1 ./...    # all packages pass
go test -run=^$ -fuzz=FuzzParseTOML -fuzztime=2s ./internal/config
go test -run=^$ -fuzz=FuzzValidateURL -fuzztime=2s ./internal/security
go test -cover -count=1 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
```

Test packages passed: `cmd/featherbrowser`, `internal/config`,
`internal/network`, `internal/security`, `pkg/featherbrowser`, `tests`;
`benchmarks` had no tests to run (benchmark functions executed separately).
Fuzz smoke runs passed (~17.6k config executions and ~71.2k URL executions over
2–3s each).

Statement coverage from the audit run: `cmd/featherbrowser` 82.5%,
`internal/config` 96.2%, `internal/network` 92.3%, `internal/security` 87.6%,
`pkg/featherbrowser` 79.0%; skeleton packages have no statements. `go.mod` and
`go.sum` were unchanged by verification tooling.

Post-audit benchmark capture (`-count=5`, Intel i3-1315U, 8 logical CPUs, Go
1.27.5, Linux/amd64; **not** performance targets):

- `BenchmarkConfigDefaultsValidate`: ~6.2–6.4 ns/op, 0 allocs/op
- `BenchmarkConfigLoadWithTOMLAndOverrides`: ~11.9–12.3 µs/op, 94 allocs/op
- `BenchmarkConfigJSONMarshal`: ~2.0–2.1 µs/op, 10 allocs/op
- `BenchmarkValidateURL`: ~399–413 ns/op, 2 allocs/op
- `BenchmarkIsBlockedIP` (7 addresses): ~422–430 ns/op, 0 allocs/op
- `BenchmarkLocalHTTPGet` (loopback): ~65–69 µs/op, 95 allocs/op

Raw environment/output files are under `benchmarks/results/`. These are local
loopback/in-process measurements only; they do not measure live Internet access
and are not committed as release thresholds. The pre-audit baseline files were
not overwritten.

## Verification after CI repairs (commit `fda7518`, Linux/amd64, Go 1.27.5)

Commands executed successfully after the CI fixes:

```sh
gofmt -l .                      # no output
go mod verify                   # all modules verified
go vet ./...                    # pass
go build ./...                  # pass
go test -count=1 ./...          # all packages pass
go test -race -count=1 ./...    # all packages pass
GOOS=windows GOARCH=amd64 go build ./...   # supplemental cross-build
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...   # No vulnerabilities found.
```

Cross-builds are supplemental compile checks only and are not a substitute for
the native GitHub Actions qualification run recorded above.

## Limitations and intentionally deferred work

- Native qualification is recorded above for Linux, Windows and macOS on Go
  1.24.0 (test matrix) and Go 1.27.5 (vulnerability job). Local verification
  was Linux/amd64 Go 1.27.5 only; `go.mod` retains the Go 1.24.0 language
  baseline.
- Search, extraction, storage/cache, browsing, crawling, HTTP API, MCP, logging
  pipeline/redaction, proxies and later milestones are not implemented.
- Proxy environment variables and proxy routing are not enabled; when added,
  proxy connections must use the same private-network/offline policy.
- HTTP/2 is enabled through Go's transport (`ForceAttemptHTTP2`); HTTP/3 is not
  implemented (later only if justified).
- Offline mode is enforced in shared networking/dialing; there is no cached
  document store yet to serve stale offline results (Milestone 4).
- `doctor` reports later capabilities as `not_implemented`; optional Chromium or
  lightweight-browser dependency checking is not implemented yet.
- CLI uses Go `flag` parsing for the initial skeleton, so flags are parsed before
  positional arguments for stub commands; full CLI behavior belongs to Milestone 7.
- No opt-in live-provider/network test suite or browser compatibility pages exist
  yet; those arrive with the relevant capabilities.
- Benchmark regression gates and CI benchmark smoke jobs are not configured yet;
  methodology and baseline scaffolding exist and avoid arbitrary timing gates.
- Milestone 1 is qualified by native CI run 50770431496 on commit `fda7518`;
  documentation-only updates after that commit are verified by the same
  workflow.

## Milestone 1 acceptance mapping

| Acceptance criterion | Status |
|---|---|
| Clean checkout builds/tests natively on all three OS CI targets | **Qualified:** GitHub Actions run 50770431496 passed Linux, Windows and macOS tests plus race and vulnerability jobs on commit `fda7518` |
| Config precedence request/CLI > environment > TOML > defaults specified/tested; no-config startup works | Locally verified for every field by tests |
| Shared request handling bounded timeouts/cancellation | Locally verified by tests (including queued wait and resolution cancellation) |
| TLS verification tests | Locally verified by tests (default rejection, custom CA, CA size bound) |
| Private-network protection tests | Locally verified by tests (classification, blocking, reserved ranges, no-request proof) |
| Offline test proves no external requests | Locally verified by tests (`ErrOffline` before DNS; zero local server hits) |
| Dependency licenses recorded | Complete (`THIRD_PARTY_NOTICES.md`, `licenses/`, audit doc) |
| Dependency vulnerability check | **Passed:** govulncheck v1.11.0 with patched Go 1.27.5 reported no vulnerabilities locally and in CI run 50770431496 |
| Deterministic tests do not require live websites | Complete; local servers and fixtures only |
| Benchmark instructions capture environment and raw results | Complete (`docs/benchmark-methodology.md`, pre- and post-audit raw files) |
| No numerical speed target | Confirmed; no claims or thresholds |
| No Milestone 2 implementation; planning transcript unchanged | Confirmed; transcript hash unchanged |
