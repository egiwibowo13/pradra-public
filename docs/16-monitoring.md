# 16-monitoring.md

# Monitoring

## Purpose

This document describes how AI models are monitored after deployment in Pradra Studio.

Monitoring closes the AI lifecycle loop. It turns a deployed model into an observed system whose health, quality, and drift are continuously tracked.

This document covers performance, latency, accuracy, data drift, model drift, and alerting.

---

# Monitoring Definition

Monitoring is the continuous observation of deployed AI models and their prediction behavior.

Monitoring is:

* **Continuous** — runs as long as a deployment is active
* **Multi-dimensional** — tracks operational, quality, and drift signals
* **Actionable** — feeds alerts and retraining triggers
* **Historical** — retains metrics for trend analysis and audit
* **Scoped** — organized per capability and deployment

```text
Deployment
    │
    ▼
Prediction Service ──► Prediction History
    │
    ▼
Monitoring Service
    │
    ├── Operational Metrics
    ├── Quality Metrics
    ├── Drift Detection
    │
    ▼
Alerts / Retraining Triggers
```

---

# Monitoring Layers

| Layer | What It Tracks | Source |
| --- | --- | --- |
| Operational | Serving health and throughput | Prediction Service |
| Quality | Prediction accuracy over time | Labeled feedback |
| Data Drift | Change in input distribution | Prediction history vs training |
| Model Drift | Change in prediction distribution | Prediction history over time |

Each layer is independent and can alert separately.

---

# Performance

Performance monitoring tracks the operational health of the serving system.

## Operational Metrics

| Metric | Description |
| --- | --- |
| request_rate | Requests per second |
| error_rate | Fraction of failed requests |
| success_rate | Fraction of successful requests |
| throughput | Predictions per second |
| queue_depth | Pending request backlog |
| replica_count | Current number of replicas |

## Use

* Detect outages and capacity issues
* Drive autoscaling decisions
* Surface platform health in dashboards

## Performance Dashboard

```text
Requests/s
   ▲
   │      ╱╲
   │     ╱  ╲
   │____╱    ╲_______
   │
   └─────────────────── time
```

Sudden drops in request rate often indicate upstream application issues rather than model problems.

---

# Latency

Latency monitoring tracks how long predictions take to serve.

## Latency Metrics

| Metric | Description |
| --- | --- |
| latency_p50 | Median latency |
| latency_p95 | 95th percentile latency |
| latency_p99 | 99th percentile latency |
| latency_max | Worst observed latency |
| timeout_count | Requests that exceeded the timeout |

## Latency Budget

Each capability has a latency budget defined at evaluation time. Monitoring compares observed latency against the budget.

| Status | Condition |
| --- | --- |
| Healthy | p95 ≤ budget |
| Degraded | p95 > budget but ≤ 2× budget |
| Critical | p95 > 2× budget |

## Latency Drivers

| Driver | Description |
| --- | --- |
| Model size | Larger models infer more slowly |
| Feature preparation | Encoding and scaling at serving |
| Replica saturation | Too few replicas for the load |
| Cold starts | Replicas scaling from zero |

---

# Accuracy

Accuracy monitoring tracks whether the model's predictions remain correct over time.

## Accuracy Tracking

Accuracy requires labeled feedback — actual outcomes paired with past predictions.

```text
Past Prediction
    │
    ▼
Later Outcome (label)
    │
    ▼
Pair (prediction, actual)
    │
    ▼
Accuracy Metric
```

## Accuracy Metrics

The same metrics used in evaluation are recomputed over rolling windows of labeled feedback.

| Metric | Description |
| --- | --- |
| rolling_accuracy | Accuracy over the last N predictions |
| rolling_precision | Precision over the window |
| rolling_recall | Recall over the window |
| rolling_f1 | F1 over the window |
| rolling_rmse | RMSE over the window (regression) |

## Feedback Sources

| Source | Description |
| --- | --- |
| Application feedback | The consumer reports the actual outcome |
| Scheduled labeling | A periodic job labels recent predictions |
| Manual review | A human reviewer labels samples |

Without feedback, accuracy cannot be measured. Capabilities that cannot obtain feedback rely on drift as a proxy signal.

## Accuracy Baseline

The evaluation result is the baseline. Monitoring compares rolling accuracy against this baseline to detect regressions.

---

# Data Drift

Data drift is a change in the distribution of inputs the model sees at serving time compared to what it was trained on.

## Why Data Drift Matters

A model does not change, but the world does. If serving inputs shift away from the training distribution, predictions become less reliable even if the model itself is unchanged.

## Drift Detection

```text
Training Distribution
    │
    ▼
Serving Distribution (recent window)
    │
    ▼
Statistical Comparison
    │
    ▼
Drift Score
```

## Drift Metrics

| Metric | Description |
| --- | --- |
| feature_drift_score | Per-feature drift score |
| dataset_drift_score | Aggregate drift across features |
| drift_severity | low, medium, high |

## Drift Detection Methods

| Method | Applicable To |
| --- | --- |
| Population Stability Index (PSI) | Numeric and categorical |
| Kolmogorov-Smirnov test | Numeric distributions |
| Chi-square test | Categorical distributions |
| Earth Mover's Distance | Numeric distributions |

## Drift Triggers

* New category appears at serving not seen in training
* Numeric feature mean shifts beyond a threshold
* Share of missing values changes substantially
* Drift score crosses a configured threshold

---

# Model Drift

Model drift is a change in the distribution of predictions the model produces over time.

## Why Model Drift Matters

Even without input drift, prediction patterns can shift. A rising share of high-risk predictions may indicate the model is being exposed to a different population, or that its calibration is degrading.

## Prediction Drift Metrics

| Metric | Description |
| --- | --- |
| prediction_distribution_drift | Drift in output distribution over time |
| positive_rate | Share of positive predictions (classification) |
| mean_prediction | Mean of predictions (regression) |
| calibration_drift | Change in probability reliability |

## Concept Drift

Concept drift is a change in the relationship between inputs and the target. It is the hardest drift to detect because neither inputs nor predictions may shift, yet the correct answer changes.

Concept drift is detected indirectly through:

* Falling accuracy when feedback is available
* Rising drift without an obvious input cause
* Business KPI regression reported by consumers

---

# Alerting

Alerting turns monitoring signals into notifications and actions.

## Alert Types

| Alert | Trigger |
| --- | --- |
| Latency alert | Latency budget violated |
| Error rate alert | Error rate above threshold |
| Accuracy alert | Rolling accuracy below baseline |
| Data drift alert | Drift score above threshold |
| Model drift alert | Prediction distribution shifted |
| Throughput alert | Request rate anomaly |

## Alert Severity

| Severity | Response |
| --- | --- |
| Info | Logged, no notification |
| Warning | Notified to capability owner |
| Critical | Paged and may trigger automated rollback |

## Alert Targets

| Target | Use |
| --- | --- |
| Owner email | Warning-level notifications |
| Chat channel | Team-level visibility |
| On-call pager | Critical incidents |
| Retraining Service | Automated retraining trigger |
| Deployment Service | Automated rollback trigger |

## Alert Rules

An alert rule defines the condition, severity, and target.

```text
Capability: Predictive Maintenance (production)

Rule:        data_drift_high
Condition:   dataset_drift_score > 0.2
Severity:    warning
Target:      owner + chat channel

Rule:        accuracy_critical
Condition:   rolling_f1 < 0.70
Severity:    critical
Target:      on-call + auto-rollback candidate
```

## Alert Lifecycle

```text
Raised → Acknowledged → Resolved
```

Alerts are retained for audit so that past incidents can be reconstructed.

---

# Monitoring in the Platform

## Responsibilities

* Collect operational and quality metrics
* Detect data and model drift
* Evaluate alert rules
* Route alerts to the right targets
* Feed signals into the Retraining Service
* Retain metrics and alerts for audit

## Interactions

```text
Prediction Service
    │
    ▼
Monitoring Service
    │
    ├──► Retraining Service (trigger on drift / accuracy drop)
    ├──► Deployment Service (rollback on critical regression)
    ├──► AI Solution Service (aggregate solution health)
    └──► Administration Service (audit alerts)
```

---

# Best Practices

## Monitor from Day One

Attach monitoring the moment a deployment is active. Unmonitored models drift silently and erode business value.

## Define a Latency Budget

Each capability should have a latency budget. Without one, latency regressions go unnoticed until users complain.

## Collect Feedback Where Possible

Accuracy monitoring needs labeled outcomes. Design capabilities so that consumers can report actual outcomes.

## Treat Drift as a Signal, Not a Verdict

Drift does not always mean a model is broken. Investigate before rolling back; drift may reflect a legitimate change in the business.

## Page on Critical, Notify on Warning

Reserve critical alerts for situations that need immediate action. Over-paging causes alert fatigue and ignored warnings.

## Automate Safe Responses

For well-understood regressions, automate rollback or retraining. Manual response is too slow for production-facing models.

## Retain Metrics and Alerts

Historical metrics and alerts are the evidence behind post-incident reviews and audit. Never discard them prematurely.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Model Deployment | 14-model-deployment.md |
| Prediction Service | 15-prediction-service.md |
| Retraining | 17-retraining.md |
| Model Evaluation | 12-model-evaluation.md |
| Security | 25-security.md |