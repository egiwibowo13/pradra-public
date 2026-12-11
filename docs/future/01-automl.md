# Future Enhancement — AutoML

**Stage:** 2 (v2.0) · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Let users produce a capable model without manually choosing algorithms, features, or hyperparameters. The user supplies a capability, a dataset version, and a budget; the platform runs a search and recommends the best candidate.

AutoML is Stage 2 of the product vision — the first major step beyond the v1.x Enterprise ML Platform.

---

# What AutoML Is (and Is Not) Here

AutoML **changes how the training step is produced**, nothing else. Instead of one user-configured experiment, an AutoML search produces many experiments and recommends one. The recommended candidate then flows through the exact same pipeline as a manual candidate: evaluation → acceptance gate → registry → deployment.

It is **not**:

* A new lifecycle. The capability lifecycle (`Draft → Configured → Trained → …`) is unchanged.
* A bypass of governance. The acceptance-criteria gate (P-051) applies to the recommended candidate exactly as it does to a manual one.
* A black box. Every trial is a normal, inspectable Experiment record.

---

# Concepts

## AutoML Search

A new entity: one search request against one capability + dataset version.

```text
AutoML Search
    ├── Search Space        (algorithms × hyperparameter ranges × feature subsets)
    ├── Budget              (max trials, max wall time, max parallel jobs)
    ├── Objective           (metric to optimize, from the capability's evaluation metrics)
    │
    ├── Trial 1 ──► Experiment (normal experiment record, tagged with search_id)
    ├── Trial 2 ──► Experiment
    └── Trial N ──► Experiment
    │
    ▼
Leaderboard ──► Recommended Candidate ──► (standard) Evaluate → Publish → Deploy
```

Lifecycle: `Queued → Running → Completed | Failed | Cancelled`. A completed search always has a leaderboard; it has a recommendation only if at least one trial succeeded.

## Search Space

Derived from the capability type, not hand-built by the user:

| Capability type | Algorithm portfolio (initial) |
| --- | --- |
| classification | LightGBM (default), XGBoost, scikit-learn (logistic regression, random forest) |
| regression | LightGBM (default), XGBoost, scikit-learn (linear, random forest) |
| forecasting | LightGBM with lag features, statistical baselines |
| clustering | k-means, DBSCAN (objective is unsupervised — see Risks) |
| anomaly_detection / time_series_anomaly | isolation forest, one-class methods |
| recommendation | deferred — search space is not well-defined yet |

Hyperparameter ranges ship as per-algorithm defaults in the training runtime, reviewable and overridable per search. Search strategy starts with **random search** (simple, parallel, hard to get wrong), with Bayesian optimization as a later upgrade behind the same API.

## Feature Auto-Selection

Statistical filters (variance, correlation with target) plus model-based importance from early trials. Two hard rules:

* The selected feature subset is materialized as a **normal feature set version** — reviewable, versioned, and reused identically at serve time. No skew-prone shortcut path.
* The user can always see and override the selection before promoting the candidate.

## Recommendation and Explainability

The search recommends the best trial by the objective metric, but the recommendation must be **defensible**: the leaderboard shows every trial's algorithm, hyperparameters, metrics, and training time, and the recommendation record states why it won (metric value, margin over runner-up, any tie-breakers such as model size or latency). Owners will not promote what they cannot explain.

---

# Architecture Fit

* **Orchestration** lives in the Go `training` module (or a thin `automl` module that composes it): a search is a controller that submits N training jobs through the existing `training.Submit` path and watches their experiments. No new execution machinery.
* **Execution** reuses the Python training runtime and the existing NATS JetStream job queue. Search parallelism is just queue depth; the Training Plane already scales on it (`docs/26`).
* **Tracking** reuses the experiment module unchanged, plus a `search_id` lineage column so a search's trials are queryable as a group.
* **Registration** of the recommended candidate reuses P-044 candidate registration.

## Data model sketch

```text
automl_searches: id, org_id, workspace_id, capability_id, dataset_version_id,
                 objective_metric, search_space (jsonb), budget (jsonb),
                 status, recommended_experiment_id, created_at/updated_at/deleted_at
```

Trials need only `experiments.search_id` (nullable FK) — a trial **is** an experiment.

## API sketch

Follows the long-running-operation convention (`202` + job status URL, `docs/22`):

```text
POST /api/v1/capabilities/{id}/automl-searches      → 202 {search_id, status, status_url}
GET  /api/v1/automl-searches/{id}                   → status + budget consumption
GET  /api/v1/automl-searches/{id}/leaderboard       → ranked trials
POST /api/v1/automl-searches/{id}/cancel            → cancel remaining trials
POST /api/v1/automl-searches/{id}/register          → register recommended (or chosen) trial as candidate
```

---

# Budgets (mandatory launch scope)

Compute cost grows with search breadth. Every search **requires** a budget; there is no unlimited default.

| Control | Behavior |
| --- | --- |
| `max_trials` | Hard cap on experiments per search |
| `max_wall_time` | Search stops launching new trials past this; running trials finish |
| `max_parallel` | Cap on concurrent training jobs, so one search cannot starve the org's queue |
| Org-level quota | Concurrent searches and total monthly trials per organization |

Budget enforcement mirrors the retraining module's philosophy (P-083): checks are ordered so a doomed search cannot consume budget, and exhausting a budget produces a `Completed` search with a partial leaderboard — never a `Failed` one.

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Compute cost explosion | Mandatory budgets + org quotas above |
| Users don't trust recommendations | Leaderboard + recommendation rationale; every trial is a normal experiment |
| Auto-selected features cause serving skew | Selection materializes as a normal feature set version, same definition train/serve |
| Unsupervised types have no clean objective | Ship supervised types first; clustering/anomaly need chosen internal metrics (e.g. silhouette) and clear caveats |
| Search overwhelms shared training queue | `max_parallel` per search + separate NATS subject if contention appears (same pattern batch prediction used in P-081) |

---

# Dependencies on Current Platform

All already built: training orchestration (P-040), Python runtime + algorithms (P-041/042), experiment tracking (P-043), candidate registration (P-044), acceptance gate (P-051), registry (P-052). New work is the search controller, budget accounting, leaderboard API/UI, and the org feature flag facility (see `README.md` in this directory).

---

# Related Documents

| Topic | Document |
| --- | --- |
| Training Engine | `docs/10-training-engine.md` |
| Experiment Tracking | `docs/11-experiment-tracking.md` |
| Model Evaluation | `docs/12-model-evaluation.md` |
| Model Registry | `docs/13-model-registry.md` |
| Summary | `docs/30-future-enhancement.md` |
