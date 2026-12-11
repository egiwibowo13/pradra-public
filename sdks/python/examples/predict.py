"""Minimal Python SDK example — authenticate, then call a capability.

This snippet is the source of the "Python SDK" tab in the docs portal's Getting
Started page (P-114). Keep it runnable so it can be pasted straight in.

    pip install aiforge
    AIFORGE_HOST=https://your-host \
    AIFORGE_EMAIL=you@example.com \
    AIFORGE_PASSWORD=... \
    AIFORGE_CAPABILITY=CAPABILITY_KEY \
    python predict.py
"""

import os

from aiforge import Client

client = Client(base_url=os.environ.get("AIFORGE_HOST", "http://localhost:8080"))

# Either log in with credentials...
client.login(os.environ["AIFORGE_EMAIL"], os.environ["AIFORGE_PASSWORD"])
# ...or skip login and construct with a long-lived API token:
#   client = Client(base_url=..., token="aif_ab12cd34.<secret>")

result = client.predict(
    os.environ.get("AIFORGE_CAPABILITY", "CAPABILITY_KEY"),
    inputs={"age": 30, "income": 50000},
)
print(result.outputs)
