"""Official Python SDK for Pradra Studio (aiforge).

Thin, typed client over the REST API. Mirrors the cURL/JavaScript examples in
the docs portal's "Getting Started" — the SDK wraps exactly those endpoints.

    from aiforge import Client

    client = Client(base_url="https://your-host", token=ACCESS_TOKEN)
    result = client.predict("CAPABILITY_KEY", inputs={"age": 30, "income": 50000})
    print(result.outputs)
"""

from .client import Client, PredictResult, TokenPair, User
from .errors import APIError, AiforgeError, TransportError

__version__ = "0.1.0"

__all__ = [
    "Client",
    "PredictResult",
    "TokenPair",
    "User",
    "AiforgeError",
    "APIError",
    "TransportError",
    "__version__",
]
