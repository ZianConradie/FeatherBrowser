# Third-party notices

FeatherBrowser is licensed under the MIT License (see `LICENSE`). Incorporated
dependencies must have compatible licenses and retain required attribution.

## Direct dependencies

| Module | Version | License | Purpose | License copy |
|---|---:|---|---|---|
| `github.com/BurntSushi/toml` | `v1.6.0` | MIT | TOML configuration parsing | [`licenses/BurntSushi-toml-COPYING.txt`](licenses/BurntSushi-toml-COPYING.txt) |
| `golang.org/x/net` | `v0.64.0` | BSD-3-Clause | HTML5 parsing and character-set decoding for extraction | [`licenses/golang-x-net-LICENSE.txt`](licenses/golang-x-net-LICENSE.txt) |
| `github.com/ledongthuc/pdf` | `v0.0.0-20261209143936-5d80f2d4399e` | BSD-3-Clause | PDF text/content extraction with application-side output limits | [`licenses/ledongthuc-pdf-LICENSE.txt`](licenses/ledongthuc-pdf-LICENSE.txt) |

## Indirect dependencies

| Module | Version | License | Purpose | License copy |
|---|---:|---|---|---|
| `golang.org/x/text` | `v0.44.0` | BSD-3-Clause | Charset/encoding support required by `x/net` HTML charset decoding and PDF text | [`licenses/golang-x-text-LICENSE.txt`](licenses/golang-x-text-LICENSE.txt) |

`github.com/BurntSushi/toml` is Copyright (c) 2013 TOML authors.
`golang.org/x/net`, `golang.org/x/text` and `github.com/ledongthuc/pdf` carry
BSD-3-Clause notices; the complete upstream license texts are retained verbatim
in `licenses/`.

No other third-party modules are required for the build. The Go standard
library is used under the Go project's BSD-style license and is not vendored in
this repository.
