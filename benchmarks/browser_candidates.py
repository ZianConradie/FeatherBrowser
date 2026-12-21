"""Local CDP candidate probe. Requires Python websockets 15 and installed engines.

Run inside an isolated network namespace. Measures cold startup, navigation,
JS fixture and link interaction through the same CDP commands. It is a
compatibility probe, not a production engine adapter.
"""
import argparse
import http.server
import json
import os
import pathlib
import resource
import socket
import subprocess
import tempfile
import threading
import time
import urllib.request

from websockets.sync.client import connect


def tree_rss(root):
    """Linux summed RSS in KiB. Shared pages can be counted more than once."""
    children, memory = {}, {}
    for entry in os.scandir("/proc"):
        if not entry.name.isdigit():
            continue
        try:
            fields = dict(line.split(":", 1) for line in
                          pathlib.Path(f"/proc/{entry.name}/status").read_text().splitlines() if ":" in line)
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


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("engine", choices=["chromium", "lightpanda", "obscura"])
    parser.add_argument("executable")
    parser.add_argument("fixture")
    args = parser.parse_args()
    fixture = pathlib.Path(args.fixture).read_bytes()

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            body = fixture if self.path == "/" else b"<title>Next</title><p>Navigation succeeded</p>"
            self.send_response(200)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *unused):
            pass

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    url = f"http://127.0.0.1:{server.server_port}/"
    results = []
    try:
        for _ in range(3):
            with tempfile.TemporaryDirectory() as profile, tempfile.TemporaryFile() as log:
                with socket.socket() as port_socket:
                    port_socket.bind(("127.0.0.1", 0))
                    port = port_socket.getsockname()[1]
                if args.engine == "chromium":
                    cmd = [args.executable, "--headless", "--no-first-run",
                           "--disable-background-networking", "--disable-gpu",
                           f"--user-data-dir={profile}", f"--remote-debugging-port={port}", "about:blank"]
                else:
                    cmd = [args.executable, "serve", "--port", str(port)]
                    if args.engine == "lightpanda":
                        cmd += ["--host", "127.0.0.1", "--obey-robots"]
                    if args.engine == "obscura":
                        cmd += ["--allow-private-network"]  # isolated local fixture only
                start = time.monotonic()
                process = subprocess.Popen(cmd, stdout=log, stderr=log)
                result = {}
                try:
                    endpoint = f"http://127.0.0.1:{port}/json/version"
                    deadline = start + 15
                    while time.monotonic() < deadline and process.poll() is None:
                        try:
                            with urllib.request.urlopen(endpoint, timeout=0.3) as response:
                                ws_url = json.load(response)["webSocketDebuggerUrl"]
                            break
                        except (OSError, ValueError, KeyError):
                            time.sleep(0.05)
                    else:
                        raise RuntimeError(f"CDP startup failed, exit={process.poll()}")
                    result["startup_ms"] = round((time.monotonic() - start) * 1000, 2)
                    time.sleep(0.3)
                    result["idle_summed_rss_KiB"] = tree_rss(process.pid)
                    samples, stop = [], threading.Event()

                    def sample_active():
                        while not stop.is_set():
                            samples.append(tree_rss(process.pid))
                            stop.wait(0.01)

                    sampler = threading.Thread(target=sample_active, daemon=True)
                    sampler.start()
                    with connect(ws_url, open_timeout=5, max_size=4 << 20) as ws:
                        seq = 0

                        def call(method, params=None, session=None):
                            nonlocal seq
                            seq += 1
                            message = {"id": seq, "method": method, "params": params or {}}
                            if session:
                                message["sessionId"] = session
                            ws.send(json.dumps(message))
                            until = time.monotonic() + 10
                            while time.monotonic() < until:
                                reply = json.loads(ws.recv(timeout=max(0.01, until-time.monotonic())))
                                if reply.get("id") == seq:
                                    if "error" in reply:
                                        raise RuntimeError(f"{method}: {reply['error']}")
                                    return reply.get("result", {})
                            raise TimeoutError(method)

                        target = call("Target.createTarget", {"url": "about:blank"})["targetId"]
                        session = call("Target.attachToTarget", {"targetId": target, "flatten": True})["sessionId"]

                        def evaluate(expression):
                            return call("Runtime.evaluate", {"expression": expression, "returnByValue": True}, session).get("result", {}).get("value")

                        def wait_for(expression):
                            until = time.monotonic() + 10
                            while time.monotonic() < until:
                                value = evaluate(expression)
                                if value:
                                    return value
                                time.sleep(0.05)
                            raise TimeoutError(expression)

                        start_nav = time.monotonic()
                        call("Page.navigate", {"url": url}, session)
                        wait_for("document.readyState === 'complete' && location.href === " + json.dumps(url))
                        result["navigation_ms"] = round((time.monotonic() - start_nav) * 1000, 2)
                        text = evaluate("document.body.innerText") or ""
                        result["text_chars"] = len(text)
                        result["js_rendered"] = "JavaScript rendered" in text
                        start_click = time.monotonic()
                        evaluate("document.querySelector('a').click(); true")
                        wait_for("document.body && document.body.innerText.includes('Navigation succeeded')")
                        result["click_ms"] = round((time.monotonic() - start_click) * 1000, 2)
                        result["click_success"] = True
                    stop.set()
                    sampler.join()
                    result["active_peak_summed_rss_KiB"] = max(samples, default=0)
                except Exception as exc:
                    result["error"] = str(exc)
                    log.seek(0)
                    result["stderr"] = log.read(1200).decode(errors="replace")
                finally:
                    if "stop" in locals():
                        stop.set()
                        sampler.join()
                    process.terminate()
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait()
                results.append(result)
    finally:
        server.shutdown()
        server.server_close()
    usage = resource.getrusage(resource.RUSAGE_CHILDREN)
    print(json.dumps({"engine": args.engine, "runs": results,
                      "child_user_seconds": usage.ru_utime,
                      "child_system_seconds": usage.ru_stime,
                      "child_maxrss_native_units": usage.ru_maxrss}, indent=2))


if __name__ == "__main__":
    main()
