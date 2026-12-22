# FeatherBrowser

**A lightweight, local-first web toolkit built for AI agents.** Search, extract, browse and crawl the internet while minimizing unnecessary context consumption.

FeatherBrowser is an independent Go project intended to be useful on its own, not merely a FeatherAgent component. Its core is model-independent: the consuming agent does the reasoning; FeatherBrowser retrieves and presents web information using deterministic processing.

## Capabilities in the project specification

- **Search:** metasearch across independent providers, adaptive selection, aggregation and compact results.
- **Extract:** structured content extraction and conversion, with character-bounded output and source traceability.
- **Browse:** interactive sessions for dynamic sites, with compact semantic page representations.
- **Crawl:** bounded multi-page discovery and retrieval with an index for follow-up access.

These are the approved product direction and v0.1.0 target—not a claim that each feature is already implemented. See [SPEC.md](SPEC.md) for authoritative behavior and [ROADMAP.md](ROADMAP.md) for completion gates.

## Philosophy

1. **Usability** — reliability, accuracy, useful capability and straightforward operation.
2. **Token optimization** — preserve useful information while reducing irrelevant context. Production budgets are character-based, not tied to any model tokenizer.
3. **Performance** — latency and resource use matter, but never at the cost of correctness or usability.

FeatherBrowser is designed for local operation, without a mandatory hosted service, paid API, account or model dependency. It is intended to collect no remote telemetry. Access restrictions and provider limits are respected; fetched content remains untrusted input.

## Interfaces and platform direction

The intended interface priority is CLI → Go library → localhost HTTP API → MCP. All wrap a shared core. The CLI and Go library are developed from early milestones. The core is intended for native Linux, Windows and macOS; Chromium is optional for advanced browsing. Provider, browser-engine, storage and dependency selections remain subject to research and evidence.

## Development status

**Milestone 1 — Foundation: implemented, audited and natively qualified on Linux, Windows and macOS.** The shared Go module, configuration/key precedence, security/network foundations, public library and CLI foundations exist.

**Milestone 2 — Search: implemented and natively qualified.** Search is functional through the CLI and typed Go library with six keyless providers, adaptive selection, ranking, deduplication, attribution and a bounded cache. Implementation commit `c480c20` passed all five jobs in [CI run 50794582743](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50794582743).

**Milestone 3 — Extraction: native CI passed.** The CLI and Go library support structured extraction and conversion with character budgets, pagination and source attribution. Implementation commit `d91cdaff` passed [native CI](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50823998873). See the [qualification report](docs/milestone3-report.md) for evidence and the PDF resource-exhaustion limitation.

**Milestone 4 — Storage: native storage CI passed.** Shared persistent or client-local caching, document revisions, local search, recall and offline retrieval are available. Browser sessions enforce offline mode through the HTTP cache or by refusing Chromium startup. See the [storage report](docs/milestone4-report.md).

**Milestone 5 — Browsing: locally implemented and tested.** Static HTTP and
optional Chromium sessions are available through the CLI and Go API.
Native Windows and macOS browser qualification remains outstanding. See the
[Milestone 5 report](docs/milestone5-report.md).

**Milestone 6 — Crawling: native implementation CI passed.** Scoped,
robots-aware crawls support bounded scheduling, sitemap discovery, local
recall and background control. See the [crawl guide](docs/crawl-usage.md) and
[verification report](docs/milestone6-report.md) for native CI evidence and
remaining limitations.


**Milestone 7 — Interfaces: native implementation CI passed.** The CLI and typed Go
client share a core with a local HTTP API and MCP stdio server. See the
[interface guide](docs/interfaces.md) and [Milestone 7 report](docs/milestone7-report.md).
See the report for native CI evidence and remaining limitations.

**Milestone 9 — FeatherAgent integration: implemented and locally verified.**
FeatherAgent embeds a stripped copy of FeatherBrowser v0.1.0 from commit
`9ec6349e716a1b5a1adfb219870771b936076278` and exposes `web_search`,
`web_extract`, `web_fetch`, `web_browse`, `web_crawl`, `web_recall` and
`web_capabilities`. Standalone FeatherBrowser remains independent. See the
[integration report](docs/milestone9-report.md) for provenance, comparative
DDGS evidence, security audit, tests, limitations and native CI qualification.


```sh
featherbrowser search "golang context cancellation"
featherbrowser search --mode selected --providers wikipedia --json "Go programming language"
featherbrowser search --category news --depth quick "technology"
```

FeatherBrowser v0.1.0 remains the standalone project target; versioning follows semantic versioning beginning at v0.1.0, and pre-1.0 breaking API changes are documented. The nine milestones, tests and acceptance criteria are in [ROADMAP.md](ROADMAP.md); no release schedule or performance claims are made. See [docs/milestone2-report.md](docs/milestone2-report.md) for search evidence and limitations, [docs/milestone1-report.md](docs/milestone1-report.md) for foundation evidence, [docs/architecture.md](docs/architecture.md) for module boundaries, and [AGENTS.md](AGENTS.md) for mandatory development rules.

### FeatherAgent is a separate integration

Standalone **FeatherBrowser v0.1.0** is a general independent product. **FeatherAgent v0.7.0** is a separately versioned consumer/integration target. The intended integration copies, adapts and strips required FeatherBrowser components into FeatherAgent; users should not need a separate FeatherBrowser installation to use the bundled integration. Exact upstream version, commit and modifications must be recorded. DDGS replacement is conditional on demonstrated search quality and reliability. Integration requirements are described in [SPEC.md](SPEC.md), including FeatherAgent issue #1’s runtime integration, search/extraction replacement, quality/reliability, selective retrieval, attribution, caching and PDF ingestion goals.

## Storage examples

~~~sh
featherbrowser cache stats
featherbrowser cache search "documentation"
featherbrowser cache recall doc_ID rev_ID
featherbrowser cache diff doc_ID rev_OLD rev_NEW
featherbrowser extract --offline https://example.org/
~~~

## License

MIT. See [LICENSE](LICENSE). Incorporated dependencies must have compatible licenses and retain required attribution.

## Browsing

`featherbrowser browse --json https://example.org/` uses the static HTTP
tier. Use `--engine chromium` with an installed sandbox-capable Chromium for
JavaScript, screenshots and interactive sessions. See the
[browser guide](docs/browser-usage.md) and [Milestone 5 report](docs/milestone5-report.md)
for security boundaries and current qualification status.

### Optimization qualification

Milestone 8 measurements, quality gates, native CI evidence and remaining
limitations are recorded in the [qualification report](docs/milestone8-report.md).
See the [benchmark methodology](docs/benchmark-methodology.md) for reproduction.

### FeatherAgent integration qualification

Milestone 9 integration architecture, embedded upstream provenance, tool and
permission boundaries, DDGS comparative observations, end-to-end tests,
security audit and native CI evidence are recorded in the
[Milestone 9 report](docs/milestone9-report.md). FeatherAgent's installation,
configuration, capabilities, limitations and troubleshooting are documented in
FeatherAgent `docs/featherbrowser-integration.md`.
