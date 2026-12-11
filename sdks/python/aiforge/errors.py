"""Exception types raised by the SDK.

The API returns a uniform error envelope (docs/22-api-design.md):

    {"error": {"code": "...", "message": "...", "request_id": "...", "details": [...]}}

`APIError` carries those fields through so callers can branch on `code` (e.g.
"VALIDATION_FAILED") and quote `request_id` in a bug report.
"""

from __future__ import annotations

from typing import Any, Optional


class AiforgeError(Exception):
    """Base class for every error the SDK raises."""


class TransportError(AiforgeError):
    """The request never produced an HTTP response (DNS, connection, timeout)."""


class APIError(AiforgeError):
    """The API returned a non-2xx response.

    Attributes mirror the error envelope; `code`/`message`/`request_id`/`details`
    are None/empty when the body wasn't the standard envelope (e.g. a proxy 502).
    """

    def __init__(
        self,
        status: int,
        code: Optional[str] = None,
        message: Optional[str] = None,
        request_id: Optional[str] = None,
        details: Optional[list[dict[str, Any]]] = None,
    ) -> None:
        self.status = status
        self.code = code
        self.message = message
        self.request_id = request_id
        self.details = details or []
        text = message or code or f"HTTP {status}"
        if request_id:
            text = f"{text} (request_id={request_id})"
        super().__init__(text)
