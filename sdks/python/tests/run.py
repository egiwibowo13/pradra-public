"""Dependency-free test runner: the same checks as test_client.py without pytest.

`make sdk-test-python` prefers pytest and falls back to this so the SDK can be
verified on a bare Python (no pip/pytest). Run: PYTHONPATH=. python3 tests/run.py
"""

import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

from aiforge import APIError, Client

REC = {}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def _send(self, status, obj):
        body = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0))
        p = json.loads(self.rfile.read(n)) if n else {}
        REC[self.path] = {"auth": self.headers.get("Authorization"), "body": p}
        if self.path == "/api/v1/auth/login":
            self._send(200, {"access_token": "acc-123", "refresh_token": "ref",
                             "token_type": "Bearer", "expires_in": 900,
                             "user": {"id": "u1", "email": p["email"]}})
        elif self.path == "/api/v1/predict/cap-key":
            self._send(200, {"data": {"capability_id": "cap-uuid",
                                      "outputs": {"prediction": "yes"}}})
        elif self.path == "/api/v1/predict/bad":
            self._send(422, {"error": {"code": "VALIDATION_FAILED", "message": "bad",
                                       "request_id": "req_abc",
                                       "details": [{"field": "age", "issue": "required"}]}})
        else:
            self._send(404, {"error": {"code": "NOT_FOUND"}})


def main():
    srv = HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    base = f"http://127.0.0.1:{srv.server_address[1]}"

    c = Client(base)
    pair = c.login("you@example.com", "pw")
    assert pair.access_token == "acc-123" and c.token == "acc-123"
    assert pair.user.email == "you@example.com"

    r = Client(base, token="my-token").predict("cap-key", inputs={"age": 30})
    assert r.capability_id == "cap-uuid" and r.outputs["prediction"] == "yes"
    assert REC["/api/v1/predict/cap-key"]["auth"] == "Bearer my-token"
    assert REC["/api/v1/predict/cap-key"]["body"] == {"inputs": {"age": 30}}

    Client(base, token="aif_ab12.dead").predict("cap-key", inputs={})
    assert REC["/api/v1/predict/cap-key"]["auth"].startswith("Bearer aif_")

    try:
        Client(base, token="t").predict("bad", inputs={})
        raise AssertionError("expected APIError")
    except APIError as e:
        assert e.status == 422 and e.code == "VALIDATION_FAILED"
        assert e.request_id == "req_abc"

    srv.shutdown()
    print("python SDK: all checks pass")


if __name__ == "__main__":
    main()
