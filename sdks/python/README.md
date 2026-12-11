# aiforge — Python SDK

Official Python client for **Pradra Studio** (internal codename `aiforge`). A
thin, typed wrapper over the REST API — zero runtime dependencies (stdlib only).

## Install

```bash
pip install aiforge
```

## Use

```python
from aiforge import Client

# Authenticate with a long-lived API token (aif_<8hex>.<32hex>)...
client = Client(base_url="https://your-host", token="aif_ab12cd34.<secret>")

# ...or exchange credentials (stores the access token on the client):
client = Client(base_url="https://your-host")
client.login("you@example.com", "••••••••")

result = client.predict("CAPABILITY_KEY", inputs={"age": 30, "income": 50000})
print(result.outputs)  # -> {"prediction": "yes"}
```

Errors from the API surface as `APIError` carrying the standard envelope
(`code`, `message`, `request_id`, `details`); connection failures raise
`TransportError`. Both derive from `AiforgeError`.

## Develop

```bash
pip install -e '.[dev]'
pytest
```

## Versioning

The SDK version tracks the OpenAPI spec (`openapi/aiforge.yaml` `info.version`).
See [`../README.md`](../README.md).
