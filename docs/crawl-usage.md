# Crawling

The CLI and Go API use the same bounded crawler. Crawls are read-only and
respect the shared network security policy. Private addresses are blocked by
default. Use `--allow-private-network` only for explicitly trusted local sites.

## CLI

```sh
featherbrowser crawl https://example.org --max-pages 20 --max-depth 2 --json
featherbrowser crawl https://example.org/docs --scope subtree --order dfs
featherbrowser crawl https://example.org --scope unrestricted --order relevance --query "climate research"
featherbrowser crawl --help
```

Plain output lists URL, document ID, revision and title as tab-separated
fields. Failures and warnings go to stderr. JSON returns the complete crawl
result on stdout, including partial results. Invalid options produce an error
on stderr. Use `cache` or `Client.Recall` to retrieve indexed content.

| Option | Meaning |
|---|---|
| `--scope domain\|subtree\|unrestricted` | Default is the root's registrable domain, including subdomains. Subtree also requires the same scheme and authority and a path beneath the root. Unrestricted requires a query and follows external domains only when a discovered URL or link label matches it. |
| `--order bfs\|dfs\|relevance` | Breadth-first by default. Depth-first dispatches one page at a time. Relevance scores URL and link text against the unchanged query. |
| `--query TEXT` | Lexical relevance terms for ordering and external discovery. |
| `--search-query TEXT` | Explicitly call search with this unchanged query for additional in-scope seeds. This is a network request and may use the search cache. |
| `--max-pages N`, `--max-depth N` | Attempted pages, including failures, and link depth. Root is depth zero. Defaults are 50 and 2. |
| `--workers N` | Concurrent page fetches, 1–32, default 4. Chromium is limited to 4. |
| `--max-requests N`, `--max-bytes N` | Bounds including robots, sitemaps, redirects, retries and browser requests. Defaults are 40 × max-pages + 100 (capped at 100000) and 64 MiB. |
| `--max-output-chars N` | Unicode code point budget for the compact JSON result, default 65536. |
| `--max-duration DURATION`, `--request-timeout DURATION` | Wall-clock job and per-request limits. Defaults are 5 minutes and the configured network timeout. |
| `--delay DURATION`, `--retries N` | Minimum per-origin spacing and safe GET retry count, 0–2. Defaults are 250 ms and zero. Robots crawl-delay can increase spacing. |
| `--engine http\|chromium`, `--executable PATH` | HTTP is default. Chromium requires a separately installed sandbox-capable browser. |
| `--no-sitemaps`, `--private` | Disable sitemap discovery or avoid storing documents. Private crawls cannot request persistent search. |
| `--json`, `--offline` | JSON output or strict offline mode. Crawling is refused offline because current robots policy cannot be verified. |

Sitemaps are discovered from robots.txt, with `/sitemap.xml` as a fallback.
Sitemap indexes, redirects, retries and browser subrequests count against the
same budgets. Robots 404/410 permits crawling; other retrieval failures fail
closed. Page `noindex` prevents storage and `nofollow` prevents link
discovery. Ambiguous path separators, dot segments, repeated path escapes, malformed queries
and common credential query parameters are rejected. URL fragments are
removed, default ports and host case normalized, and query strings preserved.
Canonical links are same-origin hints. Content-identical pages are linked by
`duplicate_of` after fetching, so a misleading canonical does not discard
different content.

## Background CLI

Run `featherbrowser crawl session` and send one JSON object per line. Replies
are JSON lines. IDs belong to the running process. For example

```json
{"op":"start","request":{"url":"https://example.org","max_pages":10}}
{"op":"status","id":1}
{"op":"pause","id":1}
{"op":"resume","id":1}
{"op":"wait","id":1}
{"op":"close"}
```

`cancel` requests cancellation. Pause drains in-flight work before entering
`paused`; resume continues the in-memory frontier. Wait removes the job from
the session. Closing input or the session cancels remaining jobs. State is not
resumable after process exit. A session retains at most 100 job handles and the
client allows four active jobs.

## Go API

```go
job, err := client.StartCrawl(ctx, featherbrowser.CrawlRequest{
    URL: "https://example.org",
    MaxPages: 20,
})
if err != nil { return err }
snapshot := job.Snapshot()
_ = snapshot
job.Pause()
job.Resume()
result, err := job.Wait(ctx)
if err != nil { job.Cancel(); return err }
for _, page := range result.Index {
    if page.DocumentID != "" {
        doc, err := client.Recall(ctx, page.DocumentID, page.Revision)
        _ = doc
        _ = err
    }
}
```

`Client.Crawl` is the synchronous form. `CrawlJob` provides `Pause`,
`Resume`, `Cancel`, `Done`, `Snapshot` and `Wait`. The start context
controls job lifetime. A canceled wait does not cancel the job; call Cancel
when appropriate. Client.Close cancels and waits for its jobs.

The response contains state, reason, index, failures, request and byte counts,
pending and in-flight page counts, and warnings. Attempted counts include
dispatched pages and shallower rediscovery fetches. Failures expose a code,
optional HTTP status and retryable flag. States include running, pausing, paused, completed,
limited and canceled. Limits and failures can leave partial results. Storage
status distinguishes indexed, private, noindex, duplicate, disabled and failed
indexing. Only indexed pages carry a recallable document ID and revision.
A `Search` request optionally supplies seeds without changing its query.

The byte budget counts the larger of compressed and decoded response bodies.
Failed reads are conservatively charged their reservation. Headers and network
protocol overhead are excluded. Output budgets apply to the structured result,
and the crawler also bounds discovered links, frontier size, sitemap recursion,
robots size, origins and redirects. Browsing uses a fresh Chromium session per
page and may consume substantially more resources than HTTP. Browser controls
are application-level, with shared DNS and connection validation. They do not
provide OS-level network isolation. The documented
[PDF parser resource limitation](milestone3-report.md) still applies.

A public crawl that observes a private, no-store or noindex response revokes
matching previously stored document revisions and known HTTP cache keys.
Explicit private crawls do not modify public storage. Revocation advances the
shared storage generation, so other in-flight writes may be superseded.
HTML link discovery respects the response character encoding.
