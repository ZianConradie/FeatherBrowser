# Milestone 5 — Browsing

## Status

Implemented from qualified Milestone 4 commit
`d97d33eba1282e9409f3c3db9b5720c4b2066019`. Local Linux verification and
sandboxed Chrome tests passed. Native qualification evidence is recorded in
the final section. No release is asserted.

## Implementation and acceptance evidence

| Criterion | Evidence and status |
|---|---|
| Engine abstraction and static HTTP | Implemented in `internal/browser`; automatic selection uses HTTP and never escalates on denial. Local fixture and offline cache tests pass. |
| Chromium | Optional installed executable driven through chromedp/CDP. Linux Chrome 159.0.8154.112 passed real browser tests with sandbox enabled. Other platforms require native execution. |
| Sessions and lifecycle | Bounded sessions and tabs, cancellation, idle shutdown, temporary default and opt-in dedicated profiles. Tests cover isolated cookies, profile reuse, cancellation and closure. Temporary files are not securely erased. |
| Navigation and actions | Local fixtures cover redirects and limits, link navigation, history, authorized click/type/select, scroll and wait, malformed or blocked pages, screenshots and tabs. |
| Snapshots and references | Compact text and DOM element references, revision differences, stale-reference rejection. Chromium also exposes a compact CDP accessibility tree. HTTP uses static HTML semantics and does not render JS. |
| Permissions and resources | Unauthorized interaction and POST denied; explicit exact-destination, same-origin single POST grant tested. Images, media and fonts blocked by default and individually restorable. Image restoration tested. Scripts and styles are permitted. Analytics sent as ordinary fetches are not reliably classified. |
| Shared foundations | HTTP uses the shared network/cache and supports offline stale retrieval. Browser extraction uses the existing pipeline. Explicit indexing excludes private or observed sensitive sessions. Downloads require authorization and a trusted destination. |
| CLI and Go | `browse`, JSON-lines `session`, typed client/session methods and error codes covered by tests. See [browser usage](browser-usage.md). |
| Candidate research | Independent local CDP probe performed for Chromium, Lightpanda and Obscura. Lightweight engine integration remains provisional. See evidence below. |
| Platform compatibility | Windows and macOS amd64/arm64 builds and test binaries cross-compiled. These checks do not execute native tests. |

## Security architecture and findings

Chromium Fetch interception sends supported HTTP(S) requests through the shared
bounded Go transport. The transport validates and pins resolved addresses when
dialing. Each redirect is checked and counted. The broker handles frames and
subresources, blocks unsupported request types, filters headers and prevents
browser downloads. Popups are closed. A rejecting proxy, restrictive resolver
rules, disabled QUIC and WebRTC UDP restrictions provide additional defenses.
The sandbox is explicitly left enabled.

Offline mode refuses to start Chromium. HTTP can read cached sources with a
stale indicator and cannot perform network requests offline. Private network
access is denied by default and can be explicitly enabled for trusted local
services. Local-file navigation is rejected. DNS rebinding, private redirects,
subresources, frames, cookies, unauthorized POSTs and downloads have regression
coverage.

The browser is a separate, complex process. CDP interception and proxy flags
cannot guarantee OS-level egress isolation for every browser protocol,
background feature or browser vulnerability. Deploy OS-level egress controls
when strict isolation is required. Browser script execution and GET requests
can themselves have side effects. The explicit POST grant is scoped to one
exact same-origin URL in the authorized tab for two seconds and can be consumed
by page script, which can choose the request body.
Persistent profiles contain sensitive browser state and need trusted filesystem
permissions, including Windows ACLs. Windows ACL behavior has not been
natively verified. Browser profiles and crash remnants may contain data on
disk. Chromium memory consumption is not a hard OS-enforced limit.

## Engine selection and licensing

Chromium is the approved full-browser tier and provides the required CDP,
rendering, screenshots and accessibility facilities. It is optional, installed
by the operator, and is not redistributed. Chromium has BSD and other
third-party licenses. Google Chrome has separate distribution terms. Operators
must keep their browser installation patched. The Go vulnerability scan does
not cover the separately installed browser binary. The Go
modules chromedp v0.24.8 and cdproto v0.161.4 are MIT; indirect
go-json-experiment/json at the pinned go.mod revision is BSD-3-Clause.
License copies are in [third-party notices](../THIRD_PARTY_NOTICES.md).

[Lightpanda](https://github.com/lightpanda-io/browser) 1.0.10 is an independent
Zig browser under AGPL-3.0. [Obscura](https://github.com/h4ckf0r0day/obscura)
v0.2.9 describes a Rust browser under Apache-2.0. Both passed the limited local
JS and link probe. Neither is integrated or approved for automatic selection.
Broader compatibility, browser policy enforcement and license/distribution
review are still needed. [Ego Lite](https://github.com/citrolabs/ego-lite)
provides a separate shared browser application and agent Spaces, with an
ego-browser integration. Its repository is MIT, while the browser is a
separate download. The project lists macOS and Windows and Linux on its
roadmap. It is not an embeddable lightweight engine candidate for this
cross-platform Go runtime. See the [dependency audit](dependency-license-audit.md).

## Benchmark evidence

Raw measurements are in `benchmarks/results/milestone5-*`. The Go benchmarks
exercise cold open/close, warm navigation and link interaction through the
actual product. Their output includes Go allocations and text character
counts. The Linux probe samples summed process-tree RSS during idle and
active phases, and records waited-for child CPU time. RSS sums can
count shared pages repeatedly and are not unique memory. The environment is
recorded in `milestone5-environment.txt`.

A separate independent CDP probe used identical local HTML, three fresh
processes per engine, the same navigation, JS and link-click checks, and a
50 ms polling interval. Median observations follow. Startup is CDP endpoint
readiness, navigation includes readiness polling, and click includes polling.
RSS is summed KiB and is sampled, not a memory limit.

| Engine | Startup ms | Navigation ms | Click ms | Text chars | JS and click | Idle RSS KiB | Active peak RSS KiB |
|---|---:|---:|---:|---:|---|---:|---:|
| Chromium/Chrome 159 | 383.43 | 129.29 | 42.55 | 54 | 3/3 | 1368404 | 1511872 |
| Lightpanda 1.0.10 | 54.20 | 6.26 | 56.89 | 50 | 3/3 | 12684 | 25284 |
| Obscura 0.2.9 | 53.40 | 63.35 | 30.32 | 44 | 3/3 | 26872 | 50576 |

Total child user plus system CPU for the three-run probes was 3.756 s,
0.188 s and 0.467 s respectively. These totals include startup and shutdown.
The text lengths differ on the shared fixture, so successful JS and clicks
do not establish equivalent extraction quality. No general superiority or
performance target is claimed.

The candidate probe ran under Bubblewrap with a separate network namespace,
read-only host filesystem and temporary home. Lightpanda telemetry and core
dumps were disabled. Obscura's default policy rejected loopback in the first
probe. The recorded successful probe explicitly enabled private access for the
isolated local fixture only. The original rejection is retained. Release
asset SHA-256 values were checked against GitHub release metadata.
Lightpanda Linux x86-64 was
`72b2d02b9deddbd168e9aef5ee57636fd016585413d26f6d5846d48944343e82`.
The Obscura Linux x86-64 archive was
`c96b3997f6a9993b113d3f680d4c0799583dace51bc6329803b34d9ec9c71b25`.
The probe requires Python websockets 15 for benchmarking only. Run
`python3 benchmarks/browser_candidates.py ENGINE EXECUTABLE FIXTURE` in an
equivalently isolated environment. Run the product benchmark with
`FEATHERBROWSER_TEST_CHROMIUM=/path/to/chrome go test -run '^$' -bench '^BenchmarkBrowser$' -benchtime=3x -benchmem ./internal/browser`.
The candidate probe does not test the production broker or establish full
browser compatibility. No external benchmark executable is shipped.

## Local verification

Linux, Go 1.27.5, Linux amd64. The module retains its Go 1.26.0 minimum.
Formatting, `go mod verify`, `go vet ./...`, `go build ./...`,
`go test -count=1 ./...`, and `go test -race -count=1 ./...` passed.
Opt-in real Chromium tests also passed under the race detector for
`internal/browser`, `pkg/featherbrowser` and `cmd/featherbrowser`.
The browser, URL-validation and HTML-pipeline fuzz targets passed smoke runs.
`govulncheck@v1.11.0` reported no vulnerabilities. `git diff --check`
passed. Windows and macOS amd64/arm64 builds and test-binary compilation passed
with CGO disabled. The cross-compiled tests were not executed natively.

## Outstanding

- At audit time native CI and browser tests on Windows and macOS remained
  outstanding. See the final native qualification section for subsequent results.
- Strict OS-level network and memory isolation is not provided by CDP or
  browser flags. Use external controls where required.
- Lightweight engine adoption needs broader compatibility, security and
  licensing evidence. Neither candidate is a production option.
- The PDF resource-exhaustion limitation remains as documented in
  [Milestone 3](milestone3-report.md). Crawling and later milestones remain
  outside this implementation.

## Independent audit, 2026-12-21

The audit inspected the working-tree implementation, shared transport and policy,
public API, CLI, tests, fixtures, dependencies and benchmark scripts. It used
local servers and an actual sandboxed Chrome installation. No commits were
created during the independent audit. The earlier measurements above remain historical evidence.

### Findings and corrections

| Severity | Finding | Correction and evidence |
|---|---|---|
| High | An authorized click granted any same-origin POST, so unrelated page script could consume the grant. | Require an explicit absolute `submit_url`, matching the complete destination and tab for one request within two seconds. The regression reproduced the unrelated POST before the fix and now checks it is blocked. Existing callers using `allow_submit` must supply the new field. |
| High | User-interacted rendered content could enter the shared index without cookies or a private response. | Mark click, type and select sessions sensitive, and exclude headed sessions from shared indexing. A real Chromium test verifies typed content is not indexed. |
| Medium | Failed transport errors could expose URL query secrets in CLI output. | Redact the URL from ordinary transport error messages while retaining the underlying error for explicit unwrapping. A CLI regression checks redaction. |
| Medium | Click navigation could return the previous page, history could hang with back/forward caching, and a canceled navigation could leave the tab unusable. | Wait for detected main-frame navigation, disable the back/forward cache for controlled sessions and recreate canceled targets on subsequent navigation. Real Chromium tests cover click, history and recovery. |
| Medium | Download directory substitution and interrupted writes could redirect or leave partial files. | Anchor exclusive creation to the checked directory, check cancellation while writing and remove failed partial files. Tests cover symlinks, traversal, cancellation and overwrite prevention. Windows ACL enforcement remains a platform limitation. |
| Medium | Repeated HTTP clicks could grow history indefinitely, and static snapshots and retained browser element references could grow excessively. | Cap history and snapshot fields, and rebuild the Chromium reference map on each snapshot. Tests cover bounds and dynamic DOM changes. |
| Defense in depth | Browser automation defaults disabled some platform safeguards; cached browser responses could avoid fresh broker checks. | Preserve platform IPC/hang and credential-store defaults, disable controlled-tab HTTP cache, and suppress additional background features. This does not isolate the browser at OS level. |

### Security assessment

The shared Go transport validates and pins dialed addresses, verifies TLS and
bounds response sizes and request time. Chromium HTTP(S) requests intercepted
by CDP are brokered through that transport. Redirects are validated separately.
Private destinations are denied unless explicitly configured. The rejecting
proxy, restrictive resolver rules, disabled QUIC, WebRTC UDP restrictions,
service-worker bypass and popup closure provide additional defenses.
Downloads require explicit authorization and a trusted directory. Offline mode
refuses Chromium startup and HTTP mode uses only cached content.

Real sandboxed Chrome tests exercised private subresources, redirects, frames,
worker/service-worker, popup and WebSocket attempts, cookie separation,
persistent profiles, downloads, cancellation and process exit on Linux.
The shared policy has a deterministic DNS pinning regression. These tests
establish behavior for the exercised paths only. Chromium can have network
features outside CDP interception, and browser flags cannot prove complete
egress isolation. Use an OS firewall or network sandbox when that guarantee
is required. Browser sandboxing stays enabled.

Explicit POST approval binds the URL and tab, **not the request body**.
Untrusted JavaScript can consume a matching grant during its validity window.
GET requests and script execution can also cause side effects on a server.
Use trusted sites for interactive actions. Headed sessions, observed private
responses, cookies and interactions are excluded from shared indexing, but
sensitivity cannot be inferred perfectly. Profiles may contain sensitive state
on disk, and crash cleanup does not guarantee secure erasure. Windows ACLs are
not configured or verified by the application. Use a trusted directory with
appropriate platform permissions. Browser process RAM and CPU have no hard
OS-enforced ceilings. Request, tab, session, queue, timeout and output limits
reduce exposure without bounding every internal browser allocation.

### Acceptance assessment

| Roadmap requirement | Local evidence and status |
|---|---|
| HTTP and optional Chromium, abstraction and automatic selection | Implemented. Automatic mode selects HTTP without escalating after denial. Chromium is explicitly selected. |
| Navigation, actions, cookies, tabs, screenshots and accessibility | Verified against local fixtures and sandboxed Chrome. HTTP cannot render JavaScript or provide screenshots. |
| Snapshots, references and differences | Verified in unit and Chromium tests, including stale references and changing DOM. Clicks that trigger delayed navigation may need an explicit wait. |
| Session isolation, temporary and persistent profiles, lifecycle | Verified locally on Linux, including Linux process exit. Native Windows/macOS browser and permission behavior remains unverified. |
| Authorization and resource filtering | Tested for typed actions and POSTs, sandbox enabled, image/media/font restoration. Resource classification does not reliably identify analytics delivered as ordinary scripts or fetches. No claim of complete side-effect prevention. |
| Engine evaluation and measurements | Chromium selected. Lightpanda and Obscura passed the limited independent probe only; neither is eligible for automatic selection. Broader compatibility and distribution review remain open. Ego Lite is a separate application. |
| CLI and Go interfaces | Local contract and integration tests pass. |

Milestone 5 is locally verified for the exercised Linux paths. The resource
classification gap and absence of hard OS isolation are explicit limitations.
At audit time native browser qualification on Windows and macOS remained
outstanding. No native CI qualification was inferred from cross-compilation.

### Additional benchmark evidence

The [final public API benchmark](../benchmarks/results/milestone5-audit-final-public-bench.txt)
used two iterations per case on the recorded Linux machine. It measures
session creation/close, navigation plus extraction, and four simultaneous
sessions. HTTP took 32.8 µs, 0.751 ms and 1.90 ms per operation respectively.
Chromium took 910.6 ms, 137.7 ms and 3.361 s. These small samples are descriptive
and do not support general performance comparisons. Go allocation counts do
not include browser process memory. The earlier
[public benchmark](../benchmarks/results/milestone5-audit-public-bench.txt)
is retained for comparison.

The final [HTTP](../benchmarks/results/milestone5-audit-final-http-public-resources.txt)
and [Chromium](../benchmarks/results/milestone5-audit-final-chromium-public-resources.txt)
four-session probes sampled process-tree summed RSS at 50 ms intervals.
Active peaks were 28,744 KiB and 6,212,888 KiB respectively. Whole-probe waited
child CPU was 3.277 s and 12.985 s. Summed RSS can count shared pages repeatedly;
sampling may miss peaks and is not a limit. The probes include idle and active
phases. Earlier measurements remain in the results directory.

The independent candidate probe was repeated in an isolated network namespace
with read-only host files and a temporary home. The
[Chromium](../benchmarks/results/milestone5-audit-candidate-chromium.json),
[Lightpanda](../benchmarks/results/milestone5-audit-candidate-lightpanda.json)
and [Obscura](../benchmarks/results/milestone5-audit-candidate-obscura.json)
raw records contain three runs each. Median startup/navigation/click in ms
were 396.89/132.97/42.64, 52.71/5.66/59.03 and 53.30/108.16/39.33.
Text lengths were 54, 50 and 44 characters. All rendered the test script and
clicked successfully 3/3 times. Different text lengths and the narrow fixture
prevent a quality-equivalence conclusion. The probe excludes the production
broker. Browser releases and their licensing remain independent of the Go
vulnerability scan.

### Final verification

The [complete audit check log](milestone5-audit-checks.txt) records zero
failures after the corrections. Formatting, module verification, vet, build,
uncached tests, race tests and `govulncheck@v1.11.0` passed on Linux.
The vulnerability scan found no known vulnerabilities in the Go packages
it analyzed. It does not assess the separately installed Chromium binary.
Real sandboxed Chrome tests passed under the race detector for the browser,
public library and CLI packages.

Ten-second fuzz smoke runs passed for `FuzzStaticBrowserSnapshot`,
`FuzzValidateURL` and `FuzzHTMLPipeline`. Windows and macOS amd64/arm64
builds and test binaries compiled with CGO disabled. The foreign test binaries
were not executed. `git diff --check` passed. This is local verification
evidence. Native CI results are recorded separately below.

## Native qualification

The audited implementation was committed as
`591d6f727eaa5af3af48de700176b9a85b7f9a11`.
The final production correction is
`070c18fc8a0ec173e8f606c459a489ffb79aa79d`.
The qualification harness and test revisions are included in
`418c77b9c6d03bd525b767887707a060a01389ac`.

[Native CI run for 418c77b](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50887978882)
passed all eight jobs on the exact SHA above.

| Native job | Result |
|---|---|
| Ubuntu formatting, module verification, vet, build, full tests | Pass |
| Windows formatting, module verification, vet, build, full tests | Pass |
| macOS Intel formatting, module verification, vet, build, full tests | Pass |
| Ubuntu race tests | Pass |
| Ubuntu vulnerability scan | Pass |
| Ubuntu sandboxed Chrome 159.0.8154.58 | Pass |
| Windows sandboxed Chrome 159.0.8154.59 | Pass |
| macOS Intel sandboxed Chrome 159.0.8154.59 | Pass |

The browser jobs ran the Chromium tests without skips, including navigation,
actions, security boundaries, isolation, screenshots, accessibility and
persistent profiles. Linux also checked process exit. Each platform reported
one encrypted persistent cookie and zero plaintext cookie values in the test
profile database. macOS used a disposable unlocked keychain with a random
Chrome Safe Storage key, removed after testing. Production browser safeguards
and OS credential-store defaults remain enabled.

### Corrections during qualification

[Initial run](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50884838129)
exposed persistent-cookie loss on Ubuntu and Windows and a macOS module
download timeout. Shutdown now closes Chromium gracefully on explicit close
and lifetime cancellation. Tests verify cookies before and after restart and
cancellation. Module downloads in the browser job have bounded retries.

[Second run](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50886100359)
passed browser tests on Ubuntu and Windows. macOS still failed persistence.
[Third run](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50886872863)
showed no cookie rows on the macOS runner and then passed macOS after a
disposable keychain was provisioned. Windows hit a test startup deadline.
The final run serialized browser package tests and increased test-only
startup guards. Test assertions and production limits were retained.

### Acceptance and limitations

The required native CI jobs and actual Chromium tests pass for the
qualification commit. The earlier independent audit and local fuzz results
remain recorded above. Documentation commit
`3020a140a595800254ecb58c9b0c11d6178fe121` passed all eight jobs in
[its native CI run](https://github.com/ZianConradie/FeatherBrowser/actions/runs/50888473814).
This final evidence update is verified in its own CI run. Native coverage
is limited to the runner architectures shown here,
including Intel macOS.

The security boundaries retain the limitations described in the audit.
CDP and proxy controls do not guarantee OS-level network or memory isolation.
Analytics sent as ordinary scripts or fetches cannot be reliably classified.
POST approval binds the destination and tab for one request, while page
JavaScript can choose the body. Persistent profiles require trusted permissions
and a functioning OS credential store. Windows ACL configuration remains an
operator responsibility. Lightweight engines remain provisional, and the
Milestone 3 PDF resource-exhaustion limitation remains in force.

The report's own commit SHA cannot be embedded in that same commit without
changing it. Obtain the exact final report commit with
`git log -1 --format=%H -- docs/milestone5-report.md`; its pushed CI result is
listed on the qualification branch's
[workflow runs](https://github.com/ZianConradie/FeatherBrowser/actions/workflows/ci.yml?query=branch%3Acodex%2Fmilestone-5-qualification).
