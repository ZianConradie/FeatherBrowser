"""Measure a benchmark command. On Linux sample summed process-tree RSS by phase.

The RSS sum can double-count shared pages and is not a unique-memory measure.
CPU usage is the OS-reported waited-for child usage for the whole command.
"""
import os
import resource
import subprocess
import sys
import threading
import time

process = subprocess.Popen(sys.argv[1:], stdout=subprocess.PIPE, text=True)
phase = ["startup"]
samples = {}


def read_output():
    for line in process.stdout:
        if line.startswith("PROBE_PHASE "):
            phase[0] = line.split()[1]
        print(line, end="", flush=True)


def tree_rss(root):
    children, memory = {}, {}
    for entry in os.scandir("/proc"):
        if not entry.name.isdigit():
            continue
        try:
            with open(f"/proc/{entry.name}/status") as f:
                fields = dict(line.split(":", 1) for line in f if ":" in line)
            pid, parent = int(entry.name), int(fields["PPid"])
            children.setdefault(parent, []).append(pid)
            memory[pid] = int(fields.get("VmRSS", "0").split()[0])
        except (OSError, KeyError, ValueError, IndexError):
            continue
    pending, total = [root], 0
    while pending:
        pid = pending.pop()
        total += memory.get(pid, 0)
        pending.extend(children.get(pid, []))
    return total


reader = threading.Thread(target=read_output)
reader.start()
while process.poll() is None:
    if sys.platform.startswith("linux"):
        current = phase[0]
        rss = tree_rss(process.pid)
        count, peak = samples.get(current, (0, 0))
        samples[current] = count + 1, max(peak, rss)
    time.sleep(0.05)
reader.join()
usage = resource.getrusage(resource.RUSAGE_CHILDREN)
print(f"child_user_seconds={usage.ru_utime:.6f}")
print(f"child_system_seconds={usage.ru_stime:.6f}")
print(f"child_maxrss_native_units={usage.ru_maxrss}")
for name, (count, peak) in sorted(samples.items()):
    print(f"phase={name} samples={count} peak_summed_rss_KiB={peak}")
sys.exit(process.returncode)
