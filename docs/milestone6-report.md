# Milestone 6 — Crawling

## Independent audit status

The implementation was audited against [ROADMAP](../ROADMAP.md) and
[SPEC](../SPEC.md) on Linux amd64, based on
`caef230b3adbab7d84a8c96c74f653e32d6d1564`. The corrected implementation
passes the local checks below and the native implementation CI run recorded
in the qualification evidence section.

## Findings and corrections

| Severity | Finding | Correction and evidence |
|---|---|---|
| High | Multiple Cache-Control or X-Robots-Tag fields could hide private/noindex directives. A private Chromium subresource could also be missed. | Combine all field values in the crawler and browser sensitivity tracking. HTTP and sandboxed Chromium regression tests cover repeated fields. |
| High | Previously indexed content could survive a later restrictive response. | Public crawls transactionally revoke matching document revisions and known HTTP keys, including restricted HTTP errors. Generation checks prevent older writes from restoring them. Private crawls leave public storage untouched. Tests cover revocation, superseded generations and subsequent writes. |
| High | Encoded separators, dot segments and repeated escaping could disagree with server path normalization and robots rules. | Reject ambiguous paths, malformed query escapes and multiply encoded query keys. Regression tests cover encoded traversal and separators. |
| Medium | First-discovered depth could hide reachable descendants in DFS or relevance order. | Track the shortest discovered depth, discard superseded queued paths, and re-expand a previously fetched page when reached more directly. Refetches count against page limits. A local graph test proves reachability. |
| Medium | Monitoring counted completed work as attempted and omitted in-flight pages. | Count dispatches, report in-flight pages and update pending counts at dispatch. A blocked-server test checks live snapshots and cancellation. |
| Medium | Concurrent pacing and Retry-After handling needed a shared dispatch deadline. | Recheck the deadline after waking and honor Retry-After across workers. Deterministic clock-based pacing checks and cancellation tests cover the gate. |
| Medium | Failures concealed HTTP and security causes. Session errors were unstructured and session-level crawl flags were ignored. | Return stable failure codes, HTTP status and retryability where available. Session commands return structured errors and reject misplaced crawl options. CLI tests cover the session lifecycle. |
| Medium | Non-UTF-8 HTML links were decoded as raw bytes. | Decode with the response charset under a bounded reader. A Latin-1 fixture verifies the destination URL. |

Additional tests exercise root robots denial without seed or sitemap dispatch,
redirect loops and private destinations, process termination and SQLite reopen,
clear during a crawl, and recovery on the next crawl. The existing shared
connection-time DNS pinning test verifies mixed-address rejection and dialing
the validated address.

## Acceptance evidence

| ROADMAP criterion | Local evidence |
|---|---|
| Scope and bounds | Domain/subtree and relevant external discovery tests, redirect checks, page/depth/time/byte/output limits and trap fixtures. |
| BFS, DFS, relevance | Deterministic local graph tests including shorter-path rediscovery. Search seeds preserve the supplied query. |
| Sitemaps and deduplication | Robots-advertised and fallback sitemap tests, bounded XML parsing, URL normalization and identical-body deduplication. Canonical links are reported as hints. |
| Compact index and recall | Public API tests retrieve stored revisions. Private/noindex responses are excluded and revocation is tested. |
| Background lifecycle | Start, snapshot, pause/drain, resume and cancel tests, including sitemap pause and CLI JSON lines. Process termination loses the frontier. |
| Cross-domain policy and partial failure | Tests cover denied redirects, private-network rejection, robots failures, retries and structured per-URL errors. |

The locally verifiable criteria have evidence above. Native execution results
are recorded in the qualification evidence section.

## Security and limitations

HTTP redirects and intercepted browser requests pass the crawl scope and robots
checks and use the shared network client. The shared dialer validates resolved
addresses and dials the validated IP. The Chromium smoke test ran with its
sandbox enabled. Browser controls are application-level and do not guarantee
OS-level network or memory isolation.

Robots errors fail closed except 404/410, which permit crawling. Robots,
sitemaps, redirects and browser subrequests consume the crawl budgets.
Response-body accounting excludes headers and protocol overhead. Failed reads
are charged conservatively. Search seeding is explicitly requested and occurs
before the crawl budget starts. Pacing is per job, with shared network
cooldowns also applied.

Pause/resume is process-local. A killed process loses its frontier. The
termination test kills a child during a later fetch and verifies that the
previously committed document is recoverable after reopening SQLite.
Revocation advances the shared storage generation and can supersede other
in-flight writes. It removes known keys and document revisions, and does not
promise secure disk erasure or discovery of every historical URL alias.

Relevance is lexical and concurrent batches may differ from sequential
priority order. Canonical hints alone do not establish equivalent content.
Only identical fetched bodies are deduplicated. HTTP crawling fetches fresh
pages and does not use cached validators; the existing extraction path provides
conditional validation. Offline crawling is refused because robots policy
cannot be freshly checked. The existing [PDF resource limitation](milestone3-report.md)
still applies. Chromium is optional and starts a separate session per page.

## Verification

[Audit checks](milestone6-audit-checks.txt) record the final local runs.

- gofmt, `go mod verify`, `go vet ./...`, `go build ./...` passed.
- `go test -count=1 ./...` and `go test -race -count=1 ./...` passed.
- Windows amd64 and macOS arm64 test binaries cross-compiled. They were not
  executed on those platforms.
- Four 3-second fuzz smoke runs passed: `FuzzNormalize`, `FuzzRobots`,
  `FuzzSitemap` and `FuzzRobotsPath`.
- Sandbox-capable Chromium passed `TestChromiumCrawlGuard` on Linux.
- `TestDialPinsResolvedAddresses` passed its pin and mixed-address cases.
- `govulncheck@v1.11.0` reported no vulnerabilities. `git diff --check` passed.

## Independent benchmark

[Final raw runs](../benchmarks/results/milestone6-audit-final.txt) use
`go test ./internal/crawl -run '^$' -bench '^BenchmarkCrawlLocal$' -benchmem -count=3`.
Each iteration starts a new HTTP crawl over four local pages and one robots
request. The server and network client are reused. The benchmark uses a stub
processing callback, disables sitemaps and does not measure extraction,
storage, Chromium or real-site throughput.

On Linux amd64, Intel Core i3-1315U, 8 logical CPUs, Go 1.27.5, the runs
measured 0.988–1.007 ms/op, 133–135 kB allocated/op and 817 allocations/op.
Earlier measurements are retained in
[original runs](../benchmarks/results/milestone6-crawl-final.txt) and
[pre-final audit runs](../benchmarks/results/milestone6-audit-crawl.txt).
The changed workload implementation and uncontrolled machine load prevent a
causal performance comparison.

Go benchmark B/op and allocs/op measure allocations, not resident memory.
The separate Linux [RSS run](../benchmarks/results/milestone6-audit-rss-final.txt)
using [the sampling script](../benchmarks/crawl-rss.sh) observed a process
VmHWM of 23,352 KiB. This includes the Go runtime and local server and is a
sampled high-water observation, not a per-operation memory guarantee.

## Dependencies

No new modules were introduced. Existing x/net HTML charset/tokenization and
public-suffix support remain covered by the BSD-3-Clause notices.

## Native qualification evidence

The initial implementation `57e182cde3c01e1139fdf81f8e2bd2dc795c3a1a` passed
[CI run 50898791160](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50898791160).
The first documentation commit `1484ab38fe07b5618cd6fc5815b79d0e1c0374e3`
exposed an intermittent Windows SQLite BUSY failure in
[run 50899806147](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50899806147).
The correction retries contended transaction starts with a bounded,
cancellable delay, before any writes occur. A regression test holds a
separate SQLite writer lock and checks recovery after release.

Final implementation `eed2df04e7ce35fbf7ad5f951817cedbd1439f2b` passed
[CI run 50900819202](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50900819202).
That run checked this exact SHA.

| Check | Ubuntu | Windows | macOS Intel |
|---|---|---|---|
| Formatting, modules, vet, build, full tests | Passed | Passed | Passed |
| Race tests | Passed | Passed | Passed |
| Sandboxed Chromium tests | Passed | Passed | Passed |

The Ubuntu vulnerability scan passed. The native Chromium job logs show
`TestChromiumCrawlGuard` passing on each platform, alongside the browser
integration tests. These results establish native execution on the hosted
runners, with the application-level isolation limitations described above.

The final documentation commit records the successful implementation run.
Its own SHA and CI run are available from the
[qualification branch CI history](https://github.com/ZianConradie/FeatherBrowser/actions/workflows/ci.yml?query=branch%3Acodex%2Fmilestone-6-qualification).
A commit cannot embed its own SHA or the URL of its subsequent push run.
