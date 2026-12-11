"""Offline SDK tests: a stdlib HTTP mock stands in for the API.

Satisfies the P-087 acceptance line "basic call SDK succeeds" without a live
backend — the mock asserts the SDK sends the right method/path/headers/body and
the SDK parses the standard envelopes back into dataclasses.
"""

import json
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest

from aiforge import APIError, Client

RECORDED = {}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):  # silence test noise
        pass

    def _send(self, status, obj):
        body = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        length = int(self.headers.get("Content-Length", 0))
        payload = json.loads(self.rfile.read(length)) if length else {}
        RECORDED[self.path] = {
            "auth": self.headers.get("Authorization"),
            "body": payload,
        }
        if self.path == "/api/v1/auth/login":
            self._send(200, {
                "access_token": "acc-123",
                "refresh_token": "ref-456",
                "token_type": "Bearer",
                "expires_in": 900,
                "user": {"id": "u1", "email": payload["email"]},
            })
        elif self.path == "/api/v1/predict/cap-key":
            self._send(200, {"data": {
                "capability_id": "cap-uuid",
                "outputs": {"prediction": "yes", "score": 0.91},
            }})
        elif self.path == "/api/v1/predict/bad":
            self._send(422, {"error": {
                "code": "VALIDATION_FAILED",
                "message": "field 'age' is required",
                "request_id": "req_abc",
                "details": [{"field": "age", "issue": "required"}],
            }})
        else:
            self._send(404, {"error": {"code": "NOT_FOUND", "message": "nope"}})


@pytest.fixture(scope="module")
def server():
    httpd = HTTPServer(("127.0.0.1", 0), Handler)
    t = threading.Thread(target=httpd.serve_forever, daemon=True)
    t.start()
    yield f"http://127.0.0.1:{httpd.server_address[1]}"
    httpd.shutdown()


def test_login_stores_token(server):
    c = Client(server)
    pair = c.login("you@example.com", "pw")
    assert pair.access_token == "acc-123"
    assert pair.user.email == "you@example.com"
    assert c.token == "acc-123"  # stored for subsequent calls


def test_predict_sends_bearer_and_parses_outputs(server):
    c = Client(server, token="my-token")
    result = c.predict("cap-key", inputs={"age": 30, "income": 50000})
    assert result.capability_id == "cap-uuid"
    assert result.outputs["prediction"] == "yes"
    rec = RECORDED["/api/v1/predict/cap-key"]
    assert rec["auth"] == "Bearer my-token"
    assert rec["body"] == {"inputs": {"age": 30, "income": 50000}}


def test_api_token_uses_same_bearer_header(server):
    c = Client(server, token="aif_ab12cd34.deadbeef")
    c.predict("cap-key", inputs={})
    assert RECORDED["/api/v1/predict/cap-key"]["auth"].startswith("Bearer aif_")


def test_error_envelope_raises_apierror(server):
    c = Client(server, token="t")
    with pytest.raises(APIError) as ei:
        c.predict("bad", inputs={})
    err = ei.value
    assert err.status == 422
    assert err.code == "VALIDATION_FAILED"
    assert err.request_id == "req_abc"
    assert err.details == [{"field": "age", "issue": "required"}]
