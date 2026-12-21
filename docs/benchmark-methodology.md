# Benchmark methodology

Status: Milestone 1 baseline scaffolding. No numerical performance targets or
superiority claims are established. Default limits and benchmark baselines are
provisional until measured evidence supports a decision.

## Principles

- Usability first, then token/character efficiency evidence, then performance.
- Establish reproducible baselines before optimizing; optimize only with
  evidence and record results, including unfavorable findings.
- Compare equivalent workloads and configurations; never cherry-pick favorable
  results.
- Production budgets remain character-based (Unicode code points). Tokenizer
  measurements belong in benchmark tooling only.
- Distinguish cold, warm, cached, refresh and persistent-browser execution
  states when those subsystems exist. Milestone 1 benchmarks are in-process
  foundation benchmarks and local loopback requests; they are not Internet
  latency measurements.
- Regression gates must derive from measured baselines and avoid flaky
  shared-runner timing assertions.

## Current foundation benchmarks

`benchmarks/foundation_bench_test.go` covers:

- `BenchmarkConfigDefaultsValidate` — default configuration validation.
- `BenchmarkConfigLoadWithTOMLAndOverrides` — TOML load with environment and
  CLI/request precedence.
- `BenchmarkConfigJSONMarshal` — configuration JSON serialization.
- `BenchmarkValidateURL` — shared URL validation/normalization.
- `BenchmarkIsBlockedIP` — private/special-use address classification.
- `BenchmarkLocalHTTPGet` — shared bounded HTTP client against a local
  `httptest` loopback server (not a live network benchmark).

## Running and capturing raw results

Capture environment and raw output together. Do not overwrite historical
records; use dated filenames for both environment and results. Record the
working-tree state so uncommitted changes are not mistaken for the commit shown.

Linux/macOS (bash):

```sh
mkdir -p benchmarks/results
stamp="$(date -u +%Y%m%dT%H%M%SZ)"
{
  echo "date_utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "commit=$(git rev-parse HEAD 2>/dev/null || echo unknown)"
  if [ -n "$(git status --porcelain)" ]; then tree_state=dirty; else tree_state=clean; fi
  echo "working_tree=$tree_state"
  echo "go_version=$(go version)"
  echo "goos=$(go env GOOS)"
  echo "goarch=$(go env GOARCH)"
  echo "goflags=$(go env GOFLAGS)"
  echo "goamd64=$(go env GOAMD64)"
  echo "cgo_enabled=$(go env CGO_ENABLED)"
  echo "gomaxprocs=$(go env GOMAXPROCS)"
  uname -a
  lscpu 2>/dev/null | grep -E 'Model name|^CPU\(s\)' || true
} | tee "benchmarks/results/${stamp}-environment.txt"
go test -run '^$' -bench . -benchmem -count=5 ./benchmarks | tee "benchmarks/results/${stamp}-foundation.txt"
```

Windows (PowerShell):

```powershell
New-Item -ItemType Directory -Force benchmarks/results | Out-Null
$stamp = Get-Date -Format yyyyMMddTHHmmssZ
$workingTree = if (git status --porcelain) { 'dirty' } else { 'clean' }
@(
  "date_utc=$(Get-Date -AsUTC -Format o)"
  "commit=$(git rev-parse HEAD 2>$null)"
  "working_tree=$workingTree"
  "go_version=$(go version)"
  "goos=$(go env GOOS)"
  "goarch=$(go env GOARCH)"
  "goflags=$(go env GOFLAGS)"
  "goamd64=$(go env GOAMD64)"
  "cgo_enabled=$(go env CGO_ENABLED)"
  "gomaxprocs=$(go env GOMAXPROCS)"
  "host=$env:COMPUTERNAME"
) | Tee-Object "benchmarks/results/$stamp-environment.txt"
go test -run '^$' -bench . -benchmem -count=5 ./benchmarks | Tee-Object "benchmarks/results/$stamp-foundation.txt"
```

Record hardware (CPU model, RAM), operating system version, Go version,
configuration, command line, working-tree modifications, raw results,
limitations and any unfavorable results alongside the output. Shared CI runners
are suitable for functional checks and benchmark smoke runs, not for strict
timing gates.
