# Future Enhancement — Detailed Design Notes

## Purpose

This directory expands `docs/30-future-enhancement.md` into one detailed design note per planned enhancement. The parent document remains the summary and the single place that lists what is planned; each file here goes deeper on concepts, architecture fit, domain model impact, API direction, and risks.

None of this is committed for v1.x. These documents capture **direction and design intent**, not scope or dates. Dates belong in `docs/29-development-roadmap.md` once a stage is committed.

---

# Documents

| Document | Enhancement | Stage |
| --- | --- | --- |
| [01-automl.md](01-automl.md) | AutoML — automated algorithm/feature/hyperparameter search | Stage 2 (v2.0) |
| [02-ai-workflow.md](02-ai-workflow.md) | AI Workflow — compose capabilities into business processes | Cross-cutting |
| [03-plugin-system.md](03-plugin-system.md) | Plugin System — custom algorithms, connectors, metrics, transforms | Cross-cutting |
| [04-ai-marketplace.md](04-ai-marketplace.md) | AI Marketplace — share solution templates, capabilities, models | Stage 5 (v5.0) |
| [05-generative-ai.md](05-generative-ai.md) | Generative AI Integration — LLM capabilities, prompts, RAG | Stage 3 (v3.0) |
| [06-ai-agent-support.md](06-ai-agent-support.md) | AI Agent Support — autonomous tool-using capabilities | Stage 4 (v4.0) |
| [07-multi-cloud.md](07-multi-cloud.md) | Multi-Cloud Deployment — AWS/GCP/Azure/on-prem portability | Cross-cutting |
| [08-other-ideas.md](08-other-ideas.md) | Feature store, labeling, explainability, fairness, cost, streaming | Unstaged |
| [09-llm-ml-hybrid.md](09-llm-ml-hybrid.md) | LLM × Traditional ML hybrid patterns — extraction front-ends, embedding features, grounded explanations, agent routing, authoring assist | Stage 3+ |
| [10-generative-ai-operating-model.md](10-generative-ai-operating-model.md) | Generative AI operating model — two deployment modes (SaaS / on-prem BYO-GPU), model sourcing (never host our own), fine-tuning (one Runner, three backends), staged rollout, and hide-not-delete of what's built | Stage 3 |

---

# Shared Design Rules

Every enhancement in this directory is designed under the same constraints. A future plan (`plans/P-xxx`) that violates one of these needs an explicit decision first.

## Extend, don't rewrite

Each enhancement builds **on** the existing lifecycle (define → train/configure → evaluate → publish → deploy → monitor → retrain), never beside it. If a design introduces a second, parallel way to get a model into production, the design is wrong.

## Preserve the contract

The capability input/output contract (`docs/06-ai-capability.md`, implemented in `internal/modules/ai_capability/contract.go` since P-089) is the platform's stable consumer-facing surface. Enhancements may add capability types and field types, but existing contracts must keep working unchanged.

## Reuse the promotion gate

Anything that produces a candidate model — AutoML, retraining, fine-tuning, marketplace instantiation — goes through the same acceptance-criteria gate (P-051) and model registry promotion path (P-052). No enhancement gets its own promotion logic; P-083 (retraining) already set this precedent by calling `Publish` → `Activate` instead of reimplementing the gate.

## Stay tenant-aware

Every new table carries `org_id` and/or `workspace_id`, soft delete, and the conventions in `CLAUDE.md` §6.1. Every new API is scoped by the caller's workspace context. Marketplace and shared plugins are the only deliberate cross-tenant surfaces, and both require explicit publish/certify steps.

## Ship behind feature flags

Each enhancement lands behind a per-organization feature flag and is enabled once proven. This implies a small feature-flag facility (org-level boolean/config flags) is a prerequisite shared by all of these enhancements — it should be built once, first, not per-enhancement.

## Budget the expensive ones

AutoML searches, LLM inference, and agent runs consume unbounded compute or third-party spend. Each of those designs includes quotas and budgets as **mandatory launch scope**, not follow-ups.

## Isolate untrusted code

Plugins and agent tools execute code that Pradra did not write. They run in isolated runtimes with resource quotas and no ambient credentials. The P-088 lesson generalizes: the in-process expression evaluator stays whitelist-only forever; anything Turing-complete runs out-of-process.

---

# Reading Order

Read `docs/30-future-enhancement.md` first for the summary and stage map, then the file here for whichever enhancement you are designing or estimating. Each file ends with the concept docs it builds on.
