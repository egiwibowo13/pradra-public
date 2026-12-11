# 12-model-evaluation.md

# Model Evaluation

## Purpose

This document describes how model quality is evaluated before deployment in Pradra Studio.

Evaluation is the gate between training and production. A model that has not been evaluated cannot be published, and a model that fails acceptance criteria cannot be promoted.

This document covers evaluation metrics, classification metrics, regression metrics, performance reports, and acceptance criteria.

---

# Evaluation Definition

Model Evaluation is the process of measuring how well a candidate model performs on held-out data before it is promoted.

Evaluation is:

* **Standardized** — uses a fixed set of metrics per capability type
* **Reproducible** — runs on a defined evaluation split
* **Comparable** — produces metrics that can be compared across experiments
* **Gating** — blocks promotion until acceptance criteria are met

```text
Trained Model
    │
    ▼
Evaluation Split
    │
    ▼
Metrics Computed
    │
    ▼
Report Generated
    │
    ▼
Acceptance Check
    │
    ├── Pass ──► Eligible for Publish
    │
    └── Fail ──► Remains Evaluated
```

---

# Evaluation Setup

## Evaluation Split

Evaluation runs on a held-out portion of the dataset that was not used for training.

| Split | Purpose |
| --- | --- |
| Train | Used to fit the model |
| Validation | Used during training for tuning and early stopping |
| Test | Used once for final evaluation |

The evaluation split is defined at the feature set level and is fixed for a given feature set version.

## Evaluation Inputs

| Input | Description |
| --- | --- |
| model_artifact | The candidate model binary |
| feature_set_version | Provides the evaluation split and preprocessing |
| dataset_version | Source data for the split |
| capability_type | Determines which metrics apply |

---

# Evaluation Metrics

The set of metrics computed depends on the capability type.

## Common Metrics

These apply across most supervised capability types.

| Metric | Description |
| --- | --- |
| primary_metric | The metric chosen for tuning and gating |
| secondary_metrics | Additional metrics for context |
| latency_p50 | Median inference latency |
| latency_p95 | 95th percentile inference latency |
| throughput | Predictions per second |

---

# Classification Metrics

Classification capabilities predict a categorical label.

## Binary Classification

| Metric | Description |
| --- | --- |
| accuracy | Fraction of correct predictions |
| precision | TP / (TP + FP) |
| recall | TP / (TP + FN) |
| f1_score | Harmonic mean of precision and recall |
| roc_auc | Area under the ROC curve |
| pr_auc | Area under the precision-recall curve |
| confusion_matrix | Counts of TP, FP, TN, FN |

## Multiclass Classification

| Metric | Description |
| --- | --- |
| accuracy | Fraction of correct predictions |
| precision_macro | Precision averaged across classes |
| recall_macro | Recall averaged across classes |
| f1_macro | F1 averaged across classes |
| precision_weighted | Precision weighted by class support |
| recall_weighted | Recall weighted by class support |
| confusion_matrix | Full matrix of actual vs predicted |

## Probabilistic Outputs

For models that output probabilities:

| Metric | Description |
| --- | --- |
| log_loss | Cross-entropy loss |
| brier_score | Mean squared error of probabilities |
| calibration | Reliability of predicted probabilities |

## Threshold Tuning

For binary classification, the operating threshold can be tuned to trade precision against recall. The chosen threshold is recorded as part of the evaluation so the same threshold is used at serving time.

---

# Regression Metrics

Regression capabilities predict a continuous value.

| Metric | Description |
| --- | --- |
| mae | Mean absolute error |
| mse | Mean squared error |
| rmse | Root mean squared error |
| r2 | Coefficient of determination |
| mape | Mean absolute percentage error |
| max_error | Worst single prediction error |

## Residual Analysis

Regression evaluation also produces residual diagnostics:

* Residual distribution
* Predicted vs actual plot
* Residuals vs predicted plot

These help detect bias and heteroscedasticity that single-number metrics hide.

---

# Forecasting Metrics

Forecasting capabilities predict future values over a time horizon.

| Metric | Description |
| --- | --- |
| mae | Mean absolute error across the horizon |
| rmse | Root mean squared error across the horizon |
| mape | Mean absolute percentage error |
| smape | Symmetric mean absolute percentage error |
| horizon_accuracy | Directional accuracy at each horizon step |

Forecasting evaluation preserves the temporal order of the evaluation split to avoid look-ahead bias.

---

# Clustering Metrics

Clustering capabilities group items without labels.

| Metric | Description |
| --- | --- |
| silhouette_score | Cohesion vs separation |
| davies_bouldin | Lower is better |
| calinski_harabasz | Higher is better |
| inertia | Sum of distances to centroids |
| cluster_sizes | Number of items per cluster |

Clustering evaluation is relative; metrics guide comparison rather than provide an absolute pass/fail.

---

# Anomaly Detection Metrics

Anomaly detection capabilities flag outliers.

| Metric | Description |
| --- | --- |
| precision_at_k | Precision among top-k scored anomalies |
| recall_at_k | Recall among top-k scored anomalies |
| average_precision | Area under the precision-recall curve |
| roc_auc | Area under the ROC curve (if labels exist) |
| false_positive_rate | At a chosen threshold |

---

# Performance Reports

Each evaluation produces a report stored as an experiment artifact.

## Report Contents

| Section | Description |
| --- | --- |
| Summary | Primary and secondary metrics at a glance |
| Configuration | Evaluation split, feature set version, model version |
| Metric tables | All computed metrics |
| Confusion matrix | For classification |
| Residual plots | For regression |
| Per-class breakdown | For classification |
| Latency profile | Inference latency distribution |
| Comparison to active | Side-by-side with the currently active model |

## Report Storage

The report is:

* Linked to the experiment
* Stored as an artifact in object storage
* Surfaced in the UI for review
* Retained for the lifetime of the model version

---

# Acceptance Criteria

Acceptance criteria gate promotion from evaluated to published.

## Criterion Types

| Criterion | Description |
| --- | --- |
| Minimum threshold | Primary metric must meet or exceed a value |
| Beat current | Must outperform the currently active published version |
| Latency budget | Inference latency must stay within bounds |
| Fairness | Bias metrics must stay within bounds |
| No regressions | No secondary metric may regress beyond a tolerance |

## Example Criteria

```text
Capability: Predictive Maintenance (binary classification)

primary_metric:        f1_score
minimum_threshold:     0.80
beat_current:          true
latency_budget_p95:    100ms
fairness_max_gap:      0.05
```

## Gating Behavior

```text
Evaluation Result
    │
    ▼
Acceptance Check
    │
    ├── All criteria met ──► Eligible for Publish
    │
    └── Any criterion failed ──► Remains Evaluated
```

A model that fails any criterion is not eligible for promotion, even if it improves on the primary metric. This prevents trading quality on one axis for regression on another.

## Criterion Ownership

Acceptance criteria are defined at the capability level by the capability owner. They are versioned with the capability so that historical evaluations remain interpretable.

---

# Evaluation in the Platform

## Responsibilities

* Run evaluation on the held-out split
* Compute metrics appropriate to the capability type
* Generate and store evaluation reports
* Check acceptance criteria
* Surface results for review and comparison

## Interactions

```text
Training Engine
    │
    ▼ candidate model
Evaluation
    │
    ├──► Experiment Tracking (store metrics and report)
    ├──► Model Registry (mark eligible for publish)
    └──► AI Capability Service (update lifecycle)
```

---

# Best Practices

## Evaluate on Held-Out Data

Never evaluate on training data. Metrics on training data are not predictive of production behavior.

## Choose a Primary Metric Aligned with Business Value

The primary metric should reflect the business outcome, not just technical performance. Accuracy is rarely the right primary metric for imbalanced problems.

## Always Compare Against the Active Model

A new model should beat the currently active version, not just an absolute threshold. This prevents gradual regressions over time.

## Set Fairness Criteria Where Relevant

For capabilities that affect people, include fairness criteria. Drift in fairness is as important as drift in accuracy.

## Include Latency in Evaluation

A more accurate model that is too slow to serve is not deployable. Evaluate latency alongside quality.

## Keep Reports for Every Version

Never discard evaluation reports. They are the evidence behind every promotion decision.

## Tune Thresholds Deliberately

For probabilistic classifiers, tune the decision threshold as part of evaluation and record it. Serving with a default threshold wastes model quality.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Model | 07-ai-model.md |
| Training Engine | 10-training-engine.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Model Registry | 13-model-registry.md |
| Monitoring | 16-monitoring.md |