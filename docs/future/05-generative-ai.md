# Future Enhancement — Generative AI Integration

**Stage:** 3 (v3.0) · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Add generative models (LLMs and beyond) as first-class AI Capabilities alongside traditional ML — same lifecycle, same contracts, same governance. The difference is the model type, the role of prompts, and the shape of evaluation.

---

# New Capability Types

The seven existing types stay untouched. Generative work adds new ones (exact list to be fixed at commitment time):

| Type | Contract shape |
| --- | --- |
| `text_generation` | text/context fields in → generated text out |
| `summarization` | document in → summary out |
| `extraction` | document in → **structured fields out** (the output contract is the extraction schema — this is where the contract model shines) |
| `embedding` | text in → vector out (feeds RAG and similarity) |

Each is still a contract-bound capability: typed input fields, typed outputs, validated by the same machinery P-089 built. Consumers calling `POST /api/v1/predict/{capability}` cannot tell whether a classifier or an LLM answered — that is the point of Preserve the Contract.

---

# The Generative Capability

```text
AI Capability (generative type)
    ├── Prompt (versioned)             — template with typed placeholders bound to input fields
    ├── Model adapter                  — external provider API or self-hosted model
    ├── Generation config              — temperature, max tokens, stop sequences
    └── Knowledge source (optional)    — RAG: retrieval over org documents via embeddings
    │
    ▼
Configure → Evaluate → Publish → Deploy → Predict → Monitor → Improve
```

## Model Adapters

An adapter registry abstracts where generation happens. **Multi-model support — open and closed weights side by side — is a hard requirement**, not a nice-to-have: different capabilities in the same workspace (even the same workflow) may use different models, chosen per use case for quality, cost, and data sensitivity.

* **External providers (closed models)** — Claude, GPT, Gemini, etc., called over their APIs. Credentials live in the platform secret facility (`internal/pkg/secret`, the P-085 pattern): encrypted at rest, never in audit payloads, never in logs, shown once.
* **Self-hosted (open-weight models)** — Llama, Mistral, Qwen, etc., served from the Inference Plane like any other model, just bigger. The choice for data that must not leave the platform.

Adapters implement one common interface (generate, embed, and — where supported — fine-tune), so switching a capability's model is an adapter swap plus re-evaluation, never a rewrite. Adapters pin an exact model identifier per capability version. "The provider silently upgraded the model" is a lineage violation — version pinning is recorded so an output can always be traced to prompt version + model identifier + generation config.

## Prompt Management

Prompts are **part of the capability configuration and versioned with it**: any prompt change produces a new version, is diffable, and is what evaluation ran against. Deploying a capability version means deploying exactly the prompt that passed its evaluation — prompt edits never reach production unevaluated. (This satisfies the "versioned prompts as first-class" idea from the summary doc's ideas table.)

## Fine-Tuning

Fine-tuning a foundation model on an org dataset reuses the training pipeline shape: dataset version (input→output pairs) in → training job (fine-tune) → experiment record → candidate model → evaluation → acceptance gate → registry. It is deliberately just another algorithm family in the training runtime, not a parallel pipeline. A fine-tuned model that fails its golden-set evaluation cannot be published — the same P-051 gate as any LightGBM model — and rollback is a registry pointer switch, never a re-fine-tune.

Two execution paths, one lifecycle:

| | Self-hosted (open weights) | Provider API (closed models) |
| --- | --- | --- |
| Method | LoRA/QLoRA/full fine-tune on platform GPUs in the Training Plane | Provider's fine-tuning API, only where the provider offers one |
| Artifact | Adapter/weight files in object storage, a normal model artifact | A provider-side model ID — the platform never holds the weights |
| Training data | Never leaves the platform | **Uploaded to the provider** — requires explicit per-organization consent, recorded like a license acceptance; refused by default |
| Serving | Inference Plane, like any self-hosted model | Provider API with the fine-tuned model ID via the same adapter |
| Portability | Full | Locked to that provider; the experiment record is the only portable part |

Both paths produce a normal experiment record (dataset version, hyperparameters, provider job ID where applicable, cost) so lineage and comparison work identically. GPU capacity in the Training Plane is a prerequisite for the self-hosted path; fine-tune jobs carry mandatory budgets like AutoML searches.

**Embedding fine-tuning** (open models) goes through the same path. A domain-tuned embedding model benefits both RAG retrieval and embedding-as-feature pipelines (`09-llm-ml-hybrid.md` Pattern 2) — and its version pin in feature-set lineage matters even more there, since swapping it under a trained downstream model is training-serving skew.

## RAG and Embeddings Store

* Knowledge sources are ingested (chunk → embed → store) into a vector store. First implementation: **pgvector on the existing PostgreSQL 16** — boring where it matters, portable, no new stateful service until scale demands one.
* Retrieval config (top-k, filters, source scoping) is part of the capability version.
* Knowledge sources are workspace-scoped like datasets; retrieval can never cross the tenant boundary.
* Lineage: a RAG answer records which chunks were retrieved, so an answer is explainable after the fact.

---

# Evaluation (the hard part)

Generative output has no single accuracy number. The evaluation pipeline gains generative strategies, but the **acceptance-criteria gate stays the same shape** — rules over named numeric metrics — so publishing/promotion machinery (P-051/P-052) is unchanged:

| Strategy | Produces |
| --- | --- |
| Golden set | Curated inputs + reference outputs; exact/fuzzy match for extraction, similarity scores for generation |
| Structural checks | For `extraction`: % of outputs that validate against the output contract |
| LLM-as-judge | A judge model scores outputs on rubric dimensions; judge model + rubric are versioned like everything else |
| Safety checks | % flagged by content filters (a metric a gate rule can cap at ~0) |

A capability with no evaluation cannot be published — same rule as today.

---

# Cost Control (mandatory launch scope)

LLM inference is metered spend, not just cluster load. Before broad enablement:

* **Token accounting** per prediction, aggregated per capability/workspace/org — recorded in prediction history alongside latency.
* **Budgets:** monthly token/cost budgets per capability and per org; hard-stop returns the standard `429 RATE_LIMITED` envelope when exhausted.
* **Quotas:** rate limits per deployment, concurrency caps for self-hosted models.
* Cost surfaces in the monitoring dashboards next to latency/error/throughput (P-070–072 extension).

---

# Safety (mandatory launch scope)

* **Prompt injection:** retrieved documents and user input are data, never trusted instructions; template structure separates them. Extraction outputs are validated against the output contract before being returned.
* **Content filtering:** configurable input/output filters per capability; filter hits are logged to prediction history and metered as a metric.
* **PII:** knowledge-source ingestion offers PII scanning; flagged sources need explicit acknowledgment.

---

# Monitoring and Drift

Operational metrics carry over directly. Quality drift changes shape: instead of PSI over feature distributions (P-082), generative capabilities monitor output-length/refusal-rate/filter-hit distributions, plus periodic re-runs of the golden set against production config. The P-082 principle carries over verbatim: **too little evidence is `skipped`, never a good score.**

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Runaway inference cost | Token budgets, quotas, per-capability accounting — launch scope, not follow-up |
| Unevaluated prompt changes in prod | Prompts versioned with the capability; deploy only evaluated versions |
| Provider model changes under a pinned capability | Exact model identifier pinned + recorded; adapter surfaces provider deprecations |
| Training data leaves the platform via provider fine-tuning | Refused by default; explicit per-org consent recorded before any upload; self-hosted path offered as the alternative |
| Fine-tuned artifacts locked to one provider | Portability difference stated up front in the experiment record; open-weight path keeps full artifact ownership |
| Prompt injection / unsafe output | Template/data separation, output contract validation, content filters |
| Judge-model circularity (LLM grading LLM) | Judge + rubric versioned; golden set + structural checks as non-LLM anchors |
| Vector store becomes a second source of truth | pgvector inside the existing Postgres, tenant-scoped, ingested from versioned sources |

---

# Related Documents

| Topic | Document |
| --- | --- |
| AI Capability & contract | `docs/06-ai-capability.md` |
| Model Evaluation | `docs/12-model-evaluation.md` |
| Prediction Service | `docs/15-prediction-service.md` |
| Monitoring / Drift | `docs/16-monitoring.md`, `plans/P-082-drift-detection.md` |
| Security / Secrets | `docs/25-security.md`, `plans/P-085-connectors.md` |
| Summary | `docs/30-future-enhancement.md` |
