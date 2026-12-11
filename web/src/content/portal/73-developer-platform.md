# Pradra as your product's AI backend

Most of this portal describes building AI *inside* Pradra Studio. This section
describes the other direction: your product keeps its own users, its own
database and its own business logic, and calls Pradra for the AI parts — while
letting Pradra call *back into your code* when the model needs something only
your system knows.

You do not move your data. You do not rewrite your services as prompts. You
expose a few ordinary functions and let a governed loop use them.

## What Pradra owns, and what stays yours

| Pradra | You |
| --- | --- |
| The model, the prompt, the retrieval, the loop | Your database, your services, your business rules |
| Cost, budgets, rate limits | Your users, your sessions, your authorization |
| The trace of every step and tool call | The code each tool actually runs |
| The approval gate for risky actions | Who is allowed to approve, in your product's terms |

The join between the two is a **tool**: a plain function in your codebase that
Pradra is allowed to call under specific conditions. See
[Your own tools](74-your-own-tools.md).

## One product, one organization

A product that embeds Pradra uses **one organization** and one API token. Your
customers are not Pradra organizations, and there is deliberately no API for
creating one per customer — that would put your customer list inside a vendor's
tenancy model and make every signup a provisioning call that can fail.

That means one agent capability serves *all* of your customers. Which raises
the only question that really matters here.

## `principal`: your end user's identity

Every conversation and every run carries a `principal` — an opaque blob you
supply from your own server session:

```ts
const run = await pradra.agents.run(capabilityId, {
  goal: { objective: "Where is my last order?" },
  principal: { tenant_id: "store-a", user_id: "u_913" }, // from YOUR session
});
```

Pradra stores it, forwards it verbatim to every tool call as `ctx.principal`,
and never interprets it. Three properties make it worth trusting:

- **The model never sees it.** It is not rendered into the prompt and is never
  offered as a tool argument, so it cannot be read, echoed or forged.
- **It is stamped once.** A [session](75-conversations.md) fixes its principal
  at creation; there is no request that can change it afterwards.
- **It reaches your handler unchanged**, next to the arguments the model chose.

### The rule, and the failure it prevents

**Scope every handler with `ctx.principal`, never with the model's arguments
alone.**

```ts
// WRONG — the model chose order_id, and it can choose a different one
handler: ({ order_id }) => orders.findOne(order_id)

// RIGHT — the tenant comes from your session, not from the model
handler: ({ order_id }, ctx) => orders.findOne(order_id, ctx.principal.tenant_id)
```

The first version is not a hypothetical risk. A model that has seen order
numbers in a conversation will guess neighbouring ones, and a customer asking
about "order 12344" will be shown another customer's order — reported back to
them in fluent, confident prose, with nothing in the answer indicating that it
came from the wrong account. Pradra cannot prevent this for you: it does not
know your customers exist. The `principal` is the only tenant boundary in the
chain that your code controls.

## Getting started

```bash
npm install @pradra/sdk
```

```ts
import { Pradra } from "@pradra/sdk";

const pradra = new Pradra({
  baseUrl: "https://your-host",
  apiKey: process.env.PRADRA_API_KEY!, // an API token, see 82-api-tokens.md
  orgId: process.env.PRADRA_ORG_ID!,
});
```

From here the platform splits in two directions:

- **What your product calls** — predictions, agent runs, conversations,
  document search.
- **What your product serves** — your own tools, executed in your own process.

## Next

- Connect your business code: [Your own tools](74-your-own-tools.md).
- Give your users memory: [Conversations](75-conversations.md).
- Show answers as they are produced: [Streaming](76-streaming.md).
- The loop that uses your tools: [Agents](71-agents.md).
- Step-by-step, with runnable code: [SDK & integration](100-sdk-overview.md).
