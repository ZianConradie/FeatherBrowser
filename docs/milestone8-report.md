# Milestone 8 — Optimization and qualification

## Scope and status

The optimization work builds on qualified commit
`70110837426abb62be10f3ff13f29ef79593b41b`. It preserves the existing
interfaces, security policies and character-based budgets. Native qualification
and the final documentation run are recorded in the qualification section
below. Milestone 9 integration is outside this work.

## Findings and changes

- HTML container analysis allocated a string for each link just to count its
  Unicode characters. The new traversal counts text directly, retaining the
  same excluded-element behavior. Invalid UTF-8 falls back to the original
  concatenation path to preserve counts across text-node boundaries.
- Search cache entries are immutable after insertion. Response cloning now
  occurs outside the cache lock, preserving independent copies while reducing
  lock contention. Replacing a full-cache entry no longer evicts another key.
- A few rune-count expressions use the existing Unicode count helper. The Go
  compiler already optimized some of the old expressions, so no allocation
  improvement is attributed to those substitutions.
- Search ranking, provider selection, storage layout, browser reuse, crawl
  scheduling and interface protocols were measured or exercised without
  speculative algorithm changes. SQLite remains the existing shared store.
  No performance gain is claimed for these unchanged components.

## Evidence and trade-offs

The [five-run comparison](../benchmarks/results/m8-comparison.md) uses medians
of identical local fixtures at GOMAXPROCS=4 and 200 ms per run. The
[environment](../benchmarks/results/m8-environment.txt),
[before](../benchmarks/results/m8-before.txt) and
[after](../benchmarks/results/m8-after.txt) files retain raw measurements.
The 256-link statistics fixture fell from 264 to 8 allocations and from
16,752 to 4,464 B/op. Median times were 309 to 193 µs for ASCII and
417 to 301 µs for Unicode. The workload is synthetic. End-to-end extraction
was mixed, including slower docs, forum and complex medians. No general
end-to-end speedup is established.

The first ranking comparison was 477 to 669 µs with unchanged allocation
counts. Ranking code was unchanged. A separate
[longer repeat](../benchmarks/results/m8-search-comparison.md) measured
509 to 531 µs. The parallel cache-hit repeat measured 4,316 to 2,403 ns/op
with unchanged allocation counts. These are local observations subject to
scheduler and machine noise. The cache lock change does not eliminate the
required defensive copies.

[Search modes](../benchmarks/results/m8-search-modes.txt) distinguish fresh
engine, warm memory, forced refresh and SQLite-backed reads, including a
reopened store. The reopened case opens once before timing. Hit rates are
reported per operation. [HTTP and MCP](../benchmarks/results/m8-interfaces.txt),
[local crawl, storage and browser](../benchmarks/results/m8-workloads.txt),
and [sandboxed Chromium](../benchmarks/results/m8-chromium.txt) measurements
use local fixtures. Chromium figures are single-iteration observations.
[Process RSS](../benchmarks/results/m8-rss-chromium.txt) and
[HTTP RSS](../benchmarks/results/m8-rss-http.txt) are sampled process-tree
sums on Linux and may double-count shared pages. Go allocation figures exclude
browser subprocess memory. [Crawl RSS](../benchmarks/results/m8-rss-crawl.txt)
and [heap profile](../benchmarks/results/m8-profiles/extract-alloc-top.txt)
provide additional resource evidence. CPU profiling was attempted with Go
1.27.5 and 1.26.0 and the local process was killed before a CPU profile was
written. Heap profiling succeeded. The cause of the CPU profiler termination
was not established.

## Quality and regression gates

The existing manually assessed extraction corpus remains in force. Additional
gates pin reviewed output digests and check useful statements and noise
separately for article, docs, forum and multilingual complex fixtures.
[Quality results](../benchmarks/results/m8-quality.txt) record retained and
removed examples. The [baseline comparison](../benchmarks/results/m8-baseline-quality.txt)
found byte-identical exported content before and after. Character and
[benchmark-only token counts](../benchmarks/results/m8-token-counts.jsonl)
compare raw HTML with extracted Markdown using cl100k_base. These counts
include markup in the source and do not measure information retention.

[Search assessments](../benchmarks/results/m8-search-assessment.txt) use
manually labeled synthetic results for Go cancellation and SQLite isolation.
They check top-rank relevance and canonical duplicates. A rate-limited
provider fixture verifies partial success and local failure statistics.
The [manual judgments](../benchmarks/search-assessment.md) record ranking, duplication, fixture reliability and unknown source freshness. Live source publication freshness and provider reliability remain unknown.
Retrieval timestamps do not establish publication dates. Live-provider tests
remain opt-in.

The allocation gate uses the measured eight allocations for the 256-link
fixture. It has no timing threshold. Tests also cover invalid UTF-8, cache
copy isolation, replacement at capacity, concurrent bounded extraction and
cancellation. Existing tests cover revision retention, invalidation, quotas,
crawl cancellation, security boundaries and protocol behavior.

## Verification

[Local checks](../benchmarks/results/m8-local-verification.txt) record formatting,
module verification, vet, build, full tests, race tests, repeated concurrency
tests, nine fuzz smoke targets, Windows/macOS amd64 and arm64 cross-builds,
and the vulnerability scan. [Final local checks](../benchmarks/results/m8-final-verification.txt)
record the post-review suite and the Go 1.26 quality gates. Cross-builds do not
establish native execution.

The native CI workflow runs tests, races, Chromium, HTTP/MCP, vulnerability
scanning, benchmark smoke evidence and verified distribution archives. The
archive job builds a native binary, verifies its digest after extraction,
executes JSON help/version/doctor, and uploads the archive and checksum as
workflow artifacts. These artifacts are qualification outputs. No release or
tag is created.

## Independent self-audit

| Acceptance criterion | Evidence |
|---|---|
| Equivalent workloads and separate cold/warm/cache/refresh/persistence | Raw comparisons and search modes above, fixed local fixtures and documented setup. Browser single-iteration results are illustrative. |
| Extraction usefulness and noise removal | Existing corpus plus reviewed source statements, exclusions, exact output hashes and baseline comparison. |
| Search quality | Synthetic relevance, rank, duplicates, failure and timestamp assessment. Live source freshness and reliability remain unverified. |
| Token counts | Optional benchmark-only tokenizer export. No production tokenizer dependency. |
| Quality/output/resource gates | Reviewed output hashes, Unicode budgets, measured allocation gate and cancellation/concurrency tests. No shared-runner timing gate. |
| Stress, fuzz and profiling | Concurrent bounded extraction, repeated race tests, fuzz smoke runs and heap profile. Local CPU profile unavailable. |
| Qualification and artifacts | Native matrix and archive verification workflow, with final run evidence below. |

## Native qualification

Implementation commit `8a2ec4c34f30da03b0a4a3e6c19005234e80fa05`
passed all 17 jobs in [run 50996809482](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50996809482).

| Native runner | Format, modules, vet, build, tests | Race | HTTP/MCP | Chromium | Archive |
|---|---|---|---|---|---|
| Ubuntu latest | Pass | Pass | Pass | Pass | Pass |
| Windows latest | Pass | Pass | Pass | Pass | Pass |
| macOS 15 Intel | Pass | Pass | Pass | Pass | Pass |

Ubuntu vulnerability scanning and benchmark evidence jobs passed. The
benchmark job uploads raw smoke results and environment information. Each
native archive was built, extracted and smoke-tested on its own runner.
Downloaded archives also passed checksum, embedded commit and binary-digest
verification locally. Archive SHA-256 values from that run

| Platform | SHA-256 |
|---|---|
| Linux amd64 | `24d1cdae1b24dadafdb2c674c1534d7c62a56be9876c33aa6e6c1a7df31063ae` |
| Windows amd64 | `edb045898c49057bea5a8c4915b5048447fada11993d3635f769e7b0d8f68722` |
| macOS Intel | `53634453a9977c10cfe78a449b473bdeb74c504ca6c6f95ef66b45786bdd61d1` |

The final documentation commit is checked by its own push run. Its SHA is
`git log -1 --format=%H -- docs/milestone8-report.md`. Find the matching
head SHA in the [qualification branch runs](https://github.com/ZianConradie/FeatherBrowser/actions/workflows/ci.yml?query=branch%3Acodex%2Fmilestone-8-qualification).
The final run must pass before qualification is complete.

## Remaining limitations

Results are local fixture measurements. Live provider behavior, Internet
latency and source freshness are not established. SQLite logical quotas do
not bound physical WAL and filesystem overhead. Browser application controls
do not guarantee OS-level isolation. PDF parser resource isolation remains
unavailable. Crawl pause/resume is process-local. Native macOS CI uses Intel;
ARM64 is cross-compiled locally. The optional tokenizer may download its
encoding data on first use. No Milestone 9 integration is included.
