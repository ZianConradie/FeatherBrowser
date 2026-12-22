# CLI reference

Status: Milestone 6 implementation. Browse, session and crawl are functional
alongside search, extract, cache, config, doctor and version. Serve and MCP
remain stubs. See the [crawl guide](crawl-usage.md) and
[browser guide](browser-usage.md) for commands and JSON-lines sessions. Help is available through `--help`.

## Global conventions

- Plain output is the default and writes results/content to **stdout**.
- Errors, progress, partial warnings and plain-mode diagnostics go to
  **stderr**. `--json` returns a structured response/error as JSON on stdout or
  stderr respectively.
- Structured errors have `{"error":"CODE","message":"...","retryable":bool}`.
- Exit codes: `0` success, `1` operation failure, `2` usage/invalid argument,
  `3` not implemented.
- Common flags accepted by commands: `--config PATH`, `--json`, `--offline`,
  `--allow-private-network`, `--timeout DURATION`, `--max-response-bytes N`,
  `--max-decompressed-bytes N`, `--max-redirects N`, `--max-concurrent N`,
  `--tls-ca-file PATH`, `--cache-dir PATH`, `--log-level LEVEL`, `-h/--help`.
- Configuration precedence: request/CLI > environment (`FEATHERBROWSER_*`) >
  TOML file (`--config` / `FEATHERBROWSER_CONFIG`) > built-in defaults.
  Relevant extraction keys: `extract.format` (`markdown|plain|json|html`,
  default `markdown`) and `extract.max_chars` (positive Unicode code point
  budget, default `12000`, provisional).

## `extract`

```sh
featherbrowser extract [options] <url>
```

Fetches one URL through the shared bounded network client and runs the
deterministic staged extraction pipeline: fetch → parse → clean → extract →
normalize → optimize → render/return. Flags may appear before or after the URL
(use `--` to end option parsing).

Supported input formats (detected from content type, extension, magic/ZIP
sniffing): HTML/XHTML, plain text, Markdown, JSON, XML/RSS/Atom, CSV, PDF,
DOCX, PPTX. Invalid or unsupported binary input returns a structured error
(`PARSE_ERROR` / `UNSUPPORTED_FORMAT`). DOCX/PPTX are converted to structured
Markdown preserving headings, paragraphs, lists, tables, links and image
alt text/text boxes. Images expose URL/alt/title metadata; binary image content
is not extracted.

Options:

| Flag | Meaning |
|---|---|
| `--format markdown\|plain\|json\|html` | Output rendering (default from `extract.format`, else `markdown`). |
| `--mode raw\|full\|main\|focused` | Extraction mode (default `main`, or `focused` when `--query` is non-empty and mode is omitted). `raw` returns original response bytes (UTF-8 text, or base64 for binary) and overrides conversion. |
| `--query TEXT` | Query for deterministic focused extraction. Query is never rewritten or expanded; selection uses lexical section scoring with previous-section context and no model. |
| `--max-chars N` | Maximum Unicode code points in final `content` (must be positive). Never exceeded on successful output. |
| `--page N` | 1-based character-bounded page number. Out-of-range returns `INVALID_ARGUMENT`; 0 is not accepted on the CLI (omit the flag for optimized single response). |
| `--section ID` | Retrieve a specific stable section ID (repeatable; emitted in document order). Unknown IDs return `INVALID_ARGUMENT`. |
| `--include-comments` | Include comment/respond regions that are excluded by default. |
| `--include-navigation` | Include navigation/menu/breadcrumb/TOC regions that are excluded by default. |
| `--diagnostics` | Attach optional diagnostics. In plain mode diagnostics JSON goes to stderr; in `--json` mode it is inside the response envelope. |
| `--json` | Return the full `ExtractResponse` JSON envelope on stdout. |

Default exclusions include scripts/styles/hidden/embedded media, advertisements,
cookie/consent banners, popups/modals, repeated site footers/headers outside
content, social/share/sidebar/related noise and comments (unless opted in).
Content is treated as untrusted: extracted output is escaped/rendered as
content, not executed; source wording is preserved (no paraphrasing).

Focused mode emits explicit `[... section omitted: ...]` markers and records
`omissions`; budget trimming also marks omitted sections/partial blocks. Omissions are reported in the response metadata. JSON format is
always valid JSON on success (budgets too small for the JSON wrapper return
`INVALID_ARGUMENT`); HTML output is a clean semantic `<article>` fragment and
may fall back to an empty fragment rather than truncated tags.

Response fields (`--json`): `url`, `final_url`, `document_id`, `revision`,
`title`, `author`, `published_at`, `retrieved_at` (UTC), `source_format`,
`format`, `mode`, `content`, `omitted`, `omissions`, `sections`, `page`,
`total_pages`, `diagnostics` (optional), `character_size`.

Error codes specific to extraction: `UNSUPPORTED_FORMAT`, `PARSE_ERROR`,
`HTTP_ERROR`, plus shared `INVALID_ARGUMENT`, `OFFLINE`,
`PRIVATE_NETWORK_BLOCKED`, `RESPONSE_TOO_LARGE`, `DECOMPRESSED_TOO_LARGE`,
`UNSUPPORTED_ENCODING`, `RATE_LIMITED`, `TOO_MANY_REDIRECTS`,
`INVALID_REDIRECT`, `NETWORK_ERROR`, `TIMEOUT`, `CANCELED`,
`SERIALIZATION_ERROR`, `INTERNAL_ERROR`.

Examples:

```sh
featherbrowser extract https://example.com/article
featherbrowser extract --format plain --max-chars 2000 https://example.com/article
featherbrowser extract --json --query "configuration variables" https://example.com/docs
featherbrowser extract --json --section sec_abc123def4 https://example.com/docs
featherbrowser extract --json --max-chars 400 --page 2 https://example.com/article
featherbrowser extract --json --allow-private-network http://127.0.0.1:8080/page
featherbrowser extract --json --include-comments --include-navigation https://example.com/post
```

## `search`

```sh
featherbrowser search [options] <query...>
```

Keyless providers: `wikipedia`, `wikinews`, `github`, `stackexchange`,
`freeserp`, `tavily`. Flags: `--mode auto|selected|all`, `--providers LIST`,
`--category CATEGORY`, `--depth quick|standard|deep`, `--max-results N`,
`--force-refresh`, `--attribution`, `--json` plus common flags. Query text is
passed unchanged to providers. Flags may appear before or after the query.
Plain output is compact ranked results; `--json` returns search results,
provider statuses, `partial`, `cache_status`, `retrieved_at` and metadata.
The shared store is persistent when `cache.dir` / `--cache-dir` is set
(the CLI defaults to the user cache directory). See `docs/milestone2-report.md`
for provider details and limitations.

## `config`

Prints effective configuration as TOML by default or JSON with `--json`.
Common flags override configuration values (for example `--timeout`,
`--offline`, `--allow-private-network`, `--max-response-bytes`).

## `doctor`

Prints foundation readiness and capability rows (`available`,
`not_implemented`) in plain text or JSON with `--json`. Extraction reports
`available` with supported input format list; search providers report
`available`; later-milestone capabilities report `not_implemented`.

## `version`

Prints `featherbrowser <version>`.

## Not implemented

`serve` and `mcp` return structured
`NOT_IMPLEMENTED` (exit code 3). No HTTP API/MCP interfaces exist yet.

## Cache

~~~sh
featherbrowser cache stats
featherbrowser cache search --limit 10 "literal terms"
featherbrowser cache recall doc_ID [rev_ID]
featherbrowser cache revisions doc_ID
featherbrowser cache diff doc_ID rev_OLD rev_NEW
featherbrowser cache clear --expired
featherbrowser cache clear
~~~

Cache commands emit plain output on stdout by default. Use --json for structured
output. Clear deletes shared records, or only
expired records with --expired. Recall and diff never access the network.
Search returns excerpts of indexed revisions. Extraction accepts --private
to keep that request in client-local memory. Since the CLI is one-shot,
private data does not survive the invocation.

The CLI defaults to the user cache directory under
featherbrowser/search-cache. Override it with --cache-dir or
FEATHERBROWSER_CACHE_DIR. TOML [cache] supports enabled, ttl,
dir, mode (auto, private, stateless), max_bytes, max_entries and
revisions. FEATHERBROWSER_CACHE_MODE overrides the mode. Private mode
ignores the directory. Stateless mode disables cache reads and writes.


## HTTP, MCP and batches

`serve [--listen HOST:PORT] [--tls-cert PATH --tls-key PATH]` runs the
local HTTP API. Non-loopback listeners require TLS and
`FEATHERBROWSER_API_TOKEN`. `mcp` serves MCP over stdin/stdout.
`batch [--progress] [--json]` reads a JSON batch from stdin.
`crawl --progress` writes periodic progress to stderr. Use
`help COMMAND --json` for machine-readable help. See the
[interface guide](interfaces.md) for examples and schemas.
