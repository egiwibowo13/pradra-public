// Package agent implements the Agent Runtime (P-161) and agent evaluation
// (P-162): the `agent` capability type whose goal-shaped runs execute a
// plan → tool call → observation loop against the capability's pinned LLM
// adapter (P-140), with every tool call dispatched through the agent tool
// registry (P-160) on the control-plane side of the seam.
//
// Guardrails are launch scope, enforced in a fixed order every turn: wall
// time, step budget, per-run/per-day cost budgets (plus the shared P-145
// monthly budgets), the tool allowlist and arg validation (inside dispatch),
// side-effect gating (consequential ⇒ the run parks in awaiting_approval, the
// P-083 vocabulary), and finalize-time output-contract validation — a result
// that does not validate fails the run, never "best effort".
//
// The trace is a product feature: every step is persisted synchronously as
// run STATE (approval resumes from it), so a run without a trace cannot
// exist. Evaluation (P-162) scores golden goal sets into named metrics read
// by the UNCHANGED P-051 acceptance gate; activation is the publish gate.
//
// See docs/future/06-ai-agent-support.md, plans/P-161-agent-runtime.md and
// plans/P-162-agent-eval-monitoring.md.
package agent
