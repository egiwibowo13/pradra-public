# @pradra/sdk — TypeScript SDK

Official TypeScript/JavaScript SDK for **Pradra Studio** (internal codename
`aiforge`). Runtime-dependency-free — uses the platform `fetch` (Node ≥18, Deno,
Bun, or the browser).

The SDK has two halves, and the split is the whole design:

| | |
| --- | --- |
| **What your product calls** | `Pradra` — predictions, agent runs, model adapters, knowledge sources |
| **What your product serves** | `tool()` + `runWorker()` — your own business code, run in your own process |

## Install

```bash
npm install @pradra/sdk
```

## Serve a tool (your code, your infrastructure)

```ts
import { runWorker, tool } from "@pradra/sdk";

const getOrderStatus = tool({
  name: "get_order_status",
  description: "Status and ETA of one order.",
  sideEffect: "read_only",
  input: { order_id: "integer" },        // also types the handler's args
  handler: async ({ order_id }, ctx) =>
    orderService.findOne(order_id, ctx.principal.tenant_id),
});

const worker = runWorker({
  baseUrl: process.env.PRADRA_URL!,
  apiKey:  process.env.PRADRA_API_KEY!,  // an aif_… API token
  orgId:   process.env.PRADRA_ORG_ID!,
  pool:    "ecommerce-prod",
  tools:   [getOrderStatus],
});

process.on("SIGTERM", () => void worker.stop());
```

The worker connects **outbound** and waits. There is no inbound port, no public
hostname, no ingress rule — which is why the same code runs on a laptop, inside
a private VPC, and on a NAT'd self-host box.

Tools **auto-register** from this manifest on connect. You never leave your
editor to publish one.

## ⚠️ The one rule: scope with `ctx.principal`

One agent capability serves **all** of your customers. Pradra does not know your
customers exist, so it cannot stop a model-guessed id from reaching your data.

```ts
handler: async ({ order_id }, ctx) =>
  orderService.findOne(order_id, ctx.principal.tenant_id),  // ✅
  // orderService.findOne(order_id)                          // ❌ cross-customer leak
```

`principal` is whatever your server passed when it started the run. It is stored
on the run, forwarded to every tool call, and **never rendered into a prompt or
offered as a tool argument** — the model can neither read it nor forge it.
Arguments came from the model; they are not a tenant boundary.

## What a side-effect class buys you

Declaring one line gets you governance you would otherwise build:

| You declare | Pradra enforces |
| --- | --- |
| `sideEffect: "read_only"` | runs freely in the loop; may be retried after a crash |
| `sideEffect: "reversible_write"` | runs only if the capability opted in; **never** retried |
| `sideEffect: "consequential"` | **always** parks for human approval; the approver's permission is re-checked from scratch; never retried |
| `permission: "manage:refund"` | checked against Pradra RBAC before your handler runs |

No approval queue, no state machine, no retry policy in your codebase.

Once declared, a class cannot be **weakened** by a later deploy (the platform
answers 409), and a required permission cannot be dropped. Mis-declaring it once
is possible; silently removing the gate afterwards is not.

## Call an agent

```ts
import { Pradra } from "@pradra/sdk";

const pradra = new Pradra({ baseUrl, apiKey, orgId });

const started = await pradra.agents.run(capabilityId, {
  goal: { objective: "Order 12345 is late — what happened?" },
  principal: { tenant_id: "store-a", user_id: "u_991" },  // from YOUR session
});

const run = await pradra.agents.wait(started.id);
if (run.status === "awaiting_approval") {
  const parked = run.steps?.find((s) => s.status === "awaiting_approval");
  await pradra.agents.approve(parked!.id);
}
```

## Mix ML and generative tools in one loop

This is what a general-purpose agent SDK cannot do: an agent can call a
**trained, evaluated, gated** ML model as a tool, in the same turn as your own
code — one trace, one budget, one approval gate.

```ts
import { mlTool } from "@pradra/sdk";

await pradra.tools.createMl(mlTool({
  name: "churn_risk",
  capabilityId: CHURN_CAPABILITY_ID,
  input: { tenure: "integer", monthly_charges: "number" },
}));
```

`mlTool` is a **registry** entry — no handler runs in your process, so it is
created through the API rather than a worker manifest. Granting any tool to a
capability stays a separate, human-authored step: a connecting worker can
publish a tool definition but can never widen what a running agent may call.

## Set up models and documents

```ts
await pradra.modelAdapters.create({
  name: "openai-prod",
  provider: "openai",
  modelIdentifier: "gpt-4.1",
  apiKey: process.env.OPENAI_KEY!,
});

const src = await pradra.knowledge.create({
  workspaceId, name: "refund-policy", adapterId: embedAdapterId,
});
await pradra.knowledge.ingest(src.id as string, sopText);
```

API keys are sealed server-side and are never returned by any endpoint.

## Field types

`input`/`output` maps use Pradra's contract whitelist. Suffix with `?` for
optional. An unknown type throws when the module loads, not on the first call.

| Category | Types | TypeScript |
| --- | --- | --- |
| Text | `string`, `text`, `category` | `string` |
| Numeric | `number`, `float`, `double`, `decimal`, `integer`, `int` | `number` |
| Boolean | `boolean`, `bool` | `boolean` |
| Temporal | `date`, `datetime`, `timestamp` | `string` (RFC3339 UTC, canonicalized by the platform) |

A pre-built contract object (`{ inputs: [...] }`) is accepted too.

> **Why not Zod?** Pradra's contract is `{name, type, required}` over a closed
> whitelist of 14 types. Recovering that from a Zod schema means reading its
> private `_def`, which changed shape between v3 and v4 — a hard dependency plus
> a version coupling, bought for a mapping a literal expresses exactly. The map
> above needs no dependency and cannot express a type the platform would reject.

## Predict directly

```ts
const result = await pradra.predict("CAPABILITY_KEY", { age: 30, income: 50000 });
console.log(result.outputs);
```

Works identically for a classic ML capability and a generative one — a REST
consumer cannot tell them apart.

## Errors

A non-2xx throws `ApiError`, carrying `status`, `code`, `requestId` and
`details` from the platform's standard error envelope.

## Develop

```bash
npm install
npm run api:gen   # regenerate src/schema.d.ts from the OpenAPI spec
npm test          # node --test (types stripped at run time, Node >=22)
npm run build     # emit dist/ (esm + cjs + d.ts)
```

## Notes

- `Client` is a deprecated alias for `Pradra`; existing code keeps compiling.
- Examples: [`examples/worker.ts`](examples/worker.ts),
  [`examples/agent.ts`](examples/agent.ts),
  [`examples/predict.ts`](examples/predict.ts).
- Architecture and the decisions behind it: `docs/36-developer-platform.md`.

## Versioning

The SDK version tracks the OpenAPI spec (`openapi/aiforge.yaml` `info.version`).
See [`../README.md`](../README.md).
