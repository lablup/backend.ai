# The servers of gateway_auth_test.go. MODE=app answers the headers it received, with the
# component token replaced by a mark. MODE=authz is the ext_authz server: it denies a request
# whose token header is not exactly the token of the Secret, so an allowed request proves that
# Envoy set it. The token is never printed.
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = os.environ["TOKEN"]
HEADER = "x-backendai-component-token"


class Handler(BaseHTTPRequestHandler):
    def reply(self, code, headers=(), body=b""):
        self.send_response(code)
        for name, value in headers:
            self.send_header(name, value)
        self.send_header("content-length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def app(self):
        seen = {}
        for name, value in self.headers.items():
            name = name.lower()
            if name == HEADER or TOKEN in value:
                value = "<token>"
            seen.setdefault(name, []).append(value)
        self.reply(200, [("content-type", "application/json")], json.dumps(seen).encode())

    def authz(self):
        if self.headers.get_all(HEADER) != [TOKEN]:
            return self.reply(403)
        case = self.path.rstrip("/").split("/")[-1]
        if case == "deny":
            return self.reply(401)
        if case == "rewrite":
            return self.reply(200, [("x-envoy-auth-headers-to-remove", HEADER + ",authorization"), ("cookie", "b=2")])
        return self.reply(200, [("x-envoy-auth-headers-to-remove", HEADER)])

    def do_GET(self):
        if os.environ["MODE"] == "app":
            return self.app()
        return self.authz()

    do_OPTIONS = do_GET

    def log_message(self, *args):
        pass


ThreadingHTTPServer(("0.0.0.0", 8000), Handler).serve_forever()
