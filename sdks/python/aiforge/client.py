"""Synchronous client for the Pradra Studio (aiforge) REST API."""

from __future__ import annotations

import json
import urllib.error
import urllib.request
from dataclasses import dataclass, field
from typing import Any, Optional

from .errors import APIError, TransportError

__version__ = "0.1.0"

# The API mounts every resource under this prefix (docs/22-api-design.md). The
# caller passes the host root (e.g. https://your-host); the SDK appends this.
API_PREFIX = "/api/v1"

DEFAULT_TIMEOUT = 30.0


@dataclass
class User:
    id: str
    email: str
    raw: dict[str, Any] = field(default_factory=dict)

    @classmethod
    def _from(cls, d: dict[str, Any]) -> "User":
        return cls(id=d.get("id", ""), email=d.get("email", ""), raw=d)


@dataclass
class TokenPair:
    """Result of `login()` / `refresh()` — an access+refresh token pair."""

    access_token: str
    refresh_token: str
    token_type: str
    expires_in: int
    user: User

    @classmethod
    def _from(cls, d: dict[str, Any]) -> "TokenPair":
        return cls(
            access_token=d["access_token"],
            refresh_token=d["refresh_token"],
            token_type=d.get("token_type", "Bearer"),
            expires_in=int(d.get("expires_in", 0)),
            user=User._from(d.get("user", {})),
        )


@dataclass
class PredictResult:
    """Result of `predict()` — the capability's contract-shaped outputs."""

    capability_id: str
    outputs: dict[str, Any]

    @classmethod
    def _from(cls, d: dict[str, Any]) -> "PredictResult":
        return cls(capability_id=d.get("capability_id", ""), outputs=d.get("outputs", {}))


class Client:
    """Client for a single Pradra Studio host.

    Authenticate with either a JWT access token or a long-lived API token
    (``aif_<8hex>.<32hex>``) — both go in the same ``Authorization: Bearer``
    header, so pass either as ``token``.

        client = Client("https://your-host", token=API_TOKEN)
        result = client.predict("CAPABILITY_KEY", inputs={"age": 30})
        print(result.outputs)

    Or exchange credentials, which stores the access token on the client:

        client = Client("https://your-host")
        client.login("you@example.com", "••••••••")
        client.predict("CAPABILITY_KEY", inputs={"age": 30})
    """

    def __init__(
        self,
        base_url: str,
        token: Optional[str] = None,
        timeout: float = DEFAULT_TIMEOUT,
    ) -> None:
        self.base_url = base_url.rstrip("/")
        self.token = token
        self.timeout = timeout

    # -- auth -----------------------------------------------------------------

    def login(self, email: str, password: str) -> TokenPair:
        """Exchange credentials for a token pair and store the access token."""
        pair = TokenPair._from(
            self._request("POST", "/auth/login", body={"email": email, "password": password})
        )
        self.token = pair.access_token
        return pair

    def refresh(self, refresh_token: str) -> TokenPair:
        """Rotate a refresh token; stores and returns the new access token."""
        pair = TokenPair._from(
            self._request("POST", "/auth/refresh", body={"refresh_token": refresh_token})
        )
        self.token = pair.access_token
        return pair

    # -- prediction -----------------------------------------------------------

    def predict(self, capability: str, inputs: dict[str, Any]) -> PredictResult:
        """Run a real-time prediction against the capability's deployed model.

        `inputs` is keyed by the capability's input-contract field names. The
        response is validated against and shaped by the output contract.
        """
        envelope = self._request(
            "POST", f"/predict/{capability}", body={"inputs": inputs}
        )
        return PredictResult._from(envelope["data"])

    # -- transport ------------------------------------------------------------

    def _request(
        self, method: str, path: str, body: Optional[dict[str, Any]] = None
    ) -> dict[str, Any]:
        url = f"{self.base_url}{API_PREFIX}{path}"
        data = json.dumps(body).encode("utf-8") if body is not None else None
        headers = {
            "Accept": "application/json",
            "User-Agent": f"aiforge-python/{__version__}",
        }
        if data is not None:
            headers["Content-Type"] = "application/json"
        if self.token:
            headers["Authorization"] = f"Bearer {self.token}"

        req = urllib.request.Request(url, data=data, headers=headers, method=method)
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as e:
            raise self._api_error(e.code, e.read())
        except urllib.error.URLError as e:
            raise TransportError(str(e.reason)) from e

        if not raw:
            return {}
        return json.loads(raw)

    @staticmethod
    def _api_error(status: int, raw: bytes) -> APIError:
        try:
            env = json.loads(raw).get("error", {})
        except (ValueError, AttributeError):
            env = {}
        return APIError(
            status=status,
            code=env.get("code"),
            message=env.get("message"),
            request_id=env.get("request_id"),
            details=env.get("details"),
        )
