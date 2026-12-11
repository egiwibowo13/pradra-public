# Agents

An **agent** is a capability that pursues a goal instead of answering a single
question: given "resolve this billing dispute", it plans, calls
[tools](72-agent-tools-and-approvals.md), observes the results, and works
toward an answer — deciding its own steps as it goes. Pradra Studio runs
agents inside a strict harness: budgeted, fully traced, and gated like every
other capability.

```mermaid
flowchart LR
  G[Goal] --> P[Agent plans next action]
  P --> T[Tool call]
  T -->|consequential| A{{Human approval}}
  A --> T
  T --> O[Observation] --> P
  P -->|goal met| F["Final answer, validated against the contract"]
```

## Guardrails, checked every turn

An agent's configuration sets hard limits, and every one is enforced on every
step — in a fixed order, with no exceptions:

- **Wall-clock time** and **step budget** — a loop that isn't converging is
  stopped, with its full trace intact.
- **Cost per run and per day**, on top of the shared monthly
  [budget](52-budgets-and-costs.md).
- **Tool allowlist** — the agent can only call tools its capability was
  explicitly granted. An ungranted tool is invisible to it.
- **Tools offered per run** — a budgeted subset of the granted tools is put in
  front of the model, because every tool's manifest costs tokens on every turn
  and a long catalogue makes routing worse. This decides what is *advertised*,
  never what may run: an unlisted tool is still callable by name and still
  passes the same checks. `0` means the platform default, not "no tools". See
  [Agent tools & approvals](72-agent-tools-and-approvals.md).
- **Approval for consequential actions** — a tool call that changes the
  outside world always parks for a human; see
  [Agent tools & approvals](72-agent-tools-and-approvals.md).

A refusal (blocked tool, exhausted budget) is fed back to the agent as an
observation — it can adapt its plan — but the limit itself never moves.

## No trace, no run

Every step — each plan, tool call, observation, and violation — is **persisted
before the run proceeds**. There is no such thing as an agent run you can't
reconstruct afterward. The trace viewer shows the whole conversation between
the agent and its tools, step by step.

Two more honesty rules:

- Numbers the agent's final answer reports are **copied verbatim from tool
  observations** where possible — the model may summarize, but measured values
  are pinned, not paraphrased.
- A final answer that doesn't match the capability's output contract is a
  failed *step*, not a delivered answer — the agent keeps trying within its
  budget.

## Knowing which screen the user is on

An agent embedded in your product can be told what the user is looking at: the
product sends a context type and a record id, and the agent starts the turn
already holding a short, curated summary of that record. "Can I still cancel
this?" then resolves without asking which order — the deictic question people
actually type.

The summary is produced by a **read-only** tool the platform calls on your
behalf, through the same checks as any model-issued call. Notice what the
product does *not* send: a label. Free text supplied by a client is text
injected into a prompt, so the agent names the record from data a tool
returned. Grounding is also entirely best-effort — an unknown context type, a
deleted record or a revoked permission simply means the turn proceeds
ungrounded rather than failing.

See [Your own tools](74-your-own-tools.md) for how a product declares this.

## Evaluated before it can serve

Agents pass the same kind of gate as everything else: a **golden set of
goals** is run through the real loop (with side effects disabled), scoring
task success, steps taken, cost, and violations. An agent with no passing
evaluation — or one that fails your
[acceptance criteria](12-acceptance-criteria.md) — cannot be activated. In
production, agent health reports *insufficient evidence* under low traffic
rather than a fabricated "healthy".

## Working with agents in the Studio

1. Create a capability with type `agent` inside a solution; its detail page
   gains tabs: **Model** (the LLM behind it), **Guardrails**, **Tools**
   (grants), **Runs**, and **Evaluation**.
2. Grant it tools from the [tool registry](72-agent-tools-and-approvals.md).
3. Test with runs; open any run's **trace** to watch its reasoning.
4. Build the golden goal set, evaluate, and activate through the gate.

## Next

- What agents are allowed to touch: [Agent tools & approvals](72-agent-tools-and-approvals.md).
- Running an agent inside your own product: [Pradra as your product's AI backend](73-developer-platform.md).
- Watching a run as it happens: [Streaming](76-streaming.md).
