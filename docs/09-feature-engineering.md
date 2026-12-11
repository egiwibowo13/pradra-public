# 09-feature-engineering.md

# Feature Engineering

## Purpose

This document describes how features are selected and transformed before training in Pradra Studio.

Feature engineering turns raw datasets into model-ready feature sets. It is the bridge between data and learning.

This document covers feature selection, feature mapping, target variable definition, encoding, scaling, and feature validation.

---

# Feature Set Definition

A Feature Set is a versioned, derived set of features used as input for training an AI Model.

A feature set is:

* **Derived** — produced from a dataset version through transformations
* **Versioned** — every definition change produces a new version
* **Reusable** — can be shared across multiple models
* **Consistent** — the same definition is used for training and serving

```text
Dataset Version
    │
    ▼
Feature Engineering
    │
    ▼
Feature Set Version
    │
    ▼
Used by Experiments and Models
```

---

# Feature Selection

Feature selection decides which columns from the dataset become inputs to the model.

## Selection Methods

| Method | Description |
| --- | --- |
| Manual | User explicitly picks columns |
| Statistical | Filter based on correlation, variance, or mutual information |
| Model-based | Use a model's feature importance to select |
| Embedded | Algorithm performs selection during training |

## Selection Concerns

| Concern | Guideline |
| --- | --- |
| Relevance | Prefer features with predictive signal |
| Redundancy | Drop highly correlated features |
| Leakage | Exclude features that reveal the target (e.g. post-event data) |
| Cost | Prefer features available at inference time |
| Cardinality | Be cautious with very high cardinality categoricals |

## Excluded Features

Features can be explicitly excluded from a feature set. Exclusions are recorded so the reason is preserved (e.g. "leakage", "not available at serving").

---

# Feature Mapping

Feature mapping defines how each selected column is treated before encoding and scaling.

## Mapping Definition

| Field | Description |
| --- | --- |
| source_column | Column in the dataset |
| feature_name | Name exposed to the model |
| data_role | numerical, categorical, datetime, boolean, text |
| transform | Optional pre-encoding transform (e.g. extract hour from datetime) |
| nullable | Whether nulls are allowed |

## Derived Features

A feature can be derived from one or more source columns rather than mapped directly.

| Derived Feature | Source | Transform |
| --- | --- | --- |
| asset_age_months | install_date | months_since(now, install_date) |
| temp_delta | temp_in, temp_out | temp_in - temp_out |
| is_business_hours | timestamp | hour between 09 and 17 on weekdays |

Derived features are defined as expressions over source columns and are computed identically at training and serving time.

---

# Target Variable

The target variable is what a supervised model learns to predict. It is part of the feature set definition but flagged separately.

## Target Definition

| Field | Description |
| --- | --- |
| target_name | Name of the target |
| source_column | Column used as the target |
| task_type | classification or regression |
| classes | For classification, the list of labels |
| positive_class | For binary classification, the positive label |
| weights | Optional class weights for imbalanced targets |

## Target Concerns

| Concern | Guideline |
| --- | --- |
| Leakage | The target must not appear among the input features |
| Missing targets | Rows with missing targets are excluded from training |
| Imbalance | Use class weights or sampling strategies for rare classes |
| Splits | The target is never used for feature transforms |

Unsupervised capabilities (clustering, anomaly detection) do not define a target.

---

# Encoding

Encoding converts categorical and non-numeric columns into a numeric representation suitable for algorithms.

## Encoding Strategies

| Strategy | Applicable To | Description |
| --- | --- | --- |
| One-Hot Encoding | Low cardinality categorical | One binary column per category |
| Label Encoding | Ordinal categorical | Integer per ordered category |
| Target Encoding | High cardinality categorical | Encoded by mean target per category |
| Frequency Encoding | High cardinality categorical | Encoded by category frequency |
| Hash Encoding | Very high cardinality | Hash into fixed number of buckets |
| Embedding | Categorical with deep models | Learned dense vector |

## Encoding Rules

* Encoding is fit on the training split only, then applied to validation and serving
* Unknown categories at serving time are mapped to an explicit "unknown" bucket
* Encoding configuration is part of the feature set version and stored for reproduction

---

# Scaling

Scaling normalizes numeric features so algorithms behave stably.

## Scaling Strategies

| Strategy | Formula | When to Use |
| --- | --- | --- |
| Standard | (x - mean) / std | Linear models, neural networks |
| Min-Max | (x - min) / (max - min) | Bounded features |
| Robust | (x - median) / IQR | Data with outliers |
| None | — | Tree-based models (typically invariant) |

## Scaling Rules

* Scaling is fit on the training split only
* The fitted parameters (mean, std, min, max, median, IQR) are stored in the feature set version
* The same parameters are applied at serving time

---

# Feature Validation

Feature validation ensures a feature set is safe and consistent before it can be used for training.

## Validation Checks

| Check | Description |
| --- | --- |
| Target leakage | Target column not present among inputs |
| Null handling | Nullable features have a fill strategy |
| Schema match | All mapped source columns exist in the dataset |
| Encoding feasibility | Categorical features have a chosen encoding |
| Scaling feasibility | Numeric features have a chosen scaler where required |
| Serving availability | All features can be computed at inference time |

## Validation Result

```text
Feature Set Definition
    │
    ▼
Validation
    │
    ├── Passed ──► Commit Version
    │
    └── Failed ──► Rejected + Report
```

A feature set that fails validation is not versioned, so it cannot be referenced by experiments.

---

# Feature Set Versioning

Every change to the feature set definition produces a new version.

## Version Identity

| Field | Description |
| --- | --- |
| feature_set_id | Identifier of the feature set family |
| version | Version number |
| dataset_version | Source dataset version |
| features | List of feature mappings |
| target | Target definition (if supervised) |
| encoders | Fitted encoder parameters |
| scalers | Fitted scaler parameters |
| created_at | Commit timestamp |

## Immutability

A committed feature set version cannot be modified. This guarantees that a model can always be retrained on the exact same feature definition.

## Training-Serving Consistency

The same feature set version is used for both training and serving.

```text
Feature Set v3
    │
    ├──► Training Engine (training split)
    │
    └──► Prediction Service (inference requests)
```

Any divergence between training and serving features causes training-serving skew, a common source of production degradation.

---

# Feature Engineering in the Platform

The Feature Engineering Service is responsible for producing feature sets.

## Responsibilities

* Define and validate feature mappings
* Fit encoders and scalers
* Compute derived features
* Produce versioned feature sets
* Provide consistent features for training and serving

## Interactions

```text
Feature Engineering Service
    │
    ├──► Dataset Service (read dataset versions)
    ├──► Training Engine (provide feature set)
    ├──► Prediction Service (provide serving features)
    └──► Experiment Tracking (record feature set version)
```

---

# Best Practices

## Avoid Leakage

Always check that the target does not leak into features. Leakage produces great training metrics and broken production models.

## Use One Definition for Training and Serving

Never compute serving features differently from training features. Use the same feature set version in both.

## Version Every Change

Any change to features, encoders, or scalers is a new version. Editing in place destroys reproducibility.

## Prefer Simple Features First

Start with simple, well-understood features. Add complexity only when it improves measurable performance.

## Document Exclusions

When a feature is excluded, record why. Future maintainers need to know whether exclusion was deliberate.

## Handle Unknowns Explicitly

Plan for categories and values not seen in training. Map them to an explicit unknown bucket rather than letting them fail silently.

## Validate Before Training

Never train on a feature set that has not passed validation. Validation is the last safeguard before compute is spent.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Dataset Management | 08-dataset-management.md |
| AI Model | 07-ai-model.md |
| Training Engine | 10-training-engine.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Monitoring | 16-monitoring.md |