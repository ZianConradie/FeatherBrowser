# Milestone 3 — Extraction qualification report

Date: 2026-12-21
Base commit: `9ef4eda20230eeb5a0438e0b010235a5d0d01d64`
Status: **Implementation passed native CI. PDF resource-exhaustion risk remains documented.**

The implementation and audit were committed on the qualification branch as
`d91cdaff9f36e11449231a9496fd03401be1afde`. All five native CI jobs passed
for that SHA. The final documentation commit is verified separately by CI.

## Implementation

The CLI and typed Go API share the deterministic fetch, parse, clean, extract,
normalize, optimize and render pipeline. Input formats include HTML, text,
Markdown, JSON, XML/RSS/Atom, CSV, PDF, DOCX and PPTX. Output formats include
Markdown, plain text, JSON and semantic HTML. Raw mode returns the source
representation, using base64 for non-text bytes. Main, full and focused modes
support Unicode code-point budgets, explicit omission metadata, section
retrieval, pagination and provenance. The focused mode uses lexical matching
without changing the query.

The stage interfaces are internal. See the [CLI reference](cli-reference.md),
[Go API reference](go-api-reference.md) and [architecture](architecture.md).
The [roadmap](../ROADMAP.md) defines the acceptance gate.

## Independent review

- Checked the CLI/API paths, format detection, rendering, budgeting, pagination,
  cleaning, parsers, fixtures and fuzz targets. Added regression tests for
  mixed XML text ordering and invalid document roots. XML now preserves
  interleaved source text.
- Unreadable PDF pages and PPTX slides now produce omission metadata. PDF page
  labels retain source page numbers. PPTX slide decompression has a cumulative
  64 MiB bound. Office XML text accumulation avoids repeated string copying.
- Reject URL userinfo in shared URL validation and avoid echoing malformed URLs
  in errors. Added a regression test. The plain-text budget fallback now
  includes an omission marker, shortened if necessary.
- Corrected the benchmark module's Go minimum and the verification script's
  formatting check. Updated benchmark JSON validation to use the JSON parser.
- Earlier reports incorrectly attributed native qualification to uncommitted
  changes. The CI table identifies the exact commits actually tested.

## Go and dependencies

The minimum supported module version is **Go 1.26.0**. The selected
`golang.org/x/net` and `golang.org/x/text` module files both declare Go
1.26.0. The PDF module declares Go 1.24.1 and TOML declares Go 1.18.
The benchmark module also declares 1.26.0. Go 1.27.5 was used for the default
local checks and the vulnerability tool. The Go 1.26.0 test is recorded below.

| Module | Version | License |
|---|---|---|
| github.com/BurntSushi/toml | v1.6.0 | MIT |
| github.com/ledongthuc/pdf | v0.0.0-20261209143936-5d80f2d4399e | BSD-3-Clause |
| golang.org/x/net | v0.64.0 | BSD-3-Clause |
| golang.org/x/text | v0.44.0 | BSD-3-Clause |

License copies and attribution are in [licenses](../licenses/) and
[third-party notices](../THIRD_PARTY_NOTICES.md). Compared the extraction
license copies with the selected module files. The dependency graph also
contains upstream module-only requirements. The runtime imports are limited
to the modules above.

The initial detailed scan of x/net v0.62.0 reported module-level advisories
GO-2026-7052 and GO-2026-7051 with no reachable affected symbols. Updated to
v0.64.0, which fixes both, and the required x/text v0.44.0. No findings were
suppressed. Final scan result is recorded below.

## Benchmark evidence

Historical files in [benchmarks/results](../benchmarks/results/) were preserved.
The two extraction outputs show one iteration per case and no allocation
columns. The environment file records Linux/amd64, an Intel Core i3-1315U,
Go 1.27.5-X:nodwarf5 and base commit 9ef4eda. This agrees with the local
hardware and toolchain, but the files do not identify the dirty source snapshot
or prove the commands used. The first filename contains “foundation” despite
including extraction cases. These observations cannot establish a speedup.
The report's earlier five-run methodology does not describe those files.

The reproducible fixture benchmark command is
`cd benchmarks && go test -run '^$' -bench '^BenchmarkExtract' -benchmem -count=5`.
It uses a static fetcher and measures in-process work, excluding Internet
latency. See [methodology](benchmark-methodology.md). The corpus tests assert
specific retained strings and excluded noise across 15 local fixtures,
including articles, documentation, forums, repository and multilingual HTML,
structured data and office/PDF files. These assertions assess selected
examples, not whole-document recall or precision. No comparative performance
or quality superiority is claimed.

## Native CI evidence

| Run | SHA | Ubuntu | Windows | macOS | Race | Vulnerabilities |
|---|---|---|---|---|---|---|
| [50823998873](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50823998873) | d91cdaff9f36e11449231a9496fd03401be1afde | pass | pass | pass | pass | pass |
| [50794819250](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50794819250) | 9ef4eda20230eeb5a0438e0b010235a5d0d01d64 | pass | pass | pass | pass | pass |
| [50794582743](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50794582743) | c480c20f5f81fbb68b19ae233d5dd186cc28893a | pass | pass | pass | pass | pass |

Inspected the actual run jobs using `gh run view`. Run 50823998873 was triggered
by a push of the implementation SHA shown above. The two older runs cover
previous commits only. Cross-compilation is supplemental to native execution.

## PDF security assessment

The pinned `ledongthuc/pdf` source was inspected locally. In `read.go`,
`Value.Reader` applies filters, including a streaming zlib decoder for
`FlateDecode`. Filter chains can expand data beyond the encoded length.
Cross-reference and object-stream resolution also read decoded streams during
parsing. In `ps.go`, `Interpret` creates its own stream readers, and
`Page.Content` in `page.go` accumulates positioned text per character.
There is no caller-supplied decoded-byte, allocation or operation budget.
The library has some structural depth/count checks, which do not bound
expanded bytes or total memory.

The application now checks cancellation on source reads and after library
calls, bounds its own post-decoding run processing, and uses binary search
for baseline grouping. The run cap is checked **after** `Page.Content` returns.
Regression tests cover compressed versus uncompressed text, cancellation and
baseline ordering. Existing page/output limits remain in place.

These controls do not enforce a hard decompression, memory or CPU bound.
Wrapping the original `ReaderAt` only observes encoded input reads.
Wrapping a particular `Value.Reader` with `io.LimitReader` can bound that
reader's output but cannot intercept the library's internal readers or
allocations during opening and extraction. A context timeout cannot stop a
library call operating on decoded data. A goroutine timeout would leave that
work running. Go's memory limit is soft and process-wide.

### Alternatives and decision

- [pdfcpu](https://github.com/pdfcpu/pdfcpu) is Apache-2.0 and documents
  configurable [stream and object limits](https://pdfcpu.io/config/config_limits/).
  These limits are not a total process budget. Its page-content extraction
  API does not by itself replace the positioned text used here. A replacement
  would require text/layout conversion and corpus, licensing and security
  qualification. A separate preflight parser would not bound a second parser.
- [UniPDF](https://docs.unidoc.io/unipdf/overview/) offers text extraction and
  documents [decoded-stream protections](https://unidoc.io/post/unipdf-security-advisories-v5-2-0/).
  Its commercial licensing and deployment terms require review before adoption.
- A separately isolated worker with operating-system resource controls could
  enforce stronger limits. Packaging and enforcing those controls across the
  CLI and embedded Go API on all three platforms remains a separate design
  decision. No worker or replacement dependency was introduced.

The current dependency is retained to preserve tested extraction behavior.
Untrusted PDFs can still exhaust process resources, including before the
application's output limits apply. A small compressed input can trigger
disproportionate memory or processing use. Deployments requiring a hard
resource boundary should isolate PDF processing externally or avoid accepting
untrusted PDFs in the application process.

## Remaining limitations

PDF extraction is best-effort, without OCR. The internal resource limitation
described above remains open.

Office conversion covers common text, headings, lists, tables and image
metadata, with advanced layout and embedded objects outside scope. Browser/JS
rendering, legacy binary Office formats, shared storage and revision diffs are
not implemented here. Numerical limits remain provisional implementation
choices. No release artifacts were produced.

## Local verification

On Linux/amd64, Go 1.27.5-X:nodwarf5:

| Check | Result |
|---|---|
| gofmt | Pass, no files listed |
| go mod verify | Pass |
| go vet ./... | Pass |
| go build ./... | Pass |
| go test -count=1 ./... | Pass |
| go test -race -count=1 ./... | Pass |
| Eight fuzz targets, 10 seconds each, two workers | Pass |
| Windows/amd64 cross-build | Pass |
| macOS/amd64 cross-build | Pass |
| govulncheck v1.11.0 | Pass, no vulnerabilities found |
| git diff --check | Pass |
| Go 1.26.0 go test -count=1 ./... | Pass |

The eight targets are `FuzzHTMLPipeline`, `FuzzJSONParser`,
`FuzzXMLParser`, `FuzzCSVParser`, `FuzzMarkdownAndTextParser`,
`FuzzOfficeParsers`, `FuzzPDFParser` and `FuzzDocumentIdentity` in
`./internal/extract`. The identity target checks URL normalization and JSON
round trips. Fuzz smoke tests do not prove absence of parser defects.
The commands and output for the PDF security revision are retained in
[PDF local checks](milestone3-pdf-local-checks.txt). Earlier checks remain in
[the previous local log](milestone3-local-checks.txt).
The Go 1.26.0 test was run separately using `GOTOOLCHAIN=go1.26.0`.
The targeted PDF and corpus tests also passed, including the new compressed
stream, cancellation and baseline ordering cases.

## Prior benchmark observations

The [environment](../benchmarks/results/20261221T142750Z-extraction-audit-linux-amd64-environment.txt)
and [raw results](../benchmarks/results/20261221T142750Z-extraction-audit-linux-amd64-results.txt)
record the actual command, machine, toolchain, dirty state and source
fingerprint. The fingerprint covers Go and module files under `internal/extract`
and `benchmarks`, not the entire checkout. These measurements predate the PDF
security changes and are not a baseline for the revised implementation.
The command used `-benchtime=100ms
-count=5 -benchmem`. Medians below are descriptive observations from one host.

| Workload | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| Article Markdown | 281309 | 100859 | 1051 |
| Docs focused | 200353 | 81996 | 872 |
| HTML budget | 144521 | 63461 | 654 |
| Pagination page | 236528 | 109653 | 994 |
| JSON budget | 41235 | 41033 | 185 |
| Corpus HTML | 263666 | 101057 | 1051 |
| Corpus Markdown | 24378 | 30304 | 134 |
| Corpus text | 12741 | 16056 | 54 |
| Corpus JSON | 34058 | 39165 | 180 |
| Corpus XML | 34448 | 22472 | 277 |
| Corpus CSV | 16769 | 20384 | 92 |
| Corpus DOCX | 159324 | 64280 | 1076 |
| Corpus PPTX | 135323 | 65666 | 1043 |
| Corpus PDF | 186676 | 195018 | 997 |

The tests check selected useful strings and excluded noise independently of
these timings. Different formats use different fixtures, so their timings
cannot establish relative efficiency. No comparison to another product,
network latency or regression threshold is established.

## Qualification decision

**Implemented** — extraction is available through the CLI and Go API.

**Locally verified** — the checks above passed on Linux.

**Native CI** — implementation commit `d91cdaff9f36e11449231a9496fd03401be1afde`
passed Ubuntu, Windows, macOS, race and vulnerability jobs in
[run 50823998873](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50823998873).
The subsequent documentation-only commit receives its own push CI run.

**Residual security limitation** — PDF parsing can exhaust process resources
inside the dependency. Hard resource isolation is not guaranteed. Native CI
does not establish a hard resource bound. Deployments handling untrusted PDFs
need external isolation or must avoid in-process PDF parsing. A bounded parser
or cross-platform isolated worker remains a future security decision.
