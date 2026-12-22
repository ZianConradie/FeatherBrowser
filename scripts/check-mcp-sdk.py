"""Optional local MCP interoperability probe. Requires the Python mcp 2.3 SDK.

Usage: python scripts/check-mcp-sdk.py /path/to/featherbrowser
"""
import asyncio
import http.server
import sys
import tempfile
import threading

from mcp import Client, StdioServerParameters


class Fixture(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/plain" if self.path == "/robots.txt" else "text/html")
        self.end_headers()
        self.wfile.write(
            b"User-agent: *\nAllow: /\n" if self.path == "/robots.txt" else
            b"<html><title>Fixture</title><main><h1>Useful</h1><p>Unique content</p></main></html>"
        )

    def log_message(self, *args):
        pass


async def check(binary, url):
    with tempfile.TemporaryDirectory() as cache:
        for mode in ("auto", "legacy"):
            params = StdioServerParameters(command=binary, args=[
                "mcp", "--allow-private-network", "--cache-dir", cache,
            ])
            async with Client(params, mode=mode, read_timeout_seconds=15) as client:
                print(mode, client.protocol_version)
                cases = [
                    ("search", {"query": ""}, True),
                    ("extract", {"url": url}, False),
                    ("browse", {"url": url, "engine": "http"}, False),
                    ("interact", {"url": url, "engine": "http", "actions": [{"type": "wait", "value": "1ms"}]}, False),
                    ("crawl", {"url": url, "max_pages": 1, "disable_sitemaps": True}, False),
                    ("recall", {"id": "missing"}, True),
                ]
                for name, args, expected_error in cases:
                    result = await client.call_tool(name, args)
                    print(name, "error", result.is_error, "structured", result.structured_content is not None)
                    if result.is_error != expected_error:
                        raise AssertionError(f"{mode}: unexpected result for {name}: {result}")


if __name__ == "__main__":
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        asyncio.run(check(sys.argv[1], f"http://127.0.0.1:{server.server_port}/"))
    finally:
        server.shutdown()
        server.server_close()
