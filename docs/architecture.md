# Architecture (Milestone 1 — Foundation)

Status: Foundation milestone implementation. This document describes the
current module boundaries and shared foundations only. Later capabilities are
not implemented yet and remain governed by `SPEC.md` and `ROADMAP.md`.

## Module layout

```text
FeatherBrowser/
├── cmd/featherbrowser/       # Initial CLI skeleton
├── internal/
│   ├── config/               # Shared configuration model, TOML loading, precedence, validation
│   ├── security/             # Offline policy, private-network blocking, URL/TLS validation
│   ├── network/              # Shared bounded HTTP client (HTTP/1.1 and HTTP/2 via Go transport)
│   ├── search/               # Skeleton for Milestone 2
│   ├── extract/              # Skeleton for Milestone 3
│   ├── storage/              # Skeleton for Milestone 4 (storage choice provisional)
│   ├── browser/              # Skeleton for Milestone 5 (engines provisional)
│   ├── crawl/                # Skeleton for Milestone 6
│   └── optimize/             # Skeleton for later character optimization work
├── pkg/featherbrowser/       # Public typed, context-aware Go library skeleton
├── benchmarks/               # Local deterministic foundation benchmarks
├── tests/                    # Black-box deterministic fixtures/smoke tests
├── docs/                     # Architecture, methodology, audits and reports
└── licenses/                 # Third-party license texts
```

Dependency direction: `cmd` and `pkg/featherbrowser` depend on shared
foundations (`internal/config`, `internal/security`, `internal/network`).
Capability modules stay independent behind those shared foundations while
interfaces wrap the same core. `pkg/featherbrowser` is the primary intended
integration surface for FeatherAgent.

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
FEATHERBROWSER_EXTRACT_FORMAT
FEATHERBROWSER_EXTRACT_MAX_CHARS
FEATHERBROWSER_CACHE_ENABLED
FEATHERBROWSER_CACHE_TTL
FEATHERBROWSER_BROWSER_ENGINE
FEATHERBROWSER_BROWSER_HEADLESS
FEATHERBROWSER_LOGGING_LEVEL
```

Defaults that are not explicitly approved in the transcript (for example
timeouts, byte limits, concurrency, search result counts and character caps)
are provisional implementation choices documented in `docs/milestone1-report.md`.
The default cache TTL of 24 hours is an approved requirement.

## Shared networking and security

`internal/security.Policy` and `internal/network.Client` enforce:

- **Offline enforcement:** offline mode rejects requests before DNS resolution,
  dialing or HTTP work, including any future browser-engine traffic routed
  through the shared policy. Offline is enforced, not advisory.
- **Private-network protection:** loopback, private, link-local, multicast,
  unspecified, carrier-grade NAT, documentation, benchmarking and reserved
  ranges are blocked by default. Explicit `security.allow_private_network` (or
  `--allow-private-network`) is required for trusted local services.
- **DNS-rebinding protection:** the dialer resolves destinations and validates
  every resolved address before connecting to a validated IP address.
- **TLS verification:** certificate verification is always enabled (TLS 1.2
  minimum); `security.tls_ca_file` adds trusted certificates to the system pool.
  There is no insecure-skip-verify switch.
- **Bounded requests:** per-request timeout, maximum downloaded bytes, maximum
  decompressed expansion, maximum redirects, per-host connection bounds and a
  global concurrency semaphore. Context cancellation propagates through waits,
  dialing, HTTP work and response reads.
- **Safe redirects:** redirect targets are limited and validated to HTTP/HTTPS.
- **Response decoding:** gzip is decoded with an independent expansion limit;
  unsupported encodings and malformed gzip are rejected.
- **No proxy bypass:** proxy support is intentionally not enabled in Milestone 1.
  When added, proxy connections must use the same validation policy.

Fetched content is treated as untrusted. No remote telemetry, analytics or
automatic crash reporting exists. Credentials/cookies/auth headers must never
appear in ordinary output or logs.

## Interfaces

- CLI: `featherbrowser config`, `featherbrowser doctor`, `featherbrowser version`
  plus explicit `NOT_IMPLEMENTED` stubs for later capability commands.
- Public Go library: `featherbrowser.New(config)`, `Config` (including exported
  section aliases and `Duration`), `LoadConfig`, `Doctor`, and typed
  context-aware skeletons (`Search`, `Extract`, `Browse`, `Crawl`) that return
  structured `NOT_IMPLEMENTED` errors until their milestones. Configuration
  loading errors are also returned as structured `Error` values.
- Structured errors expose JSON fields `error` (stable code), `message` and
  `retryable`. Current codes are `INVALID_ARGUMENT`, `INVALID_CONFIG`,
  `CONFIG_READ_ERROR`, `UNKNOWN_COMMAND`, `NOT_IMPLEMENTED`, `CANCELED`,
  `SERIALIZATION_ERROR` and `INTERNAL_ERROR`. CLI output goes to stdout; errors
  and diagnostics go to stderr, as JSON when `--json` is requested.

## Intentionally not implemented in Milestone 1

Search providers, extraction/conversion, persistence/cache, browser engines,
crawling, HTTP API, MCP, logging output pipeline, proxies, and all other
capabilities in later milestones. Skeleton packages contain no speculative
implementation.
