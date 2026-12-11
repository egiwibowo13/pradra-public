# 10-training-engine.md

# Training Engine

## Purpose

This document describes the AI training process in Pradra Studio.

The Training Engine is responsible for executing model training jobs, from receiving a training request to producing a candidate model artifact.

This document covers the training pipeline, algorithms, hyperparameters, resource management, and job execution.

---

# Training Engine Definition

The Training Engine is the compute service that turns a training configuration into a trained model artifact.

It is:

* **Job-based** — every training run is an asynchronous job
* **Isolated** — each job runs in its own execution environment
* **Reproducible** — full configuration and inputs are recorded
* **Elastic** — compute scales based on job demand
* **Observable** — jobs emit logs, metrics, and status events

```text
Training Request
    │
    ▼
Training Engine
    │
    ▼
Candidate Model + Artifacts
```

The Training Engine works with Experiment Tracking to record the run, and with the Model Registry to register successful outputs.

---

# Training Pipeline

A training pipeline is the sequence of steps executed for one training job.

```text
Job Queued
    │
    ▼
Resolve Inputs (dataset version, feature set version)
    │
    ▼
Allocate Compute
    │
    ▼
Prepare Training Data (split, shuffle)
    │
    ▼
Fit Encoders / Scalers (if not pre-fitted)
    │
    ▼
Train Model
    │
    ▼
Evaluate on Validation Split
    │
    ▼
Produce Artifacts (model binary, metadata)
    │
    ▼
Register Candidate Model
    │
    ▼
Job Completed
```

## Pipeline Stages

| Stage | Description |
| --- | --- |
| Resolve | Load the exact dataset and feature set versions |
| Allocate | Reserve compute resources for the job |
| Prepare | Apply train/validation/test split and shuffling |
| Fit | Fit encoders and scalers on the training split |
| Train | Run the algorithm to fit the model |
| Evaluate | Compute metrics on validation split |
| Produce | Serialize the model binary and metadata |
| Register | Create a candidate model version and an experiment record |

Each stage emits status events so the job can be monitored in real time.

## Pipeline Failure

Any stage can fail. On failure:

* The job is marked as failed
* Partial artifacts are discarded
* The failure reason is recorded in the experiment
* No candidate model is registered

---

# Algorithms

The Training Engine supports a set of algorithms grouped by capability type.

## Supervised Algorithms

| Algorithm | Suitable For |
| --- | --- |
| Logistic Regression | Binary / multiclass classification, linear baseline |
| Linear Regression | Regression, linear baseline |
| Decision Tree | Classification, regression, interpretable |
| Random Forest | Classification, regression, robust |
| Gradient Boosting | Classification, regression, strong tabular performance |
| XGBoost / LightGBM | Classification, regression, large tabular data |
| Neural Network (MLP) | Classification, regression, non-linear |
| LSTM / Transformer | Forecasting, sequence tasks |

## Unsupervised Algorithms

| Algorithm | Suitable For |
| --- | --- |
| K-Means | Clustering |
| DBSCAN | Density-based clustering |
| Hierarchical Clustering | Clustering with hierarchy |
| Isolation Forest | Anomaly detection |
| One-Class SVM | Anomaly detection |
| Autoencoder | Anomaly detection, representation learning |

## Specialized Algorithms

| Algorithm | Suitable For |
| --- | --- |
| ARIMA / Prophet | Forecasting |
| Collaborative Filtering | Recommendation |
| Matrix Factorization | Recommendation |
| Two-Tower Models | Recommendation |

## Algorithm Extensibility

Algorithms are pluggable. A new algorithm can be registered with the Training Engine by providing:

* A training entrypoint
* A prediction entrypoint
* A hyperparameter schema
* A metrics contract

This allows the platform to grow without changing the engine itself.

---

# Hyperparameters

Hyperparameters control the learning process and are specific to each algorithm.

## Hyperparameter Specification

| Field | Description |
| --- | --- |
| name | Hyperparameter name |
| type | number, integer, string, categorical |
| default | Default value |
| bounds | Min/max for numeric ranges |
| values | Allowed values for categorical |

## Tuning Strategies

The Training Engine can run multiple trials to find good hyperparameters.

| Strategy | Description |
| --- | --- |
| None | Use the provided hyperparameters as-is |
| Grid | Exhaustive search over a discrete parameter grid |
| Random | Random samples within bounds |
| Bayesian | Surrogate-model-guided search |

## Tuning Process

```text
Tuning Strategy
    │
    ▼
Trial 1 ──► Experiment ──► Metric
Trial 2 ──► Experiment ──► Metric
Trial 3 ──► Experiment ──► Metric
    │
    ▼ best trial
Selected Candidate Model
```

* Each trial is recorded as a separate experiment
* The tuning metric determines which trial wins
* The winning trial's model is registered as the candidate

## Compute Impact

Tuning multiplies compute cost. The configuration includes `max_trials` and `parallelism` to bound cost and runtime.

---

# Resource Management

Training jobs are compute-heavy and must be managed carefully in a multi-tenant platform.

## Compute Profiles

A compute profile describes the resources allocated to a job.

| Field | Description |
| --- | --- |
| cpu | Number of CPU cores |
| memory | Memory in GB |
| gpu | Number and type of GPUs |
| disk | Working disk size |

## Predefined Profiles

| Profile | cpu | memory | gpu | Use Case |
| --- | --- | --- | --- | --- |
| small | 2 | 4GB | 0 | Linear models, small datasets |
| medium | 4 | 16GB | 0 | Tree-based models, medium datasets |
| large | 8 | 32GB | 1 | Deep learning, large datasets |
| xlarge | 16 | 64GB | 4 | Large deep learning, distributed |

## Quota Enforcement

Each organization has compute quotas enforced by the Training Engine:

* Max concurrent jobs
* Max total CPU / GPU
* Max runtime per job

Jobs exceeding quotas are queued rather than rejected, and start when capacity frees up.

## Distributed Training

For large models, the Training Engine supports distributed training:

* Data-parallel training across multiple workers
* Gradient synchronization
* Shared storage for checkpoints

Distributed jobs require a compatible algorithm and a multi-worker compute profile.

---

# Job Execution

Every training run is executed as an asynchronous job.

## Job States

```text
Queued → Running → Succeeded
                ↘ Failed
                ↘ Cancelled
                ↘ Timed Out
```

| State | Description |
| --- | --- |
| Queued | Waiting for compute capacity |
| Running | Currently executing |
| Succeeded | Completed and produced a candidate model |
| Failed | Execution error |
| Cancelled | Stopped by the user |
| Timed Out | Exceeded max_runtime |

## Job Lifecycle

```text
Submit Job
    │
    ▼
Validate Configuration
    │
    ▼
Enqueue
    │
    ▼ capacity available
Allocate Worker
    │
    ▼
Run Pipeline
    │
    ▼
Release Worker
    │
    ▼
Record Outcome in Experiment
```

## Job Control

| Operation | Description |
| --- | --- |
| Submit | Create a new training job |
| Cancel | Stop a running or queued job |
| Retry | Re-run a failed job with the same configuration |
| Promote | Register the candidate model from a succeeded job |

## Logs and Artifacts

During execution the job produces:

* Console logs (streamed and stored)
* Metric events (emitted as training progresses)
* Artifacts (model binary, encoders, scalers, plots)
* A final experiment record

All of these are linked to the experiment and retained for reproduction and auditing.

---

# Training Engine in the Platform

## Responsibilities

* Execute training jobs asynchronously
* Allocate and manage compute resources
* Apply quotas and prioritization
* Emit logs, metrics, and artifacts
* Coordinate with Experiment Tracking and the Model Registry

## Interactions

```text
AI Capability Service
    │
    ▼ training request
Training Engine
    │
    ├──► Dataset Service (load dataset version)
    ├──► Feature Engineering Service (load feature set version)
    ├──► Experiment Tracking (record run)
    ├──► Model Registry (register candidate)
    └──► Monitoring Service (emit job metrics)
```

---

# Best Practices

## Start Simple

Begin with a simple algorithm and a small compute profile. Scale up only when justified by measured improvement.

## Always Record the Experiment

Never run training without Experiment Tracking. An unrecorded run cannot be compared, reproduced, or audited.

## Bound Tuning Cost

Set `max_trials` and `max_runtime` for every tuning job. Unbounded tuning consumes compute without delivering proportional value.

## Use Reproducible Seeds

Set a fixed random seed so that the same configuration produces the same model. This is essential for debugging.

## Validate Before Scaling

Confirm a pipeline runs successfully on a small compute profile before allocating GPUs. Large profiles should run proven pipelines.

## Clean Up Failed Runs

Failed jobs should not leave orphaned artifacts. The engine must release workers and discard partial outputs on failure.

## Prefer Asynchronous Execution

Never block an API request on training. Training jobs are long-running and must be submitted and polled.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Model | 07-ai-model.md |
| Dataset Management | 08-dataset-management.md |
| Feature Engineering | 09-feature-engineering.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Model Evaluation | 12-model-evaluation.md |
| Model Registry | 13-model-registry.md |
| Deployment Architecture | 26-deployment-architecture.md |