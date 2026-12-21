# Browser usage

The default `auto` tier uses the Go HTTP client for static documents. It
does not execute JavaScript or render screenshots. Select `chromium` explicitly
for rendered pages. Install a current sandbox-capable Chromium or Chrome for
your platform and, if it is not discovered automatically, provide its
executable path. No browser is downloaded or bundled. Linux, Windows and
macOS are intended targets. Native browser execution has been checked on
Linux only so far.

## CLI

```sh
featherbrowser browse --json https://example.org/
featherbrowser browse --engine chromium --executable /path/to/chromium --json https://example.org/
featherbrowser session --engine chromium --json
```

Session mode reads one JSON object per line and writes one JSON result or
error per line. It retains the browser until close, EOF, cancellation or idle
expiry. An empty tab ID selects the initial tab. For example

```json
{"op":"navigate","url":"https://example.org/"}
{"op":"read"}
{"op":"new_tab"}
{"op":"navigate","tab":"2","url":"https://example.org/"}
{"op":"act","tab":"2","action":{"type":"scroll"}}
{"op":"close_tab","tab":"2"}
{"op":"close"}
```

Other operations include `act`, `accessibility` (a compact Chromium
accessibility tree), `screenshot` (base64 PNG in JSON),
`extract` and `download`. Supply `authorized:true` on a download with a
trusted existing directory and a single filename. It will not overwrite an
existing file. Click, type and select actions require `authorized:true` on
the action. Their `ref` must come from the latest snapshot of the same tab.
`allow_submit:true` on an authorized Chromium click also requires
`submit_url` containing the exact absolute same-origin POST destination.
For example, use `{"type":"click","ref":"...","authorized":true,"allow_submit":true,"submit_url":"https://example.org/submit"}`.
The grant permits one matching POST in the same tab for up to two seconds.
Page JavaScript can consume it and choose the request body. The destination
must match, including its query string. Older callers that supplied only
`allow_submit` must now supply `submit_url`.
Use it only when the page and action are trusted. Other methods and
cross-origin submissions are blocked. GET requests can also have side effects
on poorly designed sites, so navigate only to trusted destinations when that
matters.

Supported action types are `click`, `type`, `select`, `scroll`, `wait`,
`back` and `forward`. Wait takes a Go duration in `value`. The HTTP tier
supports link clicks, history and wait, but has no JS, screenshot or form
interaction. `browse --actions` accepts a JSON action array for one-shot use.
`--resources image,media,font` restores selected blocked resource types.
Scripts and stylesheets are allowed by the Chromium tier. Popups are closed.
Clicks wait briefly for navigation. For delayed page updates, use `wait` and
read again. Chromium's HTTP cache is disabled for controlled tabs.

## Go library

```go
client, err := featherbrowser.New(featherbrowser.DefaultConfig())
if err != nil { return err }
defer client.Close()

session, err := client.OpenBrowser(ctx, featherbrowser.BrowserOptions{
    Engine: "chromium", // omit for HTTP
})
if err != nil { return err }
defer session.Close()

page, err := session.Navigate(ctx, "", "https://example.org/")
if err != nil { return err }
next, err := session.Read(ctx, "", page.Revision)
```

The context passed to OpenBrowser owns the session lifetime. Each operation
also accepts a context. Sessions are limited to four per client and eight tabs
per session. The default idle timeout is five minutes. Use `NewTab`,
`CloseTab`, `Act`, `Accessibility`, `Screenshot`, `Extract`, `ExtractAndStore` and
`Download` for the remaining operations. ExtractAndStore only indexes
eligible non-private content and reports its storage status. Ordinary Extract
does not store rendered output. A snapshot includes its revision and element
references. Read with the preceding revision returns changes when possible;
an unknown revision returns a full snapshot.

Chromium sessions with clicked, typed or selected content, observed private
responses or cookies, a persistent profile, or a headed window are excluded
from shared indexing. This conservative policy cannot identify every sensitive
document. Use private mode for sensitive work.

Sessions use temporary browser profiles by default. Set `ProfileDir` to a
dedicated empty directory to opt into persistent Chromium state. Existing
directories must contain the FeatherBrowser marker. Private/stateless
configuration forbids persistent profiles. Protect the directory using
filesystem permissions or Windows ACLs. Temporary profiles can leave disk
traces after a crash and deletion does not guarantee secure erasure.

## Security boundaries

Browser HTTP requests intercepted through CDP Fetch are fulfilled by the
shared network client. It checks each destination at connection time, including
redirects, and pins the validated address for dialing. Private networks and
loopback are blocked by default. Explicit private-network configuration
weakens this boundary and should only be used for trusted local services.
Offline mode refuses Chromium startup entirely and permits only cached HTTP
retrieval, marked potentially stale. Browser downloads are denied; explicit
downloads use the shared bounded client and require authorization.

Chromium retains its sandbox. A rejecting proxy, restrictive host resolution,
disabled QUIC and WebRTC UDP restrictions protect ordinary traffic outside
interception. CDP interception and browser flags cannot guarantee that every
future browser protocol or browser defect is contained. Use an OS-level
network sandbox or firewall when strict egress isolation is required.
Browser scripts and content remain untrusted. No automatic bypass of access
controls is attempted. Browser profiles, cookies and page content may be
sensitive. Avoid sharing persistent profiles or storing authenticated results.
