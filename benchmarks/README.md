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
