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
- `go list -m all` lists the complete module graph (currently one direct
  dependency, no transitive modules).
- `go.sum` contains pinned checksums for `github.com/BurntSushi/toml v1.6.0`.
- No system-wide tools were installed for Milestone 1.
- Vulnerability scan: `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`
  (govulncheck v1.11.0, downloaded to the Go module cache only, `go.mod` and
  `go.sum` unchanged) reported **No vulnerabilities found.** CI pins the same
  tool version (`govulncheck@v1.11.0`) in `.github/workflows/ci.yml` and runs it
  with patched Go 1.27.5 (satisfying the tool's Go 1.26+ requirement); the test
  matrix stays on go.mod's Go 1.24.0 baseline.
