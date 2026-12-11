# Future Enhancement — AI Agent Support

**Stage:** 4 (v4.0) · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Let AI capabilities act autonomously: plan toward a goal, call tools, observe results, and iterate. Agents build directly on Stage 3 — an agent is a generative capability plus a tool loop, guardrails, and memory.

Agents are still capabilities. They are defined, deployed, monitored, and improved through the standard lifecycle; only the runtime differs.

---

# Concepts

## Agent Capability Type

A new capability type, `agent`, whose contract is goal-shaped:

* **Input contract:** the goal plus typed context fields (same contract machinery as every capability).
* **Output contract:** the structured result the agent must produce. The agent loop runs until it can emit an output that validates against this contract (or a guardrail stops it). The contract is what makes an agent's output consumable by ordinary applications and by AI Workflows (`02-ai-workflow.md`).

Configuration, all versioned with the capability: the underlying generative model (adapter + prompt, from Stage 3), the granted tool set, guardrail limits, and memory policy.

## Tool Registry

Tools are registered functions an agent may call. The registry mirrors the platform's contract philosophy:

| Tool source | Example |
| --- | --- |
| Platform-native | Call another capability's prediction endpoint; query a dataset's statistics |
| Connector-backed | Read from a registered data source (P-085 connectors supply credentials — the agent never sees them) |
| Plugin tools | Org-specific functions, packaged and isolated exactly like plugins (`03-plugin-system.md`) |

Each tool declares a typed input/output schema, a **side-effect class** (`read_only` | `reversible_write` | `consequential`), cost weight, and required permissions. An agent capability is granted an explicit tool allowlist — never "all tools."

## Agent Loop

```text
Goal (contract-validated input)
    │
    ▼
Plan ──► Step ──► Tool call ──► Observation ──► Next step … ──► Finalize
    │                                                             │
    └── every step/tool call traced ────────────────────────────► Result (contract-validated output)
```

The loop executes in the Inference Plane (Python runtime, like serving), with tool calls dispatched through the Go control plane so that **permissions, guardrails, and audit sit on the platform side of the seam** — the model runtime can request a tool call but never execute one directly.

## Memory

* **Short-term:** the run's own step/observation history (bounded by guardrails).
* **Long-term (optional, per capability config):** workspace-scoped store the agent can read/write across runs, built on the embeddings store from Stage 3. Tenant-scoped like everything; memory never crosses workspaces.

---

# Guardrails (mandatory launch scope)

Agents take actions, so guardrails are the launch-blocking core of this design, not polish:

| Guardrail | Behavior |
| --- | --- |
| Step budget | Max steps per run; exceeded → run fails with the trace, never loops forever |
| Cost budget | Token + tool cost-weight budget per run and per capability/day (extends Stage 3 cost accounting) |
| Wall-time limit | Hard timeout per run |
| Tool allowlist | Only granted tools resolvable; unknown tool request is a guardrail violation, logged |
| Side-effect gating | `read_only` tools run freely; `reversible_write` requires the capability config to opt in; **`consequential` tools always require human approval** — the run parks in `awaiting_approval` (P-083 vocabulary), the approver sees the full trace and the exact proposed call, and approval re-validates permissions at approval time |
| Output validation | Final answer must validate against the output contract or the run is `failed`, not "best effort" |

The approval flow deliberately reuses the retraining precedent: park, show evidence, re-check at approval time, record `approved_by`.

---

# Observability

Every run records a full trace: plan, each step, each tool call with inputs/outputs (secrets redacted), each observation, token/cost per step. Traces ride the existing OpenTelemetry pipeline (spans per step/tool call) and land in a queryable run history — the agent analogue of prediction history, written through the same non-blocking pattern (`CLAUDE.md` §6.6).

An agent whose trace cannot explain its result is undebuggable and unapprovable; the trace is a product feature, not just ops telemetry.

## Data model sketch

```text
agent_runs:      id, org_id, workspace_id, capability_id, deployment_id, status,
                 goal (jsonb), result (jsonb), budget_spent (jsonb),
                 started_at/finished_at, error
agent_steps:     id, run_id, seq, kind (plan|tool_call|observation|finalize),
                 tool_id, input/output (jsonb, redacted), tokens, cost_weight,
                 approved_by (for consequential calls)
agent_tools:     id, org_id, name, schema (jsonb), side_effect_class,
                 backing (native|connector|plugin ref), status
```

---

# Evaluation and Monitoring

* **Evaluation before publish:** golden goal sets — known goals with expected outcomes — scored on task success rate, steps taken, cost, and guardrail-violation count. The acceptance gate (P-051) applies over these metrics like any others.
* **Monitoring in production:** success rate, cost per run, step-count distribution, violation rate, approval rate. Same drift philosophy as P-082: sparse traffic yields `skipped` evaluations, never fabricated health.

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Agent takes a harmful action | Side-effect classes; consequential = human approval always; tool allowlists; control-plane-side enforcement |
| Unbounded cost/latency | Step, cost, and wall-time budgets per run and per day |
| Hallucinated tool inputs | Tool input schemas validated before dispatch; failures returned as observations, not executed guesses |
| Prompt injection via tool results | Tool outputs treated as data in the loop template (Stage 3 rule); consequential actions still gated regardless |
| Untraceable behavior | Full trace mandatory; no trace, no run |
| Memory poisoning across runs | Long-term memory opt-in, workspace-scoped, inspectable and wipeable |

---

# Related Documents

| Topic | Document |
| --- | --- |
| Generative AI (prerequisite) | `docs/future/05-generative-ai.md` |
| Plugin isolation (tool plugins) | `docs/future/03-plugin-system.md` |
| AI Workflow (agents as workflow steps) | `docs/future/02-ai-workflow.md` |
| Retraining (approval precedent) | `plans/P-083-retraining.md` |
| Summary | `docs/30-future-enhancement.md` |
