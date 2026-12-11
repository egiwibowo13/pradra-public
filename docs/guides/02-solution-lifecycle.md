# AI Solution Lifecycle (end to end)

This is the whole journey — from "I have a business problem" to "my application
is calling a monitored, governed prediction endpoint" — as one walkthrough. Each
stage says **why it exists (the business reason)**, **who does it**, **the gate or
decision** at that stage, and links to the **UI screen** and the **concept doc**
for the detail.

Nothing here duplicates the concept docs; it threads them together.

## The map

```mermaid
flowchart TD
  S[AI Solution] --> C[AI Capability]
  C --> D[Dataset]
  D --> F[Feature Set]
  F --> T[Training / Experiment]
  T --> E[Evaluation]
  E -->|acceptance criteria| R[Model Registry]
  R -->|promote to Production| DP[Deployment]
  DP --> P[Prediction Service]
  P --> M[Monitoring]
  M -->|drift / schedule| RT[Retraining]
  RT --> T
```

The loop is the point: monitoring feeds retraining, retraining re-enters the same
train → evaluate → promote pipeline. A capability is never "finished."

## Stage by stage

### 1. AI Solution — frame the problem
- **Why:** give the business problem a home so related capabilities share data,
  infra, and governance.
- **Who:** Business Owner.
- **Gate:** none — a Solution starts as `Draft`.
- **UI:** `/solutions` · **Concept:** [AI Solution](05-ai-solution.md)

### 2. AI Capability — define the unit of intelligence
- **Why:** name the specific, outcome-oriented, contract-bound thing you will
  ship (one of the seven types). The **contract** — its declared input fields and
  output — is fixed here and everything downstream must honor it.
- **Who:** Business Owner + Data Scientist.
- **Gate:** the input contract is validated when the capability is saved; an
  unrecognized field type is rejected up front, not at request time.
- **UI:** capability detail under `/solutions/:id` · **Concept:** [AI Capability](06-ai-capability.md)

### 3. Dataset — bring the data in, versioned
- **Why:** learning needs representative history. A Dataset is uploaded,
  validated, and **versioned** — never silently mutated.
- **Who:** Data Scientist. Data can also arrive automatically through a
  **Connector** (Postgres / MySQL / S3).
- **Gate:** validation must pass; the version is immutable once created.
- **UI:** `/datasets`, `/connectors` · **Concept:** [Dataset](08-dataset-management.md)

### 4. Feature Set — turn raw data into model-ready features
- **Why:** models eat features, not raw rows. A Feature Set is a **versioned**
  derivation from a Dataset version (+ the target, if supervised). The same
  definition must be used at train time and serve time — this is what prevents
  *training-serving skew*.
- **Who:** Data Scientist.
- **Gate:** definition validated and versioned; derived-feature expressions are
  whitelist-only.
- **UI:** feature set under `/datasets/:id` · **Concept:** [Feature Set](09-feature-engineering.md)

### 5. Training & Experiment — produce a candidate model
- **Why:** run the actual learning job. Every run is an immutable **Experiment**:
  params, metrics, logs, artifacts, lineage. One Experiment produces one candidate
  Model.
- **Who:** Data Scientist.
- **Gate:** a job ends `Succeeded`, `Failed`, or `Cancelled`; only a success
  yields a candidate.
- **UI:** `/training`, `/training/experiments/:id` · **Concept:** [Training](10-training-engine.md), [Experiment](11-experiment-tracking.md)

### 6. Evaluation — measure the candidate honestly
- **Why:** a metric on held-out data is the only trustworthy judge. Evaluation
  produces the report the promotion gate reads.
- **Who:** Data Scientist.
- **Gate:** none yet — this stage *creates the evidence* the next stage judges.
- **UI:** capability / model detail · **Concept:** [Evaluation](12-model-evaluation.md)

### 7. Model Registry — govern promotion
- **Why:** a trained model is not a production model. The Registry moves a model
  `Registered → Staging → Production → Archived`, and **only a model that passes
  the capability's acceptance criteria may enter or promote**. One active
  Production version per capability. Rollback is a pointer switch, never a retrain.
- **Who:** ML Engineer / approver.
- **Gate:** **acceptance criteria** — every rule must pass, or promotion is blocked
  with a reason, even if the headline metric improved.
- **UI:** `/models`, `/models/:id` · **Concept:** [Model Registry](13-model-registry.md)

### 8. Deployment — expose it as an endpoint
- **Why:** a Production model is only useful once it is running behind a stable
  URL your applications can call.
- **Who:** ML Engineer.
- **Gate:** deployment refuses to start if the capability's input schema doesn't
  declare every source column its feature set reads — a missing column would make
  the model silently serve a constant feature.
- **UI:** `/deployments`, `/deployments/:id` · **Concept:** [Deployment](14-model-deployment.md)

### 9. Prediction — serve answers
- **Why:** this is the payoff — real-time (and batch) predictions through the
  deployment's endpoint, every call logged to Prediction History.
- **Who:** the calling application (via API token); operators watch it.
- **Gate:** each request is validated against the contract before it reaches the
  model; a bad row is rejected, not guessed.
- **UI:** `/deployments/:id`, `/batch-predictions` · **Concept:** [Prediction](15-prediction-service.md)

### 10. Monitoring — watch for trouble
- **Why:** models decay as the world shifts. Monitoring tracks latency/error/
  throughput, quality, and **data / model drift**, and raises alerts.
- **Who:** Operator / ML Engineer.
- **Gate:** drift thresholds; a run with too little traffic is recorded as
  `skipped` (not "no drift") so a quiet endpoint never looks falsely healthy.
- **UI:** `/monitoring`, drift on `/deployments/:id` · **Concept:** [Monitoring](16-monitoring.md)

### 11. Retraining — close the loop
- **Why:** when drift, a schedule, or fresh data says the model is stale,
  retraining re-runs the **same** train → evaluate → promote pipeline on new data
  with the same configuration — and the **same acceptance gate** still applies, so
  automation can never ship a model a human review would have rejected.
- **Who:** automated policy + human approver (approval required by default).
- **Gate:** cooldown, one run at a time, comparison against the active model, an
  auto-promotion budget, and the acceptance gate. A candidate that loses a gate is
  `rejected` — production is left untouched, which is the controls working.
- **UI:** retraining on capability detail · **Concept:** [Retraining](17-retraining.md)

## What to read next

- The people at each stage → [Personas](guide-03-personas.md)
- Why the gates exist → [Governance & Trust](guide-04-governance-trust.md)
- Do it yourself → [Quickstart](guide-05-quickstart.md)
