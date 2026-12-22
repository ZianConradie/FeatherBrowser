# Interfaces

The CLI and Go client share the same capability implementations. The HTTP and
MCP adapters call that client as well. No hosted service is required.

## CLI

```sh
featherbrowser help
featherbrowser help crawl --json
featherbrowser doctor --json
featherbrowser serve
featherbrowser mcp
printf '%s\n' '{"items":[{"method":"doctor","params":{}},{"method":"search","params":{"query":"Go context"}}],"workers":2}' | featherbrowser batch --json --progress
featherbrowser crawl --progress --json https://example.org/
```

Ordinary commands write results to stdout and errors, warnings and opt-in
progress to stderr. `--json` selects structured output. Help with `--json`
returns an object containing `command` and `help`. Version returns
`{"version":"..."}` with `--json`. Batch always reads one JSON object from
stdin and writes a JSON array to stdout. MCP reserves stdout for protocol
messages and always uses JSON regardless of `--json`. Serve writes its
listening address to stderr. Errors use `error`, `message`, and `retryable`
fields in JSON mode. Exit codes are 0 for success, 1 for operation failure,
and 2 for usage errors. Existing commands may also use 3 for an unavailable
capability.

Configuration precedence remains explicit command options, environment, TOML,
then defaults. See [CLI reference](cli-reference.md) for capability flags and
[Go API reference](go-api-reference.md) for typed requests.

## HTTP

`featherbrowser serve` listens on `127.0.0.1:8787` by default. Use
`--listen HOST:PORT` to change it. Non-loopback listeners require both
`--tls-cert PATH` and `--tls-key PATH`, and a
`FEATHERBROWSER_API_TOKEN` environment variable containing at least 32 bytes.
Setting that variable also requires bearer authentication on loopback.
Keep tokens out of URLs and logs. Use HTTPS with a trusted certificate for
remote clients. The server rejects cross-origin browser requests and, in
loopback mode, non-loopback peers and Host headers. It does not enable CORS.
A local process can access an unauthenticated loopback server, so configure a
token when local users are not equally trusted.

All endpoints use POST, `Content-Type: application/json`, and one JSON object.
When a token is configured, send `Authorization: Bearer <token>`. Requests
are limited to 1 MiB. The default handler permits eight concurrent requests
and uses a five-minute request timeout. Client disconnects cancel in-flight
work. The server's own configuration controls networking, filesystem access,
offline mode and private-network access. Do not expose a permissive server to
untrusted clients.

```sh
curl -H 'Content-Type: application/json' \\
  -d '{"url":"https://example.org/","max_chars":4000}' \\
  http://127.0.0.1:8787/v1/extract
curl -H 'Content-Type: application/json' -H 'Accept: application/x-ndjson' \\
  -d '{"items":[{"method":"doctor","params":{}}]}' \\
  http://127.0.0.1:8787/v1/batch
```

Endpoints are `/v1/search`, `extract`, `browse`, `interact`, `crawl`,
`recall`, `local_search`, `revisions`, `diff`, `cache_stats`,
`cache_clear`, `doctor` and `batch`, each under `/v1/`. Search, extract,
browse and crawl accept the corresponding Go request JSON fields. Browse
accepts a URL and optional engine. Interact accepts a URL, engine and an
`actions` array using the [browser action schema](browser-usage.md).
Actions that change state require the existing explicit authorization
fields. Server-side executable and profile paths cannot be supplied.

Recall takes `{"id":"doc_...","revision":"rev_..."}` with optional revision.
Local search takes `{"query":"text","limit":20}`. Revisions takes an ID;
diff takes `id`, `from` and `to`. Cache clear requires
`{"authorized":true}`, optionally with `expired_only:true`.

Batch takes `{"items":[{"method":"doctor","params":{}}],"workers":4}`.
Batch methods are search, extract, browse, interact, crawl, recall,
local_search and doctor. It accepts 1–32 items and 0–8 workers, where zero
selects the default. Results
are in input order, with `result` and/or `error` per item. With
`Accept: application/x-ndjson`, batch and crawl stream
`{"progress":...}` lines followed by a `result` or `error` line.
Ordinary requests return one JSON value. Errors use an HTTP error status and
`{"error":{"error":"CODE","message":"...","retryable":false}}`.
A crawl that ends with a partial result can also include `partial`.

### Persistent HTTP handles

Handles are random, process-local identifiers. Clients sharing the server token
share access to its handles. Close handles explicitly when finished. Browser
sessions are private and expire after five minutes idle, with at most four
open. Crawl jobs expire after an hour without access, with at most 16 retained.
Restarting the server loses handles and crawl frontiers.

- `session_open` takes `{"engine":"http"}` and returns `{"id":"..."}`.
- `session_navigate` takes `id`, `url` and optional `tab`.
- `session_read` takes `id`, optional `tab` and `previous` revision.
- `session_action` takes `id`, optional `tab` and an `action` object.
- `session_tab_open`, `session_tab_close`, `session_screenshot` and
  `session_close` take `id` and, where applicable, `tab`. Screenshots
  return base64-encoded PNG bytes in `png` and require Chromium.
- `session_extract` takes `id`, optional `tab` and an `extract`
  request. `session_accessibility` returns the Chromium accessibility tree.
  `session_download` takes `id`, `url` and `authorized:true`, and returns
  base64 data up to 8 MiB. It never accepts a server filesystem path or writes
  a temporary download file.
- `crawl_start` accepts a crawl request and returns an ID.
  `crawl_status`, `crawl_pause`, `crawl_resume`, `crawl_cancel` and
  `crawl_close` take `{"id":"..."}`. Status includes the current index,
  failures and counters. Close cancels unfinished work.

## MCP

`featherbrowser mcp` serves newline-delimited JSON-RPC on stdio using the
2026-07-28 per-request metadata protocol and the 2025-11-25 initialization
handshake. Modern clients can use `server/discover` or call tools directly
with protocol version and client capabilities in `params._meta`. Legacy
clients send `initialize`, then `notifications/initialized`, then
`tools/list` or `tools/call`.
The six tools are `search`, `extract`, `browse`, `interact`, `crawl` and
`recall`. `tools/list` provides their input schemas. Browse and interact
create temporary sessions; interact accepts explicitly authorized actions.
Tool results include text and structured content. Execution failures set
`isError`; malformed protocol requests use JSON-RPC errors.

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"example","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"extract","arguments":{"url":"https://example.org/","max_chars":4000}}}
```

Send `notifications/cancelled` with `{"requestId":2}` to cancel an
in-flight call. Crawl calls can include `params._meta.progressToken` to
receive progress notifications. Calls are bounded to five minutes, eight
concurrent calls, and a provisional token-bucket limit of 16 burst and eight
calls per second. For example, a modern discovery request is
`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`.

Modern requests include `io.modelcontextprotocol/protocolVersion` and
`io.modelcontextprotocol/clientCapabilities` in `_meta`. The server advertises
both versions through discovery. See the [MCP versioning specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/versioning).

## Go batch and embedding

`featherbrowser.Batch` runs a typed function over up to 32 inputs with
bounded workers and an optional serialized progress callback. Results retain
input order and per-item errors. Nonzero partial results returned with an
error are retained. Context cancellation stops new work and marks remaining
items canceled. A panic in an item callback becomes an `INTERNAL_ERROR`
for that item without exposing the panic value.

`pkg/featherbrowser/interfaces` provides `NewHTTPHandler`, `HTTPHandler.Close`
and `ServeMCP` for embedding. Close the HTTP handler before its client.
When exposing the handler outside loopback, configure `HTTPOptions.External`
and a token of at least 32 bytes. The handler rejects requests without TLS
in this mode, so TLS must reach the handler. The embedding application owns listener
security and shutdown. For stdio, cancel the context to stop the server.
