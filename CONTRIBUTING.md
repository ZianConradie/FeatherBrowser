# Contributing

Read [AGENTS.md](AGENTS.md), [SPEC.md](SPEC.md) and [ROADMAP.md](ROADMAP.md)
before changing behavior. Keep interfaces on the shared core and preserve
source attribution, privacy and cancellation. Do not alter the planning
transcript.

Run `gofmt`, `go mod verify`, `go vet ./...`, `go build ./...`,
`go test -count=1 ./...` and `go test -race -count=1 ./...`.
Run relevant fuzz smoke tests and `govulncheck@v1.11.0`. Use local fixtures
for normal tests. See [benchmark methodology](docs/benchmark-methodology.md)
for recording reproducible measurements and [architecture](docs/architecture.md)
for module boundaries. Native CI is required on Linux, Windows and macOS.
