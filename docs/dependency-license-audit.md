# Dependency and license audit

Date: 2026-12-21

## Policy

- Prefer the Go standard library where it adequately satisfies requirements.
- Research candidate implementations before selecting a dependency.
- Pin exact module versions in `go.mod`/`go.sum`; retain license records and
  attribution in `THIRD_PARTY_NOTICES.md` and `licenses/`.
- Do not treat FeatherBrowser's MIT license as implying dependency
  compatibility: verify each dependency's license separately.
- Run `go mod verify`, `go vet` and tests in CI. CI also runs a pinned
  `govulncheck` job. Automated vulnerability checks are expected for dependencies
  and browser/parser components as they are introduced; record tool availability
  and results in the release qualification record.

## Selected dependency

| Module | Version | License | Compatibility | Rationale |
|---|---:|---|---|---|
| `github.com/BurntSushi/toml` | `v1.6.0` | MIT | Compatible with MIT project | Mature TOML decoder with strict undecoded-key reporting needed for approved TOML configuration support; avoids hand-rolling a TOML parser |

Upstream copyright: Copyright (c) 2013 TOML authors. Full license text is copied
verbatim to `licenses/BurntSushi-toml-COPYING.txt`.

## Verification

- `go mod verify` verifies downloaded module content against `go.sum`.
- `go list -m all` lists the complete module graph (includes the selected dependencies and upstream module graph).
- `go.sum` contains pinned checksums for `github.com/BurntSushi/toml v1.6.0`.
- No system-wide tools were installed for Milestone 1.
- Vulnerability scan: `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`
  (govulncheck v1.11.0, downloaded to the Go module cache only, `go.mod` and
  `go.sum` unchanged) reported **No vulnerabilities found.** CI pins the same
  tool version (`govulncheck@v1.11.0`) in `.github/workflows/ci.yml` and runs it
  with patched Go 1.27.5 (satisfying the tool's Go 1.26+ requirement); the test
  matrix uses the Go version declared in `go.mod` (`go 1.26.0`); vulnerability scanning is run with Go 1.27.5.

## Milestone 2 — Search

At Milestone 2, no third-party dependencies were added. The six initial search providers
(Wikipedia/Wikinews MediaWiki Action API, GitHub repository search REST API,
Stack Exchange API 2.3, FreeSerp Global keyless GET API and Tavily Search
documented keyless `POST` mode) are HTTP/JSON public endpoints accessed with
Go's standard library through the existing shared bounded network client; no
SDKs, API keys or paid services are added. Persistent search caching, bounded
retries, Retry-After handling and per-domain cooldown state are also implemented
with the standard library only. Provider terms/quota/attribution research is
recorded in `docs/milestone2-report.md`. `go.mod` and `go.sum` remain unchanged
(`go list -m all` still shows only `github.com/BurntSushi/toml v1.6.0`). `go mod
verify` reported all modules verified, and `go run
golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` with Go 1.27.5 again reported
**No vulnerabilities found.**

## Milestone 3 — Extraction

Research and verification date: 2026-12-21. Selection favored native Go,
bounded/resource-safe parsing, permissive licenses, the module’s minimum Go version and
maintained releases. The extraction pipeline needed HTML5/charset handling and
PDF text extraction; all other supported input formats are parsed with the Go
standard library.

| Module | Version | License | Compatibility | Rationale |
|---|---:|---|---|---|
| `golang.org/x/net` | `v0.64.0` | BSD-3-Clause | Compatible with MIT project; requires Go 1.26+ | HTML5 tree construction (`golang.org/x/net/html`) needed for real-world malformed HTML and charset detection (`html/charset`); maintained Go project dependency, avoids a hand-written HTML parser |
| `github.com/ledongthuc/pdf` | `v0.0.0-20261209143936-5d80f2d4399e` | BSD-3-Clause | Compatible with MIT project; requires Go 1.24.1+ | Native-Go positioned text reader. Application checks cancellation on source reads and between calls and caps output processing. Internal decoded streams remain unbounded. |
| `golang.org/x/text` | `v0.44.0` | BSD-3-Clause | Compatible with MIT project | Indirect runtime dependency for `x/net/html/charset` and PDF text encoding support |

Rejected alternatives considered:

- **PDF: shelling out to Poppler/`pdftotext`, Python or Node tools:** violates
  the native-Go/no-extra-runtime constraint and complicates Windows/macOS
  distribution and resource bounding.
- **PDF: Chromium/browser PDF viewer:** reserved for optional advanced browsing;
  extraction must work standalone without a browser engine.
- **HTML: regex-only extraction:** unsafe/incomplete for malformed HTML,
  entities, tables and nested markup; HTML5 parsing is required for correctness
  and untrusted-input handling.
- **DOCX/PPTX libraries:** standard-library `archive/zip` + `encoding/xml` with
  explicit entry/token/depth/size caps covers the required meaningful structure
  conversion without another dependency; advanced Office features remain
  documented limitations.
- **JSON/XML/CSV/Markdown/plain text libraries:** standard library is sufficient
  and bounded parser code is small and testable.

Dependency metadata:

- `go.mod` language version is `go 1.26.0`, matching the current module graph.
  Direct dependency `golang.org/x/net v0.64.0` and indirect dependency
  `golang.org/x/text v0.44.0` both declare `go 1.26.0`; the older research draft referenced `golang.org/x/net v0.50.0` and `golang.org/x/text v0.34.0` and an incorrect `go 1.24.1` baseline claim.
- `go list -m all` also lists module graph-only entries (`x/crypto`, `x/mod`,
  `x/sync`, `x/sys`, `x/term`, `x/tools`) from upstream module declarations;
  `go mod why -m` reports they are not needed by FeatherBrowser and they are not
  imported.
- License copies: `licenses/golang-x-net-LICENSE.txt`,
  `licenses/golang-x-text-LICENSE.txt`,
  `licenses/ledongthuc-pdf-LICENSE.txt` (all verbatim BSD-3-Clause texts).
- `go mod verify` reported all modules verified.
- Vulnerability scan result is recorded in `docs/milestone3-report.md` (run
  with Go 1.27.5 using pinned `govulncheck@v1.11.0`).

## Milestone 5 — Browsing

Chromedp v0.24.8 and cdproto v0.161.4 are MIT licensed Go modules. The
indirect go-json-experiment/json version in go.mod is BSD-3-Clause. Copies
are in [third-party notices](../THIRD_PARTY_NOTICES.md). Chromedp drives an
installed browser over CDP without Node, Selenium or a paid service. The
browser executable is not distributed with the Go product.

[Chromium](https://www.chromium.org/) is the approved full-browser engine.
Its multi-process architecture and sandbox have operational and memory costs.
[Lightpanda](https://github.com/lightpanda-io/browser) is an independent Zig
browser under AGPL-3.0. [Obscura](https://github.com/h4ckf0r0day/obscura)
describes a Rust headless browser and lists Apache-2.0. Both remain
provisional pending independent compatibility, security and performance
measurements. Their published performance claims were not used as evidence.
[Ego Lite](https://github.com/citrolabs/ego-lite) describes a separate
shared browser application with agent Spaces and an ego-browser integration,
rather than an embeddable lightweight rendering engine. The repository is MIT;
the browser application is a separate download, with macOS and Windows
listed and Linux on its roadmap. Its application distribution terms and
isolation model require separate evaluation before integration.

## Milestone 6 — Crawling

No new modules. URL scope uses the existing `golang.org/x/net/publicsuffix`
(v0.64.0, BSD-3-Clause), and HTML discovery uses its HTML tokenizer.
Robots and sitemap parsing use project code and the standard library.
Chromium remains optional and separately installed.
