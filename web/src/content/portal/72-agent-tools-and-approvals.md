# Agent tools & approvals

An [agent](71-agents.md) is only as dangerous as what it can touch. In Pradra
Studio, everything an agent can touch is an **agent tool** — registered by an
administrator, granted per capability, and classified by how much damage it
could do. The riskiest class always requires a human signature.

## The tool registry

Tools are registered at the organization level, each with a declared input and
output contract (validated like any capability contract). A tool can be backed
by:

- **Your own code** — a function in your application, reached either by a
  worker your process runs or by a signed webhook to an endpoint you expose.
  This is how an agent looks up a real order or issues a real refund; see
  [Your own tools](74-your-own-tools.md).
- **A capability** — the agent asks one of your deployed models a question.
- **A platform action** — e.g. dataset statistics, document search over a
  [knowledge source](63-knowledge-sources.md), or triggering a
  [connector](22-connectors.md) sync (credentials never pass through the
  agent).
- **A plugin** — custom logic registered through the
  [plugin system](84-plugins.md).

## Side-effect levels

Every tool declares what it does to the world, and the level dictates the
control:

| Level | Meaning | Control |
| --- | --- | --- |
| `read_only` | Looks, never touches. | Allowed freely (if granted). |
| `reversible_write` | Changes something undo-able. | Requires the capability's explicit opt-in. |
| `consequential` | Changes the real world. | **Always parks for human approval. No configuration disables this.** |

## The grant model

Registering a tool does not expose it to anyone. Each agent capability holds
an **allowlist of grants**; a tool that isn't granted is invisible to that
agent — an attempt to call it answers exactly like a tool that doesn't exist.
Every call is also checked against the caller's own
[permissions](81-users-and-roles.md): an agent never has more authority than
the person or token that started the run.

## How many tools reach the model

Every granted tool's name, description and arguments are part of the prompt on
**every turn**. Past a dozen or so, that is both expensive and
counter-productive — a longer catalogue makes the model's choice worse, not
better. So each run is offered a budgeted subset (five by default), chosen by
deterministic keyword scoring rather than by another model call: free,
reproducible, and explainable after the fact.

You can steer the choice with each tool's **routing** metadata — keywords,
patterns for shapes a keyword cannot express (an order-number format, an SKU),
a priority tie-break, and a fallback flag for when nothing scores. Typo
tolerance and prefix matching apply only to words of four characters or more,
so short abbreviations stay exact.

**Being offered is not the same as being allowed.** Routing decides what is
*advertised*; a tool that was not offered is still callable by name and is
still checked by exactly the same grant, permission and side-effect rules. A
tool with no keywords has not been revoked — it simply competes on its name.

The budget itself is set per agent on its **Guardrails** tab. A value of `0`
means the platform default, not "no tools".

## The approval queue

When an agent reaches a `consequential` call, the run parks and the call
appears in the **Agent approvals** queue:

1. Go to **Agent approvals** in the sidebar — every pending call in the
   workspace, with the agent, the tool, and the exact arguments it wants to
   use.
2. Open the run's **trace** to see how the agent got there.
3. **Approve** or **reject**. On approval, the *exact parked call* is
   re-checked from scratch — including your permission to approve it — and
   then executed. A rejection is fed back to the agent as an observation.

Nothing about the parked call can be edited between park and approval; what
you approved is what runs.

## Working with the registry in the Studio

1. Go to **Agent tools** in the sidebar (admin permission required) to
   register and manage tools: backing, contract, side-effect level, routing.
2. For tools backed by your own code, create a **worker pool** first under
   **Tool workers** — a worker connects to a pool by name, so the pool has to
   exist before your process can register into it. Webhook-backed tools are
   created entirely from the **Agent tools** form, including picking or
   creating their signing secret.
3. Grant tools to a specific agent from that capability's **Tools** tab.
4. Watch usage in agent run traces — every call, allowed or refused, is
   recorded.

Tools that registered themselves from a worker manifest are marked *managed by
worker*. They open read-only: the manifest is the source of truth, so a console
edit would be silently overwritten by your next deploy.

## Next

- The loop that uses these tools: [Agents](71-agents.md).
- Wire your own functions in: [Your own tools](74-your-own-tools.md).
