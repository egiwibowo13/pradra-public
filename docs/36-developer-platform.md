# 36 — Developer Platform (M17, P-200–206)

Use Pradra Studio as the **AI backend of your own product**: tools that call your
own business code, RAG over your own documents, agents, and chat — from a
TypeScript SDK, without uploading your code anywhere and without opening a port.

This doc is the architecture reference for M17. Per-slice specs live in
`plans/P-200-developer-platform-overview.md` … `P-206`.

## The model in one paragraph

Your product installs `@pradra/sdk`, declares tools as ordinary TypeScript
functions wrapping the services it already has, and starts a **worker**. The
worker opens an **outbound** long-poll to Pradra and waits. When an agent's model
proposes a tool call, Pradra runs its full policy chain first — allowlist, schema
validation, RBAC, side-effect gate — and only then hands the call to your worker,
which executes it **inside your own process, on your own network**, and posts the
result back. Pradra keeps the loop, the trace, the approvals, the budget and the
evaluation gates. You keep your code and your data.

---

## 1. Who owns what

| Pradra owns | Your product owns |
| --- | --- |
| The agent loop and its per-step trace | The tool handler bodies |
| Tool allowlist, arg-schema validation, RBAC | Which customer's data a handler reads |
| Side-effect gate + human approval parking | Business meaning of a `consequential` action |
| Token/cost budgets and hard stops | Where the worker runs, how it scales |
| Prompt versioning + golden-set gates | The end-user identity (`principal`) |
| Model pin (exact identifier, lineage anchor) | The provider account behind the API key |
| Knowledge chunks, embeddings, retrieval | The documents themselves |

The dividing line is stable: **Pradra decides whether a call is allowed; your
code decides what the call does.**

---

## 2. Locked decisions

### D1 — Transport: worker first, webhook later (both now built)

A new `agenttool` backing `external` carries two transports under one tool
definition:

| Transport | Connection direction | Use when | Plan |
| --- | --- | --- | --- |
| `worker` | your process → Pradra (outbound long-poll) | laptop, private VPC, NAT'd self-host box, anything without public ingress | **P-201** |
| `webhook` | Pradra → your HTTPS endpoint | you already run a public service | P-206 |

Worker ships first because it works **everywhere**, including the cases webhook
cannot serve at all. Tool definitions are transport-neutral, so adding webhook
later changes configuration, not your code.

**An SDK-side agent loop was rejected.** Running the loop inside your process
would bypass the side-effect gate, approval parking, the P-145 budget, the
mandatory `agent_steps` trace, and the P-142/P-162 golden-set gate — reducing the
platform to a library and removing exactly the properties that justify it.

### D2 — Tools auto-register, behind four fences

The worker sends its tool manifest on connect; Pradra upserts the definitions.
No CLI step. Four rules are mandatory, because without them auto-registration is
privilege escalation:

1. **Definitions only, never grants.** `agent_tools` is upserted;
   `agent_tool_grants` rows remain human-created. A new worker can never widen
   what a running agent may call.
2. **Weakening `side_effect` is refused (409).** `consequential` →
   `reversible_write`/`read_only` is rejected; strengthening is allowed.
   Otherwise the approval gate could be removed by editing one string.
3. **Dropping `permission` is refused (409).** An RBAC requirement never
   disappears silently.
4. **A tool missing from the manifest becomes `disabled`, not deleted.** Grants
   survive, dispatch refuses, and rolling the deploy back restores it.

Auto-registered tools carry `managed_by = 'sdk'`; SDK-managed fields are
read-only in the console so a console edit is never silently overwritten on the
next connect.

### D3 — Phased delivery

Phase 1 (P-201–203) stands alone and is enough for agent/automation products.
Phase 2 (P-204–205) adds conversation and streaming, required for chat products.
Phase 3 (P-206) adds webhook, tool-selection budget and context grounding.

### D4 — TypeScript is the reference SDK

Python and Go follow once the wire contract is proven.

### D5 — Strictly additive

Nothing existing changes behaviour. `Dispatch()`'s four policy steps are
untouched; only `execute()` gains one `case`. Classic ML `predict`, the P-051
acceptance gate, the P-142 golden-set gate, budgets, the agent loop, knowledge
retrieval, RBAC/audit, and the whole existing frontend are out of bounds.

### D6 — Tenancy: the product's API key is the boundary

**One product = one Pradra organization.** Your customers are **not** Pradra
orgs or workspaces, and there is deliberately no tenant-provisioning API.

That means one agent capability serves all of your customers, so isolation
between them is **your** code's job. To make that possible correctly, the caller
supplies an opaque `principal` blob:

```ts
const run = await pradra.agents.run('cs-assistant', {
  goal: 'Where is order 12345?',
  principal: { tenant_id: 'store-a', user_id: 'u_991' },  // from YOUR session, not the LLM
});
```

```ts
handler: async ({ order_id }, ctx) =>
  orderService.findOne(order_id, ctx.principal.tenant_id),   // scope from here, always
```

Rules:

- stored on `agent_runs` (and `sessions`, P-204) and forwarded to **every** tool
  dispatch as `ctx.principal`;
- **never** rendered into the prompt and **never** a tool argument — the model
  cannot read it, so it cannot forge it;
- opaque to Pradra: not interpreted, not validated, not used for Pradra's own
  authorization (that stays API token + RBAC);
- immutable for the lifetime of a session — otherwise a live conversation could
  be re-pointed at another customer's data mid-stream;
- recorded in the trace, so every run is attributable.

> **The failure this prevents.** `getOrderStatus(order_id)` receives its argument
> from the model. The model does not know which customer is asking, and must not.
> If a handler scopes only by that argument, a guessed id reaches another
> customer's row and nothing on Pradra's side can stop it — Pradra does not know
> your customers exist. Scope with `ctx.principal`, every time.

Structural per-customer isolation (separate adapters, knowledge and budgets per
customer) is a **separate future plan**, not a silent extension of M17.

---

## 3. Request flow (worker transport)

```
model proposes: get_order_status({order_id: 12345})
        │
        ▼
agenttool.Dispatch                      ── UNCHANGED policy chain
  1 allowlist        unknown == ungranted, so an agent cannot probe the registry
  2 arg schema       validated before anything executes
  3 RBAC             invoker's (or approver's) permission
  4 side-effect      read_only free · reversible_write needs opt-in
                     consequential ALWAYS parks for human approval
        │
        ▼  5 execute() → case BackingExternal      ── the only new branch
toolworker.Invoke
  enqueue tool_jobs (pending) ─────────────► worker is long-polling
                                             POST /tool-worker-pools/{p}/claim
                                             ← job (status=running, lease set)
                                             executes YOUR handler locally
                                             POST /tool-jobs/{id}/result
  ◄──────────────────────────────────────────┘
        │
        ▼
DispatchOutcome{Class: OutcomeOK, Output: Redact(result)}
        │
        ▼
agent step persisted BEFORE the loop proceeds — no trace, no run
```

Every failure on this path (no worker connected, timeout, worker crash, handler
throw) returns `OutcomeFailed`, not a Go error. The loop treats it as an
observation: the model can try another tool or answer honestly. A missing worker
never crashes a run.

### Leases and retries

A claimed job carries a lease; a heartbeat extends it for long handlers. If the
lease expires without a result the job returns to `pending`.

**Retries apply to `read_only` tools only.** A `reversible_write` or
`consequential` tool is never retried automatically — Pradra cannot know whether
the side effect already happened before the worker died, and a blind retry could
mean refunding twice. The job id is passed to your handler as `ctx.jobId` so you
can make writes idempotent yourself.

---

## 4. What you get for free

Declaring a side-effect class is the whole integration cost of governance:

| You write | Pradra enforces |
| --- | --- |
| `sideEffect: 'read_only'` | runs freely inside the loop |
| `sideEffect: 'reversible_write'` | runs only if the agent capability opted in |
| `sideEffect: 'consequential'` | **always** parks in `awaiting_approval`; the approver's permission is re-checked from scratch at approval time, never trusted from park time |
| `permission: 'manage:refund'` | checked against Pradra RBAC before execution |

No approval UI, queue, or state machine in your codebase.

---

## 5. Mixing ML and generative tools in one loop

This is the capability no general-purpose agent SDK has: an agent can call a
**trained, evaluated, gated ML model** as a tool, in the same turn as your own
code and a document search.

```ts
tools: [
  getOrderStatus,        // external      → your database
  refundPolicySearch,    // knowledge     → your documents
  churnRisk,             // native.predict → an ML capability that passed P-051
]
```

`native.predict` routes through the **same** contract-validated prediction path
the public endpoint uses: validated inputs, recorded to prediction history,
metered. One trace, one budget, one approval gate across all three.

---

## 6. Set-up surface (already built, SDK-wrapped)

Two pieces of the use case need no new backend at all:

| Need | Endpoint that already exists |
| --- | --- |
| Register a provider/model/API key, embedding or generation | `POST /organizations/{id}/model-adapters` (P-140) — the key is sealed at rest and never returned in any response |
| Pin a capability to an exact model identifier | `PUT /organizations/{id}/capabilities/{cid}/model-pin` |
| Upload a document into RAG | `POST /knowledge-sources/{id}/ingest` (P-143) — already accepts a `multipart/form-data` `file` part |

Anything created this way appears in Pradra Studio immediately, because Pradra is
the only place it is stored.

**Current limit (closed by P-203):** the ingest path reads the uploaded bytes as
text, so `.txt` and `.md` work today while binary formats do not. P-203 adds
format detection, PDF text-layer extraction with a quality gate, original-file
storage and page numbers — and refuses unknown binary types with `422` instead of
embedding garbage.

**The model pin is never auto-upgraded.** A capability version is bound to an
exact model identifier because that is the lineage anchor: a run must remain
provably served by the model that was evaluated. For the same reason Pradra does
**not** fall back to another provider on failure — retries happen inside one
adapter, never across them.

---

## 7. How `external` differs from the plugin system and connectors

Three mechanisms let developer-supplied logic reach the platform. They are not
substitutes; the axis that separates them is **where the code runs and who
operates it**.

| | `plugin` (P-122/P-124) | `external` (P-201) | `connector` (P-085) |
| --- | --- | --- | --- |
| Artifact | a container image you upload | a process you run | credentials + a config |
| Runs in | Pradra's cluster, hardened pod | your own infrastructure | Pradra, inside the connector module |
| Pradra holds your code? | yes | **no** | n/a |
| Security model | sandbox: digest-pinned, non-root, read-only FS, no SA token, egress denied | mutual trust over an authenticated channel; nothing untrusted is executed by Pradra | credentials sealed, never leave the module |
| Granularity | batch invocation (algorithm, metric, connector fetch, transform) | one function call per tool call | bulk data sync into a Dataset |
| Requires Kubernetes | **yes** | no | no |

Two practical consequences:

1. **The plugin path is unavailable on the live deployment topology.** P-122
   shipped the registry, the hardened `PodPlan` and the `Runner`/`JobLauncher`
   seam, but the launcher is still stubbed (`LocalStubRunner` refuses every
   non-smoke op) and the real one needs a cluster. Production runs on a single
   VPS with Docker Compose (P-090). A
   worker needs no cluster at all.
2. **Nobody uploads their order service to someone else's platform.** For
   "another product uses Pradra", the inversion is the point: the code stays
   where it already runs, and Pradra never possesses it.

`agenttool.BackingPlugin` stays exactly as it is — refusing with "not yet
available" until P-124 grows a tool op. `external` does not replace it, and
`backing` is an enum, so both can coexist.

---

## 7b. Streaming (P-205)

Two SSE endpoints, one event contract:

| Endpoint | For |
| --- | --- |
| `POST /api/v1/predict/{capability}/stream` | a generative answer, arriving progressively |
| `POST /api/v1/agents/{capability}/runs/stream` | an agent run's progress while it works |

```ts
for await (const ev of pradra.predictStream(capabilityId, { question })) {
  if (ev.type === "delta") process.stdout.write(ev.text);
  if (ev.type === "done") console.log("\ncost", ev.cost_usd);
}
```

Events: `state` (`retrieving`/`calling_tool`/`generating`), `tool_call`,
`tool_result`, `delta`, `approval_required`, `done`, `error`. Versioned by the
`X-Pradra-Stream-Version` response header; unknown events are additive and must
be ignored.

Four things worth knowing before you build on it:

- **Streaming is a transport, not a second serving path.** Contract validation,
  the P-145 budget gate, the P-142 content filter, prediction history, metered
  spend and the P-204 transcript all run from the same functions the JSON
  endpoints call. An exhausted budget ends the stream with a `RATE_LIMITED`
  error event and **zero** deltas.
- **The content filter runs on the flow.** A small tail is held back so a
  forbidden pattern split across two deltas is still caught, and it is flushed
  before any non-`delta` event. What is stored in history and the transcript is
  exactly the deltas you received.
- **`tool_result` carries no payload, and `tool_call` no arguments.** Both can
  hold the product's own customer data, and this stream may terminate in that
  customer's browser. `approval_required` does carry the arguments — an approver
  must see exactly what will execute.
- **Disconnecting an agent stream does not cancel the run.** Its trace is run
  state and a write that already fired cannot be un-fired by closing a socket;
  collect the answer from `GET /agent-runs/{id}`. A generative stream, which has
  neither, stops generating when you hang up.

Streaming never falls back to another provider: a delta already delivered cannot
be un-delivered, and a different provider would break the P-140 model pin that
anchors lineage.

An agent streams its finalized answer as **one** `delta`, not token by token —
the loop's model turns are JSON actions, and streaming those would show the
product's end user half-formed tool arguments as if they were an answer.

---

## 7c. Webhook transport, tool budget, app context (P-206)

Three refinements that only start to matter once a real product is running.

### Webhook: the second transport

```ts
// Your existing service, already reachable:
import { mountTools } from "@pradra/sdk";
mountTools(app, { tools, secret: process.env.PRADRA_WEBHOOK_SECRET! });
// Or, on any fetch-based runtime (Next.js, Hono, Bun, Workers):
export const POST = createWebhookHandler({ tools, secret });
```

Register the tool with `backing_ref: {transport: "webhook", url, secret_id}`. The
tool DEFINITION does not change — picking a transport is configuration.

- **The URL is validated at save and again at connect.** https only, no
  credentials, and no loopback/private/link-local/metadata address. Without this
  `backing_ref.url` is an SSRF primitive aimed at Pradra's own network, and
  save-time validation alone loses to DNS rebinding — so the dialer re-checks
  the resolved address too.
- **Every request is signed**, HMAC-SHA256 over `timestamp.call_id.body`. The
  signing secret lives in the central secret store (P-148), so it rotates with
  no re-registration. An unsigned webhook cannot be configured at all.
- **`mountTools` verifies the signature, the clock (±5 min) and the call id.**
  It reads the RAW body: a JSON parser hands you an object, and re-serializing
  it changes the bytes the signature covered.
- **Retries follow the P-201 rule unchanged**: only `read_only`, and always with
  the same `call_id` so your handler can dedupe.

### Tool selection budget

The manifest is tokens in every turn. Past a dozen tools that is expensive AND
makes the model's routing worse, so it is offered a budgeted subset:

```
budget N (default 5) = [tools pinned by app context (≤2)]
                     + [highest scoring]
                     + [document search, always, outside the budget]
```

Declare routing on the tool; the scoring is deterministic (pattern > exact
keyword > one-typo > prefix), ties break on `priority` then registration order:

```ts
tool({
  name: "refund_order",
  routing: { keywords: ["refund", "money back"], patterns: ["\\bord-\\d+\\b"], priority: 5 },
  // …
});
```

Keywords, not a model router: free, reproducible, debuggable. Typo tolerance
applies only to words of 4+ characters, so short abbreviations stay exact.
**A tool that was not offered is still callable** — the selector decides what is
advertised, never what may run, which is why a heuristic is safe here.

### App context

```ts
runWorker({
  tools,
  contexts: [{
    contextType: "order_detail",
    scope: "entity",
    pinnedTools: ["refund_order"],
    prefetch: {
      tool: "get_order",                       // must be read_only
      args: { order_id: "$context_id" },
      digest: [{ path: "status", label: "Status" }, { path: "eta", label: "ETA" }],
    },
  }],
});
```

Then send it with the turn: `{ context_type: "order_detail", context_id: "12345" }`.
"Why is this late?" is answered without asking back and without a wasted round
trip.

Binding rules:

- **The digest is a curated projection**, never a raw slice: a slice can cut
  mid-record and lets an audit column crowd out the field that mattered.
- **Ids in the digest are deliberate** — a pinned tool needs one to be callable
  and the user cannot read a primary key off their screen — and the block
  explicitly forbids the model from writing them into its answer.
- **A client label never enters the prompt.** There is no label field to send;
  the model names the record from the digest, which came out of a tool.
- **Filters are sanitized for shape and size only, never for authorization.**
  They reach the database purely as tool arguments, which `Dispatch()` already
  authorizes. Re-read your prefetch tool's query: it receives a client-supplied
  id, so a handler that does not also scope by `ctx.principal` turns a missing
  WHERE clause into a cross-tenant read.
- **Never pin the prefetch tool** — its data is already in the prompt. Refused
  at registration, loudly.
- **An unknown `context_type` is not an error**: the turn proceeds ungrounded,
  logged. Your releases and Pradra's are not simultaneous.
- **The digest beats replayed history** (that is an older snapshot) but is still
  a summary: if it lacks the answer, the model calls a tool rather than claiming
  the information is unavailable.

---

## 8. Plan map

| Plan | Contents | Ships alone |
| --- | --- | --- |
| **P-200** | this doc; decisions D1–D6 | — |
| **P-201** | `external` backing + `toolworker` module + auto-register + `principal` | with P-202 |
| **P-202** | `@pradra/sdk`: `tool()`, `mlTool()`, `runWorker()`, agent/adapter/knowledge clients | with P-201 |
| **P-203** | knowledge from files + hybrid retrieval + `knowledge_search` tool | yes |
| **P-204** | `session` module: history, rolling summary, tool-result digests — **DONE** (API + SDK; chat UI is a separate FE plan) | yes |
| **P-205** | SSE streaming with a buffered output redactor — **DONE** (both endpoints + SDK async iterator; no chat UI) | yes |
| **P-206** | webhook transport + tool-selection budget + app-context grounding — **DONE** (backend + SDK; no UI for descriptors) | yes |

Order: P-201 → P-202. P-203 is independent. P-204 → P-205. P-206 after P-202.

**Not in M17:** per-customer tenant provisioning (excluded by D6), an
ai-insight SDK wrapper (the `workflow` scheduler from P-121 already exists;
wrapping it is a separate plan), Python/Go SDKs, and cross-org tool marketplace
(P-170/P-171).
