# 11-experiment-tracking.md

# Experiment Tracking

## Purpose

This document describes how every model training execution is tracked in Pradra Studio.

Experiment Tracking captures the full context of each training run so that results can be compared, reproduced, and audited.

This document covers experiments, metrics, parameters, logs, artifacts, and comparison.

---

# Experiment Definition

An Experiment is a single execution of a model training job.

It records everything that influenced the outcome so the run can be understood and reproduced later.

An experiment is:

* **Immutable** — once recorded, it cannot be modified
* **Linked** — connected to the dataset, feature set, and model it produced
* **Comparable** — can be compared with other experiments
* **Auditable** — retained for governance and traceability

```text
Training Job
    │
    ▼
Experiment Record
    │
    ├── Parameters
    ├── Metrics
    ├── Logs
    ├── Artifacts
    └── Lineage
```

---

# Experiments

## Experiment Identity

| Field | Description |
| --- | --- |
| experiment_id | Unique identifier |
| capability_id | Capability the experiment belongs to |
| job_id | Training job that produced it |
| status | running, succeeded, failed, cancelled |
| started_at | Start timestamp |
| ended_at | End timestamp |
| duration | Elapsed time |
| created_by | User or system that triggered it |

## Experiment Lineage

An experiment links to every input that influenced its result.

| Link | Description |
| --- | --- |
| dataset_version | Data used for training |
| feature_set_version | Features used for training |
| algorithm | Algorithm used |
| hyperparameters | Hyperparameter values |
| compute_profile | Resources allocated |
| parent_experiment | Optional, if this is a retry or re-run |

## Experiment Status

```text
Running → Succeeded
        ↘ Failed
        ↘ Cancelled
```

A failed experiment is still recorded. Failed runs often contain the most useful debugging information.

---

# Metrics

Metrics are the quantitative measurements of an experiment's result.

## Metric Types

| Type | Description | Example |
| --- | --- | --- |
| Training metric | Computed during training | training_loss, epoch_loss |
| Validation metric | Computed on validation split | val_accuracy, val_rmse |
| Test metric | Computed on held-out test split | test_accuracy, test_rmse |
| Custom metric | User-defined | business_cost, false_negative_cost |

## Metric Record

| Field | Description |
| --- | --- |
| experiment_id | Experiment the metric belongs to |
| name | Metric name |
| value | Numeric value |
| step | Training step or epoch (optional) |
| timestamp | When it was recorded |

## Time-Series Metrics

Some metrics are emitted at each training step, producing a time series.

```text
loss
  │
  │  \\
  │   \\___
  │        \\___
  │             \\___
  │                  \\___
  └─────────────────────── step
```

Time-series metrics power learning curves and convergence diagnostics in the UI.

## Primary Metric

Each capability defines a primary metric used for:

* Selecting the best trial in hyperparameter tuning
* Comparing experiments
* Enforcing acceptance criteria at publish time

---

# Parameters

Parameters capture the configuration of an experiment.

## Parameter Categories

| Category | Examples |
| --- | --- |
| Algorithm | algorithm name, random_seed |
| Hyperparameters | learning_rate, n_estimators, max_depth |
| Data | dataset_version, feature_set_version, split_strategy |
| Compute | cpu, memory, gpu, distributed |
| Tuning | tuning_strategy, max_trials, parallelism |

## Parameter Record

| Field | Description |
| --- | --- |
| experiment_id | Experiment the parameter belongs to |
| name | Parameter name |
| value | Parameter value |
| type | string, number, boolean, object |

Parameters are stored as key-value pairs so that arbitrary configuration can be captured without schema changes.

## Reproducibility

The full parameter set is what makes an experiment reproducible. Combined with the linked dataset and feature set versions, the same experiment can be re-run to verify the result.

---

# Logs

Logs are the textual output of an experiment.

## Log Types

| Type | Description |
| --- | --- |
| Console logs | Stdout and stderr from the training process |
| Framework logs | Logs emitted by the ML framework |
| Platform logs | Logs emitted by the Training Engine |
| Event logs | Structured stage-transition events |

## Log Storage

* Logs are streamed live while the job is running
* Logs are stored persistently after the job ends
* Logs are searchable by experiment ID and severity

## Log Levels

| Level | Use |
| --- | --- |
| DEBUG | Detailed internal state |
| INFO | Normal progress events |
| WARN | Unexpected but recoverable situations |
| ERROR | Failures |

ERROR and WARN logs are highlighted in failure analysis views.

---

# Artifacts

Artifacts are the files produced by an experiment.

## Artifact Types

| Type | Description |
| --- | --- |
| Model binary | The serialized trained model |
| Encoders / Scalers | Fitted preprocessing artifacts |
| Evaluation report | Metrics, confusion matrix, plots |
| Plots | Learning curves, feature importance, residual plots |
| Configuration snapshot | The full resolved configuration |

## Artifact Record

| Field | Description |
| --- | --- |
| experiment_id | Experiment the artifact belongs to |
| name | Artifact name |
| type | Artifact type |
| storage_uri | Location in object storage |
| size_bytes | File size |
| created_at | When it was produced |

## Artifact Storage

Artifacts are stored in object storage and referenced by URI. They are never deleted unless the experiment itself is purged, preserving the ability to inspect any historical run.

---

# Comparison

Experiments are compared to select the best model and understand the effect of changes.

## Comparison Dimensions

| Dimension | Description |
| --- | --- |
| Metric | Compare primary and secondary metrics across runs |
| Parameter | Compare which parameters differ |
| Dataset version | Compare results across dataset versions |
| Feature set version | Compare results across feature set versions |
| Duration / cost | Compare runtime and compute cost |

## Comparison Example

```text
Experiment   Algorithm        Dataset   Feature Set   val_accuracy   Duration
─────────────────────────────────────────────────────────────────────────────
#100         Random Forest    v1        v1            0.81           4m
#105         Random Forest    v1        v2            0.84           4m
#112         Gradient Boost   v2        v2            0.88           9m
#118         Gradient Boost   v2        v2 (tuned)    0.90           22m
```

## Selection

The best experiment is typically the one that:

* Meets acceptance criteria
* Beats the currently active model on the primary metric
* Has acceptable runtime and cost

The selected experiment's candidate model is then promoted to the Model Registry.

---

# Experiment Tracking in the Platform

## Responsibilities

* Record every training run
* Capture parameters, metrics, logs, and artifacts
* Maintain links to dataset and feature set versions
* Support search, filtering, and comparison
* Retain history for audit and governance

## Interactions

```text
Training Engine
    │
    ▼
Experiment Tracking
    │
    ├──► Model Registry (register candidate on success)
    ├──► AI Capability Service (update capability state)
    └──► Monitoring Service (baseline metrics for drift)
```

---

# Best Practices

## Always Track

Never run a training job without experiment tracking. An unrecorded run is invisible and unreproducible.

## Define a Primary Metric

Each capability must have a primary metric. Without one, comparison and tuning selection are subjective.

## Capture Everything That Influences the Result

Parameters, dataset version, feature set version, and seed all matter. Missing any of them breaks reproducibility.

## Keep Failed Experiments

Failed runs are valuable. They document what did not work and often explain why a later run succeeds.

## Compare Before Promoting

Never promote a model without comparing it to the currently active version. A model that looks good in isolation may still be a regression.

## Tag Important Experiments

Use tags or notes to mark experiments that inform decisions. This makes future investigations faster.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Model | 07-ai-model.md |
| Training Engine | 10-training-engine.md |
| Model Evaluation | 12-model-evaluation.md |
| Model Registry | 13-model-registry.md |
| Monitoring | 16-monitoring.md |