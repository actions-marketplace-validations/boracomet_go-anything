import os
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import unquote, urlsplit

TEXT = "text/plain; charset=utf-8"


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send(self, status, body):
        data = body.encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", TEXT)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        path = urlsplit(self.path).path
        parts = path.split("/")[1:]
        if path == "/hello":
            return self.send(200, "hello\n")
        if len(parts) == 3 and parts[0] == "div":
            try:
                a, b = int(unquote(parts[1])), int(unquote(parts[2]))
            except ValueError:
                return self.send(400, "error: not a number\n")
            if b == 0:
                return self.send(400, "error: division by zero\n")
            return self.send(200, f"{a // b}\n")
        self.send(404, "not found\n")


HTTPServer(("127.0.0.1", int(os.environ.get("PORT", "8080"))), Handler).serve_forever()
