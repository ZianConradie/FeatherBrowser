"""Native CLI HTTP and MCP smoke checks. Requires mcp==2.3.0."""
import os
from pathlib import Path
import queue
import subprocess
import sys
import threading
import urllib.request
import json

binary = str(Path("featherbrowser-ci.exe").resolve())


def check_http():
    env = os.environ.copy()
    token = "native-ci-token-" + "x" * 32
    env["FEATHERBROWSER_API_TOKEN"] = token
    proc = subprocess.Popen(
        [binary, "serve", "--listen", "127.0.0.1:0", "--json"],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env=env,
    )
    try:
        lines = queue.Queue()
        threading.Thread(target=lambda: lines.put(proc.stderr.readline()), daemon=True).start()
        line = lines.get(timeout=30)
        status = json.loads(line)
        if status.get("status") != "listening":
            raise RuntimeError(f"HTTP server failed to start: {line}")
        url = f"http://{status['address']}/v1/doctor"
        request = urllib.request.Request(url, data=b"{}", headers={
            "Content-Type": "application/json", "Authorization": f"Bearer {token}",
        })
        with urllib.request.urlopen(request, timeout=30) as response:
            result = json.load(response)
            if response.status != 200 or not any(
                c["name"] == "HTTP API and MCP" and c["status"] == "available"
                for c in result["checks"]
            ):
                raise RuntimeError("Unexpected HTTP doctor response")
        print("HTTP native CLI server passed")
    finally:
        proc.terminate()
        try:
            proc.communicate(timeout=15)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.communicate()


if __name__ == "__main__":
    check_http()
    subprocess.run([sys.executable, "scripts/check-mcp-sdk.py", binary], check=True)
