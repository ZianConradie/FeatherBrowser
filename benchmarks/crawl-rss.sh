#!/usr/bin/env bash
# Linux-only process high-water RSS for the local crawl benchmark.
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go test -c -o "$tmp/crawl.test" ./internal/crawl
"$tmp/crawl.test" -test.run '^$' -test.bench '^BenchmarkCrawlLocal$' -test.benchtime=1s -test.benchmem > "$tmp/output" &
pid=$!
peak=0
while [ -r "/proc/$pid/status" ]; do
  while read -r key value rest; do
    if [ "$key" = "VmHWM:" ] && [ "$value" -gt "$peak" ]; then peak=$value; fi
  done < "/proc/$pid/status" || true
  sleep 0.02
done
wait "$pid"
cat "$tmp/output"
echo "Sampled process VmHWM maximum: $peak KiB"
