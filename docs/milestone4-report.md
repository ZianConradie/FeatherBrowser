# Milestone 4 — Storage

## Status

Implementation independently audited and locally verified on the working tree based on
`6a77faf8892a902beeb796e144080270e84fde72`. The qualification branch contains the audited changes.
Native storage CI passed on the commit identified below. The browser-originated offline criterion cannot be exercised with a real engine until browsing exists. See the independent audit below. No browser,
crawler, HTTP server or MCP implementation was added.

## Implementation and acceptance evidence

| Roadmap criterion | Evidence |
|---|---|
| Persistence, private and stateless modes | SQLite in a configured directory, anchored client-local memory, or no storage. Private requests and authorization use a separate memory database. |
| Shared cache | Search and extraction use the same store through the public client. Search keys retain exact request identity. Legacy search JSON files remain untouched and are not imported. |
| HTTP validation | Local HTTP integration tests exercise ETag, Last-Modified, 304 and changed responses. Responses with unsupported Vary, no-store or public-private directives are not indexed. |
| Revisions and diff | Full cleaned text is indexed by document and revision. Tests cover changed and reverted revisions, retention and missing baselines. Diff returns contiguous changed line ranges. |
| Local search | FTS5 literal-term search over indexed revisions, with bounded excerpts. Recall returns the complete indexed text. |
| Expiry, quota, LRU and clear | Transactional write-time retention and eviction, TTL checks, explicit expired-only and full clear. Tests exercise all of these and index deletion. Expired entries may remain available for offline use until eviction or clear. |
| Offline | Local-server tests verify stale extraction and search hits, misses without requests and no browser request. Browsing remains a stub, so a real browser-engine network interception test awaits Milestone 5. |

The store uses transactional schema initialization and migration, SQLite WAL and full synchronous
commits on local filesystems. Writes atomically update payloads, FTS and
retention. Tests cover simultaneous opens and writes, cancellation, malformed
files and payloads, and a killed subprocess with an uncommitted transaction.
Checksummed compressed data is expanded under a 32 MiB limit. The database is
checked on open and is never automatically discarded on corruption.

## Storage choice and benchmark

The approved alternatives were measured with the same 32 KiB highly
compressible text, same indexed text and same SQLite metadata store. The
sidecar prototype writes and syncs an immutable compressed file before its
metadata transaction, then removes the preceding file. Read benchmarks include
payload verification. Inline storage keeps payload and index changes in one
transaction and avoids orphan-file recovery. Sidecars could suit large
independently streamed blobs, which this workload does not measure.

The recorded Linux amd64 run used an Intel Core i3-1315U, eight logical CPUs,
Go 1.27.5-X:nodwarf5 and 20 iterations per case. Raw output and environment
are in [results](../benchmarks/results/20261221-storage-linux-amd64.txt) and
[environment](../benchmarks/results/20261221-storage-environment.txt).

| Layout | Write ns/op | Read ns/op |
|---|---:|---:|
| Inline | 914448 | 177831 |
| Sidecar | 1560387 | 304031 |

FTS search over 100 small documents measured 208426 ns/op. These are local
measurements, not performance targets. The benchmark uses repeated warm
operations, one synthetic payload and a temporary local directory. It does
not measure cold starts, large varied documents, crash-safe directory sync,
multi-process throughput or disk capacity. The sidecar prototype does not
implement recovery or a production garbage collector. Rerun with
`go test ./internal/storage -run '^$' -bench 'Benchmark(Layout|StoreSearch)' -benchtime=20x -count=1`.
Inline storage was selected for transactional simplicity and the observed
workload. No general speed claim is made.

## Dependencies and licensing

The pinned driver is `modernc.org/sqlite v1.64.0`, with SQLite 3.54.1 and
FTS5. The driver is BSD-3-Clause and SQLite is public domain. The pinned
transitive modules and upstream attribution texts are listed in
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md). The driver supports
pure-Go builds for the target platforms. The alternative
[go-sqlite3](https://github.com/mattn/go-sqlite3) is MIT-licensed but uses CGO
and requires an appropriate native toolchain. The selected driver and its
[upstream notices](https://pkg.go.dev/modernc.org/sqlite) were reviewed for
license compatibility. [SQLite WAL documentation](https://www.sqlite.org/wal.html)
describes the local-filesystem and single-writer constraints. Go module
requirements retain Go 1.26.0 as the minimum.

## Security and limitations

Private and authorization-bearing requests are isolated from shared storage.
Authorization is removed on cross-origin redirects and excluded from JSON.
Do not put secrets in URLs or request public caching for sensitive content.
Private data remains in process memory and is not guaranteed securely erased.
Private records cannot be recalled through shared document APIs.

Logical byte and entry quotas do not include all SQLite index, WAL and free-page
overhead. A separate database page cap limits growth, and a transaction can
temporarily grow the WAL. Use a local filesystem with working SQLite locks.
Clear is logical deletion, not secure erasure. Back up a corrupt database and
its sidecars before manually moving them aside. The store is not encrypted.
Checksums detect accidental payload corruption and do not authenticate data
against a local attacker.

Indexing is best effort and capped at 1,048,576 Unicode code points per
document. Extraction reports not_indexed when indexing cannot complete.
HTTP cache control support is limited to the documented directives; this is
not a general-purpose HTTP proxy cache. The existing
[PDF resource-exhaustion limitation](milestone3-report.md) still applies.
PDF parser resource isolation is not guaranteed.

## Independent audit and corrections

The audit reviewed the source, existing tests, schema, CLI, API, networking,
license records and benchmark implementation. The following defects were
reproduced with regression tests and corrected.

| Finding | Correction and evidence |
|---|---|
| High — no-store data could remain indexed after HTTP expiry or a later error response | Withdrawn entries and document revisions are removed together, including on non-2xx responses. Tests cover expired HTTP entries and 403 responses. |
| High — an older in-flight response could repopulate data after a no-store response or clear | Schema v2 adds a transactionally checked generation. Clear and withdrawal advance it. Older HTTP, document and search writes cannot restore invalidated data. A two-client controlled HTTP test verifies the race. |
| High — unsafe filesystem paths and permissions were accepted | Reject symlink database/sidecar paths, non-directory final paths, and group/world-writable directories or non-private files on Unix. Filesystem tests cover these cases. Windows requires appropriately restricted ACLs. |
| High — SQLite quick_check missed an inconsistent external-content FTS index | Run the FTS integrity check against its content table at open. A test deletes index entries and verifies that reopening fails. |
| Medium — an unrelated unversioned database could be adopted | Reject nonempty unversioned and newer databases before changing journal mode. Test existing data and schema version after rejection. |
| Medium — offline cached content could exceed a newly configured expansion limit | Enforce the current limit on cached bodies. A local-server regression test reopens with a smaller limit. |
| Medium — very long TTLs overflowed Unix nanoseconds | Clamp stored expiry to the representable range. A regression test covers maximum duration. |
| Medium — CLI cache output defaulted to JSON and invalid local queries had inconsistent errors | Restore plain output by default with explicit JSON, validate bounded literal queries and return INVALID_ARGUMENT. Doctor now reports private and stateless modes accurately. CLI and API tests cover these cases. |

Schema v1 to v2 migration runs inside a transaction. Tests verify preservation
of documents and FTS results and rollback on a conflicting migration. Older
search JSON files remain untouched and are not imported. Stop older binaries
before upgrading a shared database because an already-running v1 process
cannot observe the new generation guard.

Concurrent tests use multiple database handles, writers and readers, checking
logical quotas and revision retention. A killed subprocess tests rollback of
an uncommitted write. SQL values are bound parameters and FTS terms are quoted
as literals. Tests exercise SQL/FTS syntax, private and stateless paths, and
separate authenticated requests. The generation is global to each store, so
an unrelated in-flight cache write can be skipped after invalidation.

## Independent benchmark

The audit reran the layout and search benchmarks three times with 20
iterations each on Linux amd64, Intel Core i3-1315U, Go 1.27.5-X:nodwarf5.
The 33,280-byte synthetic payload is highly compressible and the indexed text
is identical in both layouts. Median ns/op across the three runs were

| Layout | Write | Read |
|---|---:|---:|
| Inline | 1,117,550 | 181,896 |
| Sidecar | 1,513,085 | 303,496 |

FTS search median was 255,528 ns/op. Individual search trials ranged from
219,760 to 617,452 ns/op. Sidecar reads varied substantially, including one
155,353 ns/op trial. These measurements do not establish a general speed
advantage. Inline remains preferred for atomic payload/index updates and
simpler recovery. The prototype syncs the sidecar file but does not implement
directory sync or crash-safe garbage collection. Startup and cleanup are
excluded from timing. Raw results are in
[the audit benchmark](../benchmarks/results/20261221-storage-audit-linux-amd64.txt).
Rerun with go test ./internal/storage -run '^$' -bench 'Benchmark(Layout|StoreSearch)' -benchtime=20x -count=3.

## Verification and acceptance decision

[Audit command output](milestone4-audit-checks.txt) records formatting,
module verification, vet, build, uncached tests, race tests, govulncheck
v1.11.0, three fuzz smoke targets and the Go 1.26.0 test suite. The scan found
no vulnerabilities. Windows amd64 and macOS arm64 builds and test-binary
compilation passed. The cross-compiled tests were not executed.

The storage behavior is locally verified with the corrections above.
Native Linux, Windows and macOS CI passed for the corrected implementation as
recorded below. The browser-originated offline test remains outstanding because
the browser is a stub. No actual browser traffic can occur in this milestone,
but enforcement by a future engine has not been demonstrated. Therefore the
full native qualification gate cannot yet be declared satisfied.

Security limits remain. Filesystem checks assume a trusted directory and
parent paths and cannot defeat a local attacker able to race filesystem
operations. Windows ACLs require operator configuration. The database is
unencrypted, clear is logical deletion, and WAL and filesystem overhead can
exceed the logical quota. FTS integrity checks on open can increase startup
cost for large stores. Existing PDF resource-exhaustion limitations remain
as documented in [Milestone 3](milestone3-report.md).

## Qualification requirements and deferred work

Browser-originated offline enforcement remains unverified. A future engine
must deny external traffic before navigation and across subresources, frames,
workers, service workers, WebSockets, WebRTC and browser background services.
A page-level offline emulation setting alone is insufficient evidence. Test
against a controlled server and network-level observation, including attempted
connections from browser processes. The current browser is a stub.
[Chromium Network protocol](https://chromedevtools.github.io/devtools-protocol/tot/Network/)
documents per-request emulation and separate service-worker and P2P controls.

SQLite logical quotas cover compressed payloads and indexed text. Database
pages have a separate growth limit, which cannot shrink an already larger
file. WAL, shared memory, indexes and filesystem allocation can exceed the
logical limit. SQLite checkpoints recycle WAL space subject to active readers.
A hard total-disk limit requires an OS filesystem quota or dedicated volume.
See [SQLite pragmas](https://sqlite.org/pragma.html#pragma_max_page_count)
and [WAL documentation](https://www.sqlite.org/wal.html).

Windows directory creation inherits ACLs and Go permission bits do not
establish a restrictive Windows DACL. Use a dedicated directory under the
current user's protected local application data. Inspect its ACL and the
database and sidecar ACLs with PowerShell Get-Acl or icacls. For a new empty
directory, an administrator or its owner can remove inherited ACEs and
grant the intended user inheritable access using icacls. Review explicit
ACEs as well, and retain any required system or backup access under local
policy. Existing files need separate inspection. See
[Windows file security](https://learn.microsoft.com/en-us/windows/win32/FileIO/file-security-and-access-rights)
and [icacls](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/icacls).
Native ACL enforcement has not been automated or verified on Windows.

## Qualification evidence

Implementation commit `be4e2700052917a790093ddb548b47475f2d5e9c` includes the
Windows LRU correction. The initial Windows test exposed equal clock timestamps
and incorrect eviction. Access order now advances transactionally in SQLite,
with a regression test for equal and backward clocks. The subsequent CI-only
commit `970497b24a87cd77865a9f0e8f132bc409e54a3d` selects the native Intel
macOS runner after the default macOS jobs remained queued.

[Native CI run 50837392949](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50837392949)
tested `970497b24a87cd77865a9f0e8f132bc409e54a3d`, including the complete
implementation. Ubuntu, Windows, macOS 15 Intel, Ubuntu race detection and
Ubuntu vulnerability scanning all passed. The corrected code also passed
local module verification, vet, build, uncached tests and race tests.

The final documentation commit is the commit containing this evidence.
Its exact SHA can be retrieved with
`git log -1 --format=%H -- docs/milestone4-report.md`. Its native run is
available through the [qualification branch CI history](https://github.com/ZianConradie/FeatherBrowser/actions/workflows/ci.yml?query=branch%3Acodex%2Fmilestone-4-qualification).
The run must pass on that exact commit before qualification is complete.

Acceptance status follows the evidence table above. Persistence and isolation,
shared caching, HTTP validation, revisions and diff, local search, quota,
expiry, LRU, clear and comparative storage and licensing review passed.
Offline cache retrieval and stale indication passed for implemented clients.
Browser-originated zero-network enforcement remains unverified until a real
browser engine exists. Full roadmap acceptance therefore remains conditional
on that deferred criterion. Windows ACL enforcement requires operator setup
and has not been demonstrated automatically.

## Repository hygiene

The protected planning transcript is excluded from qualification commits.
