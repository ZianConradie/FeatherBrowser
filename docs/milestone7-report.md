# Milestone 7 — Interfaces

## Status

Implemented and independently audited against qualified base
`9335e15210efa9e97d7d03ed8edc277b22d9e421`. The implementation commit
`78b9672777f9b85b432af961cbef0799c5bfe266` passed native CI in
[run 50987262257](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50987262257).
The final documentation commit is verified by its own push run. Its exact
SHA is the result of `git log -1 --format=%H -- docs/milestone7-report.md`.
See the [qualification branch CI runs](https://github.com/ZianConradie/FeatherBrowser/actions/workflows/ci.yml?query=branch%3Acodex%2Fmilestone-7-qualification)
and match the run's head SHA to that commit. No release or integration
milestone is included.

## Implementation

- The existing CLI remains the primary interface. It now provides `serve`,
  `mcp`, JSON batch execution, JSON help and version output, and opt-in crawl
  progress on stderr. Search and extraction respond to interrupt cancellation.
- The Go client retains its typed methods. `Batch` adds bounded concurrent
  execution, ordered results, per-item errors, optional serialized progress and
  cancellation. Nonzero partial results returned with an error are retained.
- The HTTP adapter invokes the same client. It exposes search, extraction,
  browsing and interaction, crawling, recall, local search, revisions, diffs,
  cache operations and diagnostics. It supports bounded private browser
  sessions and background crawl handles, plus optional NDJSON progress for
  batches and crawls.
- MCP stdio exposes search, extract, browse, interact, crawl and recall with
  typed input schemas, cancellation, optional crawl progress, and structured
  tool errors. It supports the 2025-11-25 handshake and 2026-07-28 per-request
  metadata and discovery. The protocol choices follow the
  [MCP versioning specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/versioning).
- [Interface guide](interfaces.md), [CLI reference](cli-reference.md),
  [Go API reference](go-api-reference.md), [architecture](architecture.md)
  and [contribution guide](../CONTRIBUTING.md) describe operation and limits.

## Independent acceptance review

| ROADMAP criterion | Evidence and status |
|---|---|
| Complete CLI and public Go library | Existing capability paths retained. CLI tests cover all command help in JSON, batch output and errors, progress, server startup guard and MCP stdout framing. Typed batch tests cover concurrency, ordering, cancellation and partial results. |
| Shared behavior across interfaces | HTTP contract tests exercise the shared search, extract, browse, crawl and local-search methods against local fixtures. MCP tool calls use the same dispatch and typed methods. HTTP handle tests exercise navigation, tabs, cleanup and background crawl status. |
| Stable schemas and errors | JSON decoding rejects unknown fields, trailing values and non-object requests. HTTP status/error envelopes and MCP protocol versus tool errors have tests. MCP tests cover both lifecycle versions and unsupported versions. |
| Help and output separation | Tests exercise compact top-level help, command help and JSON help. Batch progress goes to stderr. MCP stdout contains protocol messages only. |
| HTTP locality and authentication | Loopback peer and Host checks, same-origin checks, token validation, body and concurrency limits are exercised. CLI refuses non-loopback listening without TLS and a sufficiently long token. |
| MCP tool schemas | Six tools are listed and dispatched. Browser executable paths are omitted from schemas and rejected on remote crawl requests. Browser actions retain explicit authorization checks. |
| Cancellation and progress | Local HTTP/MCP tests cover streaming crawl progress and cancellation. Contexts flow into client operations; closing the HTTP handler closes handles. |
| Batch and partial success | Ordered batch results preserve item failures and partial data. Search retains provider partial-success status. |
| Doctor and documentation | Doctor reports HTTP/MCP availability. Guides document configuration precedence, endpoint schemas, authentication, limits and shutdown. |

## Security and dependency decisions

The default HTTP listener is loopback. The CLI requires TLS and a bearer token
of at least 32 bytes for non-loopback listeners. Browser-origin requests must
match the listener origin. The handler enforces request size and concurrency
limits. HTTP sessions are private, time-bounded and capped. Clients sharing a
token share access to its process-local handles. Remote callers cannot choose
browser executables or profile paths. Cache clearing requires explicit
authorization. Existing SSRF, offline, browser and robots policies remain in
the shared core.

MCP limits concurrent calls and invocation bursts. It runs over stdio and
inherits the process's local trust boundary. Both transports treat retrieved
content as untrusted. Browser controls do not guarantee OS-level isolation.
The documented PDF resource-exhaustion limitation and process-local crawl
resumption remain in force.

The adapters use the Go standard library and existing project packages. No
new module or third-party license was introduced. The legacy MCP lifecycle
remains supported alongside modern discovery. The HTTP API is a local JSON
API, not an MCP Streamable HTTP endpoint.

## Independent audit corrections

| Severity | Finding and correction |
|---|---|
| High | An embedded external HTTP handler accepted plaintext requests despite the CLI TLS guard. External mode now requires TLS at the handler and a minimum-length bearer token. A real TLS test covers authentication and streaming, and plaintext is rejected. |
| Medium | Opening sessions or starting crawls held the global handle lock across potentially blocking work. Startup now reserves bounded capacity, runs outside the lock, and is canceled and joined on close. |
| Medium | MCP cancellation compared raw JSON spellings of IDs. Equivalent escaped string IDs now match, and duplicate active IDs are rejected across methods. Legacy initialization now validates required capability and client information fields. |
| Medium | HTTP shutdown could return before active requests drained. Shutdown now waits for the drain or its timeout. Batch stdin reads from closable inputs now unblock on cancellation. |
| Low | A refreshed handle could be removed by an already-running expiry callback. Expiry now rechecks the deadline under the handle lock. Batch item panics are isolated and reported without their values. |

Regression tests cover these corrections. HTTP requests are exercised through
local servers including a TLS server. An optional independent Python MCP SDK
probe in [scripts/check-mcp-sdk.py](../scripts/check-mcp-sdk.py) used SDK
2.3.0 against the built executable. Automatic negotiation selected
2026-07-28 and legacy mode selected 2025-11-25. All six tools were called in
both modes against a local fixture. Extract, browse, interact and crawl
succeeded; intentionally invalid search and missing recall returned tool errors.
The probe is optional and adds no runtime dependency.

## Local verification


The [independent audit log](milestone7-audit-checks.txt) records the final local
runs. Linux amd64 checks include formatting, module verification, vet, build,
uncached tests and race tests. The JSON decoder fuzz target received a
five-second smoke run. `govulncheck@v1.11.0` reported no vulnerabilities.
Windows and macOS amd64/arm64 builds and test binaries compiled with CGO
disabled. Foreign binaries were not executed.

The earlier [implementation log](milestone7-local-checks.txt) is retained.
No tests were disabled.

## Native qualification

Implementation run [50987262257](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50987262257)
completed successfully against `78b9672777f9b85b432af961cbef0799c5bfe266`.

| Native runner | Format, modules, vet, build, tests | Race | HTTP and MCP | Chromium |
|---|---|---|---|---|
| Ubuntu latest | Pass | Pass | Pass | Pass |
| Windows latest | Pass | Pass | Pass | Pass |
| macOS 15 Intel | Pass | Pass | Pass | Pass |

The Ubuntu vulnerability scan passed. The native interface jobs launched the
CLI HTTP server and exercised authenticated requests. Python MCP SDK 2.3.0
called all six tools over stdio on each OS using both modern 2026-07-28 and
legacy 2025-11-25 negotiation. Extract, browse, interact and crawl succeeded
against local fixtures. Invalid search and missing recall returned expected
tool errors. HTTP contract and cancellation tests also ran in the full suites.

Milestone 7 acceptance is supported by the native implementation run and the
local evidence above. The documentation push is separately checked using the
same workflow. No Milestone 8 or 9 functionality is included.

## Remaining limitations

HTTP handles and crawl frontiers are process-local. The HTTP bearer
scheme requires an appropriately protected token and trusted TLS deployment
for external access. The MCP adapter implements stdio transport and the six
specified tools, without optional MCP extensions or server-initiated
interaction. Long-running operations remain subject to shared core limits.
Browser controls do not guarantee OS-level isolation. The documented PDF
resource-exhaustion limitation remains in force. Native macOS coverage is
Intel; ARM64 builds were cross-compiled locally.
