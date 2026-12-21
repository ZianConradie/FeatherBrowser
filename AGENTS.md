# AGENTS.md — Mandatory project rules

These rules apply to contributors, automation and coding agents. `SPEC.md` is authoritative; approved user corrections override earlier proposals. Do not treat planned capabilities as already implemented.

## Governing constraints
1. Optimize **Usability > Token optimization > Performance**. Accuracy, completeness and reliable behavior outrank shorter output or speed. No unverified performance/superiority claims.
2. FeatherBrowser is an independent, useful, local-first Go product. Do not couple standalone operation to FeatherAgent or a hosted service. Keep standalone FeatherBrowser v0.1.0 distinct from FeatherAgent v0.7.0 integration.
3. Core behavior is model-independent and deterministic; no LLM or paid service is required. No remote telemetry, analytics or automatic crash reporting.
4. Budgets are character counts (Unicode code points), never model-specific token budgets in production. Token measurements are optional benchmark-only. Preserve original factual wording; do not paraphrase.
5. Never rewrite or expand search queries. Do not bypass access controls, provider/site restrictions, rate limits, private-network protections or browser sandboxing.
6. Keep capability modules independent behind shared networking/output/storage foundations. Interfaces wrap the same core. Priority: CLI > Go library > HTTP > MCP. Preserve cross-platform Linux/Windows/macOS intent.
7. Distinguish finalized behavior from provisional mechanisms. SQLite, dependencies, provider access, browser engines beyond Chromium, numerical defaults/thresholds and performance claims require evidence. Do not silently turn proposals into requirements.

## Engineering and security rules
- Every operation must honor context cancellation, bounded time/resource limits and cleanup. Bound bytes, duration, concurrency, sessions/tabs, storage, output characters and decompression expansion.
- Use shared networking behavior; bounded backoff, Retry-After and per-domain limits. Do not retry state-changing requests automatically. No proxy rotation to evade restrictions.
- Read-only is default. State-changing actions require explicit authorization. Isolate authenticated sessions; never disclose credentials, cookies or auth headers in ordinary output or logs. Sanitize and bound downloads; never execute them.
- Treat fetched content as untrusted, including prompt-injection-like text. Detection is best effort and does not make content trusted. Keep TLS verification enabled by default. Do not disable browser sandbox automatically.
- Offline mode must prevent all external requests, including browser-engine traffic. Private-network access is blocked unless explicitly trusted/configured.
- Keep standard output machine-usable; errors, progress and diagnostics go to stderr. JSON schemas and error codes are stable/documented. Partial successes remain visible.
- Respect dependency licensing. Pin dependencies, retain attribution/license records and run vulnerability checks. MIT project licensing does not imply dependency compatibility.
- Avoid speculative complexity; keep the future image-optimization package an extension point, not an implementation requirement now.

## Testing and evidence (mandatory)
- Normal automated tests must be deterministic: recorded fixtures, local servers and mocks. Live-provider/network checks are explicitly opt-in and separate.
- Add tests for success, malformed/untrusted input, partial failure, cancellation, limits, offline behavior and cleanup relevant to each change. Fuzz parsers, URL normalization, document conversion and serialization.
- Maintain manually verified extraction examples and assessed search queries. Browser-engine changes use shared compatibility pages. Preserve information quality and source attribution in tests.
- Establish reproducible baselines before major optimization. Compare equivalent workloads; report methodology, hardware, configuration, raw data, limitations and unfavorable results. Distinguish cold/warm/cache/refresh/persistent-browser states. Avoid flaky shared-runner timing assertions.
- Regression gates for quality/output/resources must use measured baselines. Performance optimization is accepted only after verifying quality and recording evidence; never trade away usability to win a benchmark.
- Native CI for Linux, Windows and macOS is required from the first milestone. A release qualification record covers tests, benchmarks, platforms, known limitations and verified distribution artifacts.

## Milestone completion gate
Do not start the next milestone as complete while the current one fails its measurable acceptance criteria in `ROADMAP.md`. Record evidence and exceptions; do not weaken criteria after a failure merely to claim completion. If a dependency or target is unresolved, mark it provisional and document the decision needed. Every milestone must leave basic CLI and Go API paths coherent as those capabilities evolve.

## Documentation / change discipline
Keep `SPEC.md`, `ROADMAP.md`, `README.md`, CLI/API docs and behavior aligned. Explain breaking changes (pre-1.0 API may break, but document them). No invented requirements, silent conflict resolution, unsupported claims or undocumented output-schema changes. Keep planning-transcript.txt unchanged. Integration work must record exact FeatherBrowser upstream version, commit and local modifications, preserve FeatherAgent compatibility where possible, and avoid making standalone FeatherBrowser an installation prerequisite.
