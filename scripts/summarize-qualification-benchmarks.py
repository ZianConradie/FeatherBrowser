"""Compare Go benchmark medians from two raw result files."""
from collections import defaultdict
import re
import statistics
import sys


def read(path):
    result = defaultdict(list)
    pattern = re.compile(r"(Benchmark\S+)\s+\d+\s+([\d.]+) ns/op.*?\s(\d+) B/op\s+(\d+) allocs/op")
    with open(path, encoding="utf-8") as source:
        for line in source:
            match = pattern.match(line)
            if match:
                result[match[1]].append(tuple(map(float, match.groups()[1:])))
    return result


before, after = map(read, sys.argv[1:3])
print("| Benchmark | Before ns/op | After ns/op | Before B/op | After B/op | Before allocs/op | After allocs/op |")
print("|---|---:|---:|---:|---:|---:|---:|")
for name in before:
    if name not in after:
        continue
    values = [round(statistics.median(row[i] for row in data))
              for i in range(3) for data in (before[name], after[name])]
    print(f"| {name} | " + " | ".join(map(str, values)) + " |")
