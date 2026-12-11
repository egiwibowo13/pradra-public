# Future Enhancement — LLM × Traditional ML Hybrid

**Stage:** 3+ (requires `05-generative-ai.md`; some patterns require Stage 4) · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Combine generative models (LLMs) with the platform's traditional ML capabilities so each does what it is good at: LLMs handle unstructured input, language, and explanation; trained ML models handle calibrated, cheap, auditable prediction on structured data.

This is deliberately **not** a new subsystem. Every hybrid pattern below is a composition of things the platform already defines — capabilities with contracts, feature sets with versioned transforms, workflows, and agents. The enhancement is making the compositions first-class: validated at save time, versioned, evaluated, and monitored like everything else.

## Why hybrid instead of "just use the LLM"

| Concern | Trained ML model | LLM |
| --- | --- | --- |
| Structured/tabular prediction | Calibrated, cheap, fast, auditable | Poor calibration, expensive, non-deterministic |
| Unstructured input (text, documents) | Needs manual feature engineering | Native strength |
| Explaining a result to a human | Numbers (importances, SHAP) | Native strength — but must be grounded |
| Cost per call | Milliseconds, fractions of a cent | Tokens, orders of magnitude more |
| Governance | Acceptance gate, drift, registry — all built | Harder to evaluate (Stage 3 machinery) |

The hybrid rule of thumb the platform should encode: **the LLM touches language at the edges; the trained model makes the prediction in the middle.**

---

# Pattern 1 — LLM as Front-End: Unstructured Input → ML Prediction

An `extraction` capability (Stage 3) turns unstructured input into the structured fields a trained ML capability's contract requires.

```text
Maintenance report (free text / PDF)
    │
    ▼
Extraction capability (LLM)
    │  output contract: {asset_type, operating_hours, last_service_date, anomaly_notes}
    ▼
Contract cross-check (save-time)
    │
    ▼
Predictive Maintenance capability (LightGBM)
    │
    ▼
failure_risk (calibrated probability)
```

**Design intent:**

* Implemented as an **AI Workflow** (`02-ai-workflow.md`) of two capability steps — no new runtime.
* The load-bearing piece is the **contract cross-check**: the extraction capability's *output* contract must satisfy the ML capability's *input* contract (field names, types, required-ness, temporal canonicalization via `internal/pkg/temporal`). This is exactly the P-089 philosophy applied between two capabilities instead of between contract and transform program: validate when the composition is **saved**, flag `invalid` when either contract changes, never fail row-by-row in production.
* Extraction output is validated against its output contract **before** it reaches the ML step (Stage 3 rule) — a hallucinated field type gets a structured error, not a silent bad feature. A field the LLM could not extract is an explicit `null` handled by the ML contract's required/nullable rules, never a guessed value.
* Lineage: the prediction-history record for the ML step references the extraction step's run, so a wrong prediction is traceable to what the LLM extracted.

**Failure honesty rule:** extraction confidence is not calibration. If the downstream decision is consequential, route low-confidence extractions to human review (workflow approval step) rather than letting the ML model consume shaky inputs silently.

---

# Pattern 2 — Embeddings as Features: LLM Representations Inside Classic Models

Text columns in a dataset (e.g. `anomaly_notes`, complaint text) become numeric features via an embedding model, then feed the normal LightGBM/XGBoost pipeline.

```text
Dataset version (has text column)
    │
    ▼ materialization: embed(text_column) @ embedding-model vX  ── frozen at materialization
Feature Set version (embedding columns + regular features, transform lineage records model vX)
    │
    ▼ train / evaluate / publish (standard pipeline)
Serving: embed(request.text_column) @ embedding-model vX  ── SAME pinned version
```

**This is the pattern with the sharpest train/serve-skew edge, and the P-088 discipline applies verbatim:**

* Embedding is **not** an expression-grammar extension. The evaluator (`feature_engineering/expr.go`) stays whitelist-only; embedding runs **out-of-process** as a new transform kind executed by the runtime (built-in adapter or transform plugin per `03-plugin-system.md`), on both the materialization path and the serving path.
* The feature set version **pins the exact embedding model identifier** in its transform lineage. Serving replays the same pinned model — an upgraded embedding model under a trained downstream model is skew by definition. Upgrading the embedding model means a new feature set version and a retrain, enforced structurally (same reasoning as P-088's `reference_time` freeze: the asymmetry/pin is the point, don't "fix" it).
* Dimensionality is part of the feature set schema; a pin mismatch fails loudly at deployment start via the P-089-style gate, not silently at predict time.

**Cost note:** materialization cost = rows × embedding calls. Embedding during materialization must be batched, cached by content hash (identical texts embed once), and budgeted (Stage 3 token accounting applies to training-time embedding too, not just inference).

**Drift note:** PSI per embedding dimension (P-082 machinery) is noise. Drift for embedding features monitors scalar summaries instead — distance-to-training-centroid distribution, norm distribution — fed through the same gauge + alert-rule pipeline, with the same `skipped`-never-zero rule.

---

# Pattern 3 — LLM as Back-End: Grounded Explanation of ML Predictions

An LLM turns a prediction + its explanation data into language a business user can act on.

```text
Prediction {failure_risk: 0.87}
    + local explanation (SHAP values, from 08-other-ideas.md)
    + capability metadata (contract field descriptions)
    │
    ▼
Explanation capability (LLM, templated prompt)
    │
    ▼
"Failure risk is high mainly because operating hours exceed 12,000 since
 the last service (contributes +0.31) and vibration readings are in the
 top decile (+0.22)…"
```

**The grounding rule (non-negotiable):** the LLM **narrates numbers it is given; it never computes, estimates, or extrapolates them.** The prompt template receives the prediction, the SHAP attribution table, and field descriptions as data; the output is post-checked to reference only supplied values (numbers in the output must appear in the input). An explanation that fails the grounding check is dropped in favor of the raw attribution table — a wrong-but-fluent explanation is worse than no explanation.

* Depends on Model Explainability (`08-other-ideas.md`) landing first — the LLM needs real attributions to narrate. Explanations reference **contract input fields**, never internal encoded features (P-082 lesson).
* Same pattern extends to platform surfaces: narrating a drift run ("PSI on `operating_hours` was 0.31, driven by…"), an evaluation report, or a retraining rejection — always narration over stored numbers, produced on demand, clearly labeled as generated.

---

# Pattern 4 — LLM as Router: Agents Calling ML Capabilities as Tools

Stage 4 agents (`06-ai-agent-support.md`) use trained ML capabilities as **tools**: the LLM plans and interprets; the ML models predict.

```text
Goal: "Assess asset A-1042 and recommend action"
    │
Agent (LLM loop)
    ├─ tool: predictive-maintenance.predict(A-1042 features)   → risk 0.87
    ├─ tool: remaining-useful-life.predict(...)                → 40 days
    ├─ reasoning over both results
    └─ finalize → structured recommendation (output contract)
```

**Design intent:** already structurally covered by the agent design — platform-native tools wrap `POST /api/v1/predict/{capability}`. The hybrid-specific additions:

* Tool results carry the prediction's **confidence/probability fields**, and the agent's prompt frames them as calibrated model outputs to be reported, not re-estimated — the agent must not "adjust" a 0.87 to "very likely" on vibes in the final contract output. Numeric fields in the agent's output that originate from tool calls are copied, and the trace proves it.
* Creating a work order or similar action off an ML prediction is a `consequential` tool → human approval, always (agent guardrail table).

---

# Pattern 5 — LLM-Assisted Authoring (platform copilot, smallest scope first)

The lowest-risk hybrid: LLM helps humans configure the ML platform, with every output landing as a **draft the human approves** — the platform's existing gates remain the enforcement.

| Assist | Output lands as |
| --- | --- |
| Draft a capability contract from a plain-language description | Draft `input_schema`/`output_schema`, validated by `ValidateInputTypes()` (P-089) before save |
| Suggest acceptance criteria from capability type + evaluation history | Draft rules in the existing `{"rules":[…]}` format, user reviews |
| Summarize an experiment leaderboard or drift-run history | Read-only text, clearly labeled generated |
| Suggest feature transform expressions | Draft expressions that must parse under the **existing whitelist grammar** (`expr.go`) — the grammar is the guardrail; the LLM gets no new functions |

Nothing here bypasses validation: the LLM proposes, the same parsers/gates that check human input check the proposal. This pattern is the recommended **first slice** of hybrid work — it exercises the adapter/prompt/cost machinery of Stage 3 with no new serving-path risk.

---

# Evaluation and Governance of Hybrids

A hybrid pipeline is only as trustworthy as its weakest stage, so hybrids are evaluated **end-to-end as well as per-stage**:

* Each capability in a hybrid keeps its own evaluation + acceptance gate (extraction accuracy on a golden set; ML metrics as today).
* The composition gets a **workflow-level golden set**: raw unstructured input → expected final output, scored end-to-end. A hybrid where both stages pass individually but the composition fails (extraction field semantics subtly off) must be caught here, before production.
* Promotion of either stage re-runs the composition validation (contract cross-check) and flags dependent workflows — the P-083 principle that promotion re-checks rather than trusts stored results, applied to compositions.
* Cost and latency are budgeted **per composition**, since a "cheap" ML capability behind an LLM front-end inherits LLM cost and tail latency; monitoring dashboards show the pipeline as one unit and per-stage.

---

# What This Requires From Other Enhancements

| Dependency | From | Needed for |
| --- | --- | --- |
| Extraction capability type, adapters, prompt versioning, token accounting | `05-generative-ai.md` | Patterns 1, 3, 5 |
| Embeddings infrastructure (pgvector, embedding adapters) | `05-generative-ai.md` | Pattern 2 |
| Workflow engine + save-time contract validation | `02-ai-workflow.md` | Patterns 1, 4 compositions |
| Out-of-process transform execution | `03-plugin-system.md` | Pattern 2 |
| Agent tool registry + guardrails | `06-ai-agent-support.md` | Pattern 4 |
| Local explanations (SHAP) | `08-other-ideas.md` (explainability) | Pattern 3 |

Suggested build order by risk: **Pattern 5 (authoring assist) → Pattern 3 (grounded explanation) → Pattern 1 (extraction front-end) → Pattern 2 (embedding features) → Pattern 4 (agent routing).** Each step reuses the previous one's machinery and adds exactly one new risk class.

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Train/serve skew via embedding model drift | Embedding model pinned in feature set lineage; upgrade = new version + retrain, enforced at deploy start |
| Hallucinated extraction poisons ML inputs | Output-contract validation before the ML step; explicit nulls, never guesses; human review routing for consequential flows |
| Fluent-but-wrong explanations erode trust | Grounding rule + numeric post-check; fall back to raw attributions |
| LLM "adjusts" calibrated ML outputs | Agent/workflow outputs copy numeric tool results verbatim; trace proves provenance |
| Hybrid cost surprises (LLM cost on every "ML" call) | Per-composition budgets and dashboards; embedding cache by content hash |
| Two-stage pipelines pass alone, fail together | Mandatory end-to-end golden set per composition |

---

# Related Documents

| Topic | Document |
| --- | --- |
| Generative AI (prerequisite) | `docs/future/05-generative-ai.md` |
| AI Workflow (composition machinery) | `docs/future/02-ai-workflow.md` |
| AI Agent Support (Pattern 4) | `docs/future/06-ai-agent-support.md` |
| Plugin System (out-of-process transforms) | `docs/future/03-plugin-system.md` |
| Explainability / drift / cost ideas | `docs/future/08-other-ideas.md` |
| Feature transform consistency | `plans/P-088-feature-transform-expressions.md` |
| Contract validation precedents | `plans/P-089-contract-input-transform-and-crosscheck.md` |
| Summary | `docs/30-future-enhancement.md` |
