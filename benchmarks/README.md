# Benchmarks

This directory contains reproducible baseline benchmark scaffolding for
FeatherBrowser's shared foundations. See
[`docs/benchmark-methodology.md`](../docs/benchmark-methodology.md) for the
methodology, environment capture instructions and raw-result recording rules.

Run the current foundation benchmarks locally with:

```sh
go test -run '^$' -bench . -benchmem ./benchmarks
```

Benchmarks use only local loopback servers and in-process data. They are not
performance targets, competitor comparisons or superiority claims.

## Browser benchmarks

The browser product benchmarks run from the root module.

    FEATHERBROWSER_TEST_CHROMIUM=/path/to/chrome go test -run '^$' -bench '^BenchmarkBrowser$' -benchtime=3x -benchmem ./internal/browser

The opt-in TestBrowserResourceProbe and browser_resources.py sample Linux
process-tree RSS and record child CPU usage. Set
FEATHERBROWSER_RESOURCE_PROBE=http or chromium and, for Chromium, set
FEATHERBROWSER_TEST_CHROMIUM. Build the test binary with
go test -c -o /tmp/browser.test ./internal/browser, then run it from
internal/browser through the resource script with
-test.run '^TestBrowserResourceProbe$' -test.v.

browser_candidates.py is a separate CDP compatibility probe requiring Python
websockets 15 and separately installed browser executables. Run it only with
trusted binaries in an isolated network namespace. Disable Lightpanda
telemetry with LIGHTPANDA_DISABLE_TELEMETRY=true and core dumps with
LIGHTPANDA_DISABLE_CORE_DUMP=1. The probe explicitly permits Obscura
loopback access to its local fixture. Raw results and limitations are in the
[Milestone 5 report](../docs/milestone5-report.md).
