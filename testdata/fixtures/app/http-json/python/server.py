# A small JSON server for go-anything's `app record --http` and `app replay` tests. Tests copy
# it and change one thing (the status of POST /items, the X-Api-Version header, a price, the
# key order) to see that replay reports that one difference.
import datetime
import json
import os
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import urlsplit

STATUS_CREATED = 201
API_VERSION = "1"
ITEMS = [
    {"id": 1, "name": "apple", "price": 3},
    {"id": 2, "name": "pear", "price": 5},
]


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send(self, status, value):
        data = json.dumps(value, separators=(",", ":")).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("X-Api-Version", API_VERSION)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def route(self, body):
        path = urlsplit(self.path).path
        parts = path.split("/")[1:]
        if self.command == "GET" and path == "/items":
            return self.send(200, ITEMS)
        if self.command == "GET" and len(parts) == 2 and parts[0] == "items":
            for item in ITEMS:
                if str(item["id"]) == parts[1]:
                    return self.send(200, item)
            return self.send(404, {"error": "no such item"})
        if self.command == "POST" and path == "/items":
            try:
                given = json.loads(body)
            except ValueError:
                return self.send(400, {"error": "not JSON"})
            if not isinstance(given, dict) or not isinstance(given.get("name"), str):
                return self.send(400, {"error": "name is required"})
            return self.send(STATUS_CREATED, {"id": 3, "name": given["name"], "price": given.get("price", 0)})
        if self.command == "GET" and path == "/time":
            now = datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="microseconds")
            return self.send(200, {"now": now})
        self.send(404, {"error": "not found"})

    def do_GET(self):
        self.route("")

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        self.route(self.rfile.read(length).decode("utf-8", "replace"))


HTTPServer(("127.0.0.1", int(os.environ.get("PORT", "8080"))), Handler).serve_forever()
