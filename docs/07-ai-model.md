# 07-ai-model.md

# AI Model

## Purpose

This document describes the AI Model concept in detail.

An AI Model is the machine learning artifact that powers an AI Capability. It is produced through training, registered as a versioned artifact, and deployed to serve predictions.

This document covers the model definition, model types, training configuration, versioning, and publishing.

---

# Model Definition

An AI Model is a trained artifact that maps inputs to outputs according to the contract defined by its parent AI Capability.

A model is:

* **Trained** — produced by an experiment, not defined statically
* **Versioned** — every training run produces a new candidate version
* **Evaluated** — measured against metrics before it can be promoted
* **Publishable** — only published versions can be deployed
* **Traceable** — linked to the dataset, feature set, and experiment that produced it

A capability is backed by one active model version at a time, but may retain many versions for rollback and comparison.

## Model vs Capability

| Aspect | AI Capability | AI Model |
| --- | --- | --- |
| Orientation | Business outcome | Trained artifact |
| Contract | Defines input/output | Fills the contract |
| Versioning | Capability version | Model version |
| Count per capability | One | Many (one active) |
| Lifecycle | Business-driven | Training-driven |

The capability defines what to predict; the model defines how to predict it.

---

# Model Types

Model types are determined by the capability type and the algorithm used.

## Supervised Models

| Model Type | Output | Example Algorithms |
| --- | --- | --- |
| Classification | Categorical label | Logistic Regression, Random Forest, Gradient Boosting, Neural Network |
| Regression | Continuous value | Linear Regression, Random Forest, Gradient Boosting, Neural Network |
| Forecasting | Future time series values | ARIMA, Prophet, LSTM, Temporal Fusion Transformer |

## Unsupervised Models

| Model Type | Output | Example Algorithms |
| --- | --- | --- |
| Clustering | Group assignment | K-Means, DBSCAN, Hierarchical Clustering |
| Anomaly Detection | Anomaly score / flag | Isolation Forest, One-Class SVM, Autoencoder |

## Specialized Models

| Model Type | Output | Example Algorithms |
| --- | --- | --- |
| Recommendation | Ranked item list | Collaborative Filtering, Matrix Factorization, Two-Tower |
| Time Series Anomaly | Anomaly flag over time | Isolation Forest, LSTM-Autoencoder |

## Selection Guidance

The capability type narrows the candidate algorithms, but the final choice is made during experimentation. Multiple algorithms are typically tried and compared through experiments before one is published.

---

# Training Configuration

Training configuration defines how a candidate model is produced.

## Core Configuration

| Field | Description |
| --- | --- |
| capability_id | Capability the model belongs to |
| algorithm | Algorithm used for training |
| dataset_version | Dataset version used for training |
| feature_set_version | Feature set version used for training |
| target_variable | Target column for supervised models |
| split_strategy | Train/validation/test split strategy |
| random_seed | Seed for reproducibility |

## Hyperparameters

Hyperparameters control the learning process and are specific to the algorithm.

| Field | Description |
| --- | --- |
| hyperparameters | Algorithm-specific tunable parameters |
| tuning_strategy | none, grid, random, bayesian |
| tuning_metric | Metric to optimize during tuning |
| max_trials | Maximum number of tuning trials |

## Compute Configuration

| Field | Description |
| --- | --- |
| compute_profile | CPU, memory, GPU allocation |
| distributed | Whether distributed training is used |
| max_runtime | Timeout for the training job |
| parallelism | Number of parallel trials (for tuning) |

## Reproducibility

A model version is only meaningful if it can be reproduced. The full training configuration is captured and stored alongside the model.

```text
Model Version
    │
    ├── algorithm
    ├── hyperparameters
    ├── dataset_version
    ├── feature_set_version
    ├── split_strategy
    ├── random_seed
    └── compute_profile
```

Any change in these inputs produces a new model version.

---

# Versioning

Every training run produces a new model version. Versions are immutable once created.

## Version Identity

| Field | Description |
| --- | --- |
| model_id | Identifier of the model family |
| version | Version number within the family |
| experiment_id | Experiment that produced the version |
| created_at | Training timestamp |
| created_by | User who triggered training |

## Version Lineage

```text
Capability
    │
    └── Model Family
            │
            ├── v1 ── Experiment #100 (dataset v1, feature set v1)
            ├── v2 ── Experiment #105 (dataset v1, feature set v2)
            ├── v3 ── Experiment #112 (dataset v2, feature set v2)
            └── v4 ── Experiment #118 (dataset v2, feature set v2, tuned)
```

Each version records the exact dataset, feature set, and experiment that produced it, enabling full traceability.

## Version Status

A model version moves through statuses as it is evaluated and promoted.

```text
Draft → Evaluated → Published → Archived
```

| Status | Meaning |
| --- | --- |
| Draft | Training completed; not yet evaluated |
| Evaluated | Evaluation metrics recorded |
| Published | Approved for deployment |
| Archived | Superseded or retired |

Only one published version is active for a capability at a time. Other published versions are retained for rollback.

## What Triggers a New Version

| Change | New Version? |
| --- | --- |
| New experiment / retraining | Yes |
| Different dataset version | Yes |
| Different feature set version | Yes |
| Different hyperparameters | Yes |
| Metadata-only update (description, tags) | No |
| Promotion to published | No (status change only) |

---

# Publishing

Publishing is the act of promoting an evaluated model version to production readiness.

## Publishing Flow

```text
Experiment
    │
    ▼
Candidate Model (Draft)
    │
    ▼
Evaluation
    │
    ▼ meets acceptance criteria
Evaluated
    │
    ▼ approved by owner
Published
    │
    ▼
Deployable
```

## Acceptance Criteria

Before a model can be published, it must meet acceptance criteria defined at the capability level.

| Criterion | Example |
| --- | --- |
| Minimum metric threshold | Accuracy ≥ 0.85 |
| Comparison against current | Must beat the active published version |
| No critical bias | Fairness metrics within bounds |
| Latency budget | Inference latency ≤ 100ms |

A model that fails acceptance criteria remains in Evaluated status and is not promoted.

## Promotion and Rollback

| Operation | Description |
| --- | --- |
| Promote | Mark a version as the active published version for a capability |
| Rollback | Revert the active version to a previously published version |
| Archive | Mark a published version as no longer relevant |

Promotion switches which published version is active. The previously active version remains published and available for rollback.

```text
v1 (published, archived)
v2 (published, active)  ← rollback target
v3 (published, active)  ← current
v4 (evaluated)
```

Rolling back from v3 to v2 is a metadata switch; no retraining or redeployment of the model binary is required, though the deployment is updated to serve v2.

---

# Model in the Platform

The AI Model Service and Model Registry together manage models.

## AI Model Service

* Register model definitions and families
* Track versions and lineage
* Link models to capabilities

## Model Registry

* Store published, production-ready versions
* Manage promotion and rollback
* Enforce acceptance criteria
* Retain model metadata and artifacts

## Interactions

```text
Training Engine
    │
    ▼
Experiment Tracking ──► AI Model Service (register version)
                                │
                                ▼
                        Evaluation
                                │
                                ▼
                        Model Registry (publish)
                                │
                                ▼
                        Deployment Service
```

---

# Best Practices

## Always Version

Never overwrite a model. Every training run produces a new version, so history is always preserved and rollback is always possible.

## Capture Full Lineage

Record the dataset version, feature set version, and experiment that produced each model. Without lineage, reproduction and debugging become impossible.

## Publish with Criteria

Never publish a model without explicit acceptance criteria. Subjective promotion leads to regressions in production.

## Compare Against the Active Version

A new model should beat the currently active version on the primary metric before being promoted. Otherwise, keep the current version.

## Keep One Active Version

A capability must have one active published version at a time. Multiple active versions split traffic and make monitoring ambiguous.

## Archive Old Versions

Retain published versions for rollback, but archive versions that are no longer relevant to keep the registry navigable.

## Reproduce Before Debugging

When a production model misbehaves, first reproduce the issue using the stored lineage. Trying to fix a model whose training context is unknown is a waste of effort.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Capability | 06-ai-capability.md |
| Dataset Management | 08-dataset-management.md |
| Feature Engineering | 09-feature-engineering.md |
| Training Engine | 10-training-engine.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Model Evaluation | 12-model-evaluation.md |
| Model Registry | 13-model-registry.md |
| Model Deployment | 14-model-deployment.md |