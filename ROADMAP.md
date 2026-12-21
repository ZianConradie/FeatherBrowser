# FeatherBrowser roadmap

The nine milestones below are the approved order from the planning transcript. Milestone acceptance criteria are operational gates derived from the approved requirements; numerical performance thresholds are not invented. Complete and record evidence for a milestone before claiming it complete or proceeding. Basic CLI and Go library pathways are developed alongside milestones, not deferred to Milestone 7. Release timing follows meaningful completion, not a calendar.

## 1. Foundation
**Dependencies:** None. **Deliverables:** Independent repo and MIT/license inventory; modular project skeleton; configuration and shared networking/security foundations; deterministic test harness; benchmark methodology and baseline scaffolding; Linux/Windows/macOS native CI; initial CLI and typed Go API skeleton.

**Acceptance:** Clean checkout builds/tests natively on all three OS CI targets; configuration precedence request/CLI > environment > TOML > defaults is specified/tested and no-config startup works; shared request handling has bounded timeouts/cancellation, TLS verification and private-network protection tests; offline test proves no external requests; dependency licenses recorded; deterministic tests do not require live websites; benchmark instructions capture environment and raw results. No numerical speed target.

## 2. Search
**Dependencies:** 1. **Deliverables:** Provider adapter contract; permitted initial providers; adaptive selection; concurrent aggregation, ranking/deduplication; categories/depth controls; compact and structured outputs; request-identity cache behavior integrated with common foundations; CLI/API paths.

**Acceptance:** Mock/local-provider suite proves automatic, selected and all modes; a failed provider yields marked partial success when another succeeds; deterministic ranking and URL/canonical dedup tests pass; statistics affect automatic selection; category/depth parameters are preserved; query is unchanged (including explicit regression test); repeated identical request within configured default 24h hits cache, changed parameters do not, force_refresh bypasses and failed calls are not cached as success; timestamp/cache status exposed. Live provider suite remains opt-in.

## 3. Extraction
**Dependencies:** 1 (search results can provide URLs, but extraction is independently callable). **Deliverables:** Modular pipeline and strategies; Markdown/plain/JSON/raw HTML output; modes; structured character budgeting; provenance and diagnostics; format extractors/converters including PDF, CSV, DOCX and PPTX as specified; CLI/API paths.

**Acceptance:** Manually verified corpus tests cover articles, documentation, forums, tables, code/repositories, multilingual and complex pages; preserved structures and exclusions match SPEC; useful information retained and irrelevant content removed are assessed; outputs count Unicode code points rather than bytes and never exceed configured character budget; meaningful section selection and omission indication (not blind truncation); focused mode deterministic; no paraphrasing; provenance retained; supported conversion tests verify meaningful structure; malformed content is bounded and handled. Any unavailable format/library is openly documented rather than claimed delivered.

## 4. Storage
**Dependencies:** 1, 3. **Deliverables:** Configurable persistence/private/stateless modes; shared cache; validation/revisions; local search; retention/eviction; strict offline mode. Evaluate SQLite arrangement (provisional) before choosing.

**Acceptance:** Tests verify ETag/Last-Modified validation, revision-based diff prerequisites, isolated private/authenticated data, expiry/quota/LRU/manual clear, offline cache retrieval with stale indication, and zero network including browser-originated attempts in offline mode. Storage choice has documented comparative evidence and license/security review before it is finalized; no database selection is presumed by this roadmap.

## 5. Browsing
**Dependencies:** 1, 3, 4. **Deliverables:** Engine abstraction, HTTP tier and optional Chromium; session lifecycle/isolation; interaction actions; compact semantic page snapshots, element references and diffs; permissions/resource filtering; CLI/API paths.

**Acceptance:** Shared local controlled pages verify navigation, JS rendering where engine supports it, forms/actions, cookies, tabs, screenshots, accessibility snapshots, cancellation and cleanup. Stale element references are rejected; sessions are isolated; temporary default and explicit persistence behavior verified; state-changing action denied absent authorization; sandbox remains enabled; unsafe resource blocking can be configured/restored. Automatic engine selection only includes engines that pass compatibility suite. Any lightweight engine choice requires independent license/compatibility/performance evidence; otherwise leave provisional. Measure required metrics without superiority claims.

## 6. Crawling
**Dependencies:** 1, 3, 4; browsing optional for pages requiring JS. **Deliverables:** Scope and bounds, BFS/DFS/relevance prioritization, sitemap discovery, compact index, locally retrievable documents, background lifecycle; CLI/API paths.

**Acceptance:** Local-site tests prove domain default and subtree/unrestricted policies, page/depth/time/byte/character limits, BFS, DFS and query-prioritized behavior without query mutation, sitemap use, deduplication, and index-to-document retrieval. Background jobs start, monitor, pause, resume and cancel with cleanup. Cross-domain policy and partial failures are explicit.

## 7. Interfaces
**Dependencies:** 2–6; interface skeletons and basic usability work occur throughout. **Deliverables:** Complete CLI, public Go library, localhost HTTP API and MCP; stable schemas/errors; batch/progress/help/doctor; documentation set (README, architecture specification, CLI reference, Go API reference, benchmark methodology, contribution guidelines).

**Acceptance:** Contract tests show interfaces wrap common behavior and typed Go calls are context-aware; every command supports documented JSON; stdout/stderr separation and compact/detailed help verified; HTTP binds localhost by default and external exposure requires authentication; MCP tools (search, extract, browse, interact, crawl, recall) have compact schemas; cancellation propagates; batch preserves per-item results/errors; partial success, progress and doctor behavior verified. Documentation and schemas match actual behavior.

## 8. Optimization and qualification
**Dependencies:** 1–7. **Deliverables:** Reproducible comparative benchmarks, profiles, quality/resource regression gates, full release qualification evidence and artifacts. Benchmark implementations before optimizing; prioritize usability then character/token evidence then performance.

**Acceptance:** Equivalent workload methodology documented; cold/warm/cached/refresh/persistent cases separated; extraction corpus assesses useful information retained and irrelevant content removed; search queries are manually assessed for relevance, ranking, duplicates, provider reliability and freshness; representative tokenizer counts appear only in benchmark tooling; quality, output and resource regression gates derive from measured baselines and avoid flaky timing assertions; stress/fuzz suites and profiles run; publish raw results, hardware, config, limitations and unfavorable comparisons. Qualification records supported OSes, test/benchmark results, known limitations and verified distribution artifacts. No unsupported claim or arbitrary numerical target.

## 9. FeatherAgent integration
**Dependencies:** FeatherBrowser capabilities qualified in 8; independent standalone product remains usable. **Deliverables:** Copy/adapt/strip required Go components into FeatherAgent v0.7.0; record exact FeatherBrowser version, commit and local changes; use FeatherAgent data directory; integrate runtime and distinct web_search/web_extract/web_browse/web_crawl tools; replace existing web search/extraction implementation where evidence supports it; address issue #1 search quality/reliability, intelligent extraction and removal of irrelevant/repetitive content, selective retrieval, attribution/structure, caching and document ingestion including PDFs; document compatibility and full issue #1 scope.

**Acceptance:** Integration does not require users to separately install FeatherBrowser; manifest/notes identify upstream version, commit and modifications; storage path is configurable standalone and embedded integration uses FeatherAgent application data; tool compatibility preserved where possible; runtime integration and replacement or documented retention of existing search/extraction verified; search quality/reliability and extraction quality (including removal of irrelevant/repetitive content) compared against baseline; selective retrieval, attribution/structure and caching verified; PDF document ingestion addressed and tested; modularity and independent maintainability preserved; DDGS replacement occurs only if comparative evidence supports sufficient quality/reliability (otherwise retain it and state why). No integration result is represented as standalone FeatherBrowser v0.1.0 capability unless independently present there.

## Cross-milestone gates
- Test and acceptance evidence recorded before marking each milestone complete.
- Keep provisional choices and unresolved technical research visible; do not convert them to settled decisions silently.
- Maintain usable CLI and Go API entry points as modules mature.
- No fixed calendar or premature release requirement; v0.1.0 aims to include foundational metasearch/adaptive selection, extraction/character optimization/conversion, caching, interactive browsing, crawling and all four interfaces.
