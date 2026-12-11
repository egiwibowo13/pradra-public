# Quickstart

Ten minutes from nothing to a prediction served by your own code path. Each
step states what you should see before moving on.

## Step 1 — Get an API token

Applications authenticate with a long-lived **API token**, not with a
password. In the Studio: account menu → **API Tokens** → create one.

The token is shown **once**, in the form `aif_ab12cd34.<secret>`. Copy it into
your environment now; there is no way to read it again, only to revoke it and
issue another.

```bash
export PRADRA_URL="https://your-host"
export PRADRA_API_KEY="aif_ab12cd34.…"
export PRADRA_ORG_ID="…"   # Administration → your organization
```

You will also need a **capability id** — from any deployed capability's detail
page, or from AI Studio for a generative one.

> Never ship an API token to a browser or a mobile app. It carries your
> organization's authority, and anything shipped to a client can be read out of
> it. Calls belong on your server; if a browser needs an answer, proxy it.

## Step 2 — Install and construct a client

```bash
npm install @pradra/sdk
```

```ts
import { Pradra } from "@pradra/sdk";

const pradra = new Pradra({
  baseUrl: process.env.PRADRA_URL!,
  apiKey: process.env.PRADRA_API_KEY!,
  orgId: process.env.PRADRA_ORG_ID!,   // optional; org-scoped calls need it
});
```

`baseUrl` is the host only — the SDK appends `/api/v1` itself.

An email/password login also exists (`await pradra.login(email, password)`)
and is useful in a script you run yourself. It stores the access token on the
client. Prefer a token for anything long-running: an access token expires,
and a refresh cycle in a background job is a failure mode you do not need.

## Step 3 — Make a prediction

```ts
const result = await pradra.predict(capabilityId, { question: "Is this urgent?" });

console.log(result.outputs);   // { answer: "…" }
console.log(result.cost_usd);  // present for generative capabilities
```

The keys inside the object you pass are the capability's **input contract**
field names, not free-form. Get them wrong and the call is rejected with a
`422` that names the field and the reason — deliberately, so a typo cannot
become a silently wrong prediction.

**Checkpoint:** you should see an object with the capability's output fields.
If instead you got a `422`, open the capability's detail page and compare its
input contract to the keys you sent.

## Step 4 — Handle errors properly

Every non-2xx becomes an `ApiError` carrying the platform's standard envelope:

```ts
import { ApiError } from "@pradra/sdk";

try {
  await pradra.predict(capabilityId, inputs);
} catch (e) {
  if (e instanceof ApiError) {
    console.error(e.status, e.code, e.message, e.requestId);
    // e.details is field-by-field for a 422
  }
  throw e;
}
```

The codes worth branching on:

| Code | What to do |
| --- | --- |
| `VALIDATION_FAILED` (422) | Fix the request. `details` names the field. |
| `UNAUTHORIZED` (401) | Token missing, revoked or expired. |
| `FORBIDDEN` (403) | The token's role lacks the permission. |
| `NOT_FOUND` (404) | Also what a resource in another organization returns — never a 403, which would confirm it exists. |
| `RATE_LIMITED` (429) | A [budget](52-budgets-and-costs.md) is exhausted. Retrying immediately will not help; this is a spend limit, not a queue. |
| `MODEL_UNAVAILABLE` (503) | Upstream trouble. Retry with backoff. |

Always log `requestId`. It is the fastest way to find the exact call in
prediction history when something looks wrong.

## Step 5 — Confirm it was recorded

Open the capability's **prediction history**. Your call should be there with
its inputs, outputs, latency and — for a generative capability — its token
usage and cost.

If it is not, you called a different capability than you are looking at.

## Step 6 — Pick your next step

- Your model needs data only your system has → [Serving your own tools](102-sdk-tools.md).
- You want it to remember the last question → [Conversations & streaming](103-sdk-conversations-streaming.md).
- You want answers from your own documents → [Documents & retrieval](104-sdk-knowledge.md).

## The same call in other languages

```python
from aiforge import Client

client = Client(base_url="https://your-host", token="aif_ab12cd34.…")
result = client.predict("CAPABILITY_ID", inputs={"question": "Is this urgent?"})
print(result.outputs)
```

```go
client := aiforge.New("https://your-host", aiforge.WithToken("aif_ab12cd34.…"))
res, err := client.Predict(ctx, "CAPABILITY_ID", map[string]any{"question": "Is this urgent?"})
```

Both raise/return the same `code` / `message` / `request_id` / `details`
envelope on failure. Neither implements the serving half — see the table in
the [SDK overview](100-sdk-overview.md).
