# 17-retraining.md

# Retraining

## Purpose

This document describes how continuous model improvement is managed in Pradra Studio.

Retraining closes the AI lifecycle loop. It turns monitoring signals and business events into new training runs that keep models accurate as the world changes.

This document covers retraining strategy, scheduling, trigger rules, dataset update, and automatic retraining.

---

# Retraining Definition

Retraining is the process of producing a new model version for an existing capability using updated data, configuration, or both.

Retraining is:

* **Capability-scoped** — retrains a specific capability, not the platform
* **Versioned** — always produces a new model version, never overwrites
* **Gated** — the new version must pass evaluation before it can replace the active one
* **Observable** — every retraining run is recorded as an experiment
* **Automatable** — can be triggered manually, on a schedule, or by monitoring signals

```text
Trigger
    │
    ▼
Retraining Service
    │
    ▼
Training Engine
    │
    ▼
Candidate Model
    │
    ▼
Evaluation
    │
    ▼ passes acceptance
Promotion (active version replaced)
```

Retraining reuses the same Training Engine, Experiment Tracking, and Model Registry as initial training. There is no separate retraining pipeline—only additional triggers and orchestration.

---

# Retraining Strategy

A retraining strategy defines how a capability keeps itself up to date.

## Strategy Types

| Strategy | Description |
| --- | --- |
| Manual | Retraining is triggered by a human decision |
| Scheduled | Retraining runs on a fixed schedule |
| Event-driven | Retraining is triggered by monitoring signals or data events |
| Hybrid | A combination of the above |

## Strategy Selection

| Situation | Recommended Strategy |
| --- | --- |
| Stable environment, rare change | Manual |
| Predictable seasonality | Scheduled |
| Volatile data, drift common | Event-driven |
| Mixed stable and volatile capabilities | Hybrid |

## Strategy Definition

A strategy is attached to a capability and versioned with it.

| Field | Description |
| --- | --- |
| strategy_type | manual, scheduled, event-driven, hybrid |
| enabled | Whether automatic retraining is active |
| min_interval | Minimum time between retraining runs |
| max_versions | Maximum retained versions per capability |

`min_interval` prevents runaway retraining when signals are noisy.

---

# Scheduling

Scheduled retraining runs on a fixed cadence.

## Schedule Types

| Schedule | Example |
| --- | --- |
| Fixed interval | Every 7 days |
| Calendar | First Monday of each month |
| Cron | Custom cron expression |

## Schedule Definition

| Field | Description |
| --- | --- |
| schedule_type | interval, calendar, cron |
| expression | Interval, calendar rule, or cron expression |
| timezone | Schedule timezone |
| next_run_at | Next planned run |

## Schedule Behavior

* The schedule triggers a retraining run at the configured time
* The run uses the latest active dataset and feature set versions
* `min_interval` overrides the schedule if a recent run is still within the cooldown
* Schedule misses are recorded but not automatically made up

```text
Schedule
   │
   ▼ every 7 days
Retraining Run
   │
   ▼
New Candidate Model
   │
   ▼ evaluated
Promoted or Discarded
```

---

# Trigger Rules

Trigger rules define the events that initiate an event-driven retraining run.

## Rule Sources

| Source | Signal |
| --- | --- |
| Monitoring | Drift score, accuracy drop, latency regression |
| Dataset | New dataset version committed |
| Feature Set | New feature set version committed |
| Business | External event or KPI regression reported by consumer |
| Manual | User-initiated retraining |

## Rule Definition

| Field | Description |
| --- | --- |
| rule_id | Unique identifier |
| capability_id | Capability the rule applies to |
| source | Type of signal that triggers the rule |
| condition | Boolean expression over signals |
| cooldown | Minimum time between triggers from this rule |
| severity | How the resulting run is prioritized |

## Example Rules

```text
Capability: Predictive Maintenance (production)

Rule:        drift_retrain
Source:      monitoring
Condition:   dataset_drift_score > 0.25
Cooldown:    24h
Severity:    high

Rule:        accuracy_retrain
Source:      monitoring
Condition:   rolling_f1 < 0.75
Cooldown:    12h
Severity:    critical

Rule:        data_refresh_retrain
Source:      dataset
Condition:   new dataset version committed
Cooldown:    6h
Severity:    medium
```

## Rule Evaluation

Rules are evaluated continuously by the Retraining Service. When a rule fires:

1. The rule checks its cooldown
2. The Retraining Service submits a training job
3. The job uses the latest dataset and feature set versions
4. The resulting candidate is evaluated against acceptance criteria

---

# Dataset Update

Retraining is meaningful only when the data reflects the current world.

## Incorporating New Data

```text
New Data
    │
    ▼
Dataset Service (new version)
    │
    ▼
Feature Engineering (new feature set version)
    │
    ▼
Retraining (uses new versions)
```

## Data Refresh Strategies

| Strategy | Description |
| --- | --- |
| Append | Add new rows to the existing dataset |
| Windowed | Keep only the last N months of data |
| Snapshot | Replace the dataset with a fresh extract |
| Labeled feedback | Add actual outcomes paired with past predictions |

## Labeled Feedback

The most valuable retraining data is feedback — actual outcomes paired with past predictions from the Prediction History.

```text
Prediction History
    │
    ▼
Pairs (input, actual outcome)
    │
    ▼
New Dataset Version
    │
    ▼
Retraining
```

Capabilities that obtain feedback improve faster than those that rely only on raw data refreshes.

## Version Alignment

Retraining always pins specific dataset and feature set versions. The new model version records these versions in its lineage so that the training context is fully traceable.

---

# Automatic Retraining

Automatic retraining is the end-to-end orchestration from trigger to promoted model without human intervention.

## Automatic Flow

```text
Trigger fires
    │
    ▼
Resolve latest dataset + feature set versions
    │
    ▼
Submit training job
    │
    ▼
Candidate model produced
    │
    ▼
Evaluation runs
    │
    ▼
Acceptance check
    │
    ├── Pass ──► Auto-promote (new active version)
    │
    └── Fail ──► Discard + Notify owner
```

## Safety Controls

Automatic retraining is powerful but risky. The following controls keep it safe.

| Control | Description |
| --- | --- |
| min_interval | Prevents runaway retraining |
| Acceptance criteria | A failing candidate is never promoted |
| Compare to active | Candidate must beat the current active version |
| Max automatic promotions | Caps how many auto-promotions occur per period |
| Rollback on regression | Monitoring can auto-rollback a bad promotion |
| Owner approval gate | Optional: require owner approval before promotion |

## Approval Modes

| Mode | Behavior |
| --- | --- |
| Fully automatic | Pass acceptance → promote automatically |
| Approval required | Pass acceptance → notify owner → owner promotes |
| Notify only | Pass acceptance → notify owner → owner decides whether to retrain |

The mode is part of the retraining strategy and can be changed per capability.

## Failure Handling

When an automatic retraining run fails or its candidate fails acceptance:

* The active version is unchanged
* The owner is notified
* The failed run is recorded as an experiment for analysis
* Repeated failures raise an alert

---

# Retraining in the Platform

## Responsibilities

* Evaluate trigger rules and schedules
* Orchestrate the retraining pipeline end-to-end
* Coordinate with the Training Engine and Model Registry
* Apply safety controls
* Notify owners of outcomes
* Record every run for audit

## Interactions

```text
Monitoring Service ─┐
Schedule ───────────┤
Dataset Service ────┤
Manual trigger ─────┘
                    │
                    ▼
            Retraining Service
                    │
                    ├──► Training Engine (run job)
                    ├──► Experiment Tracking (record run)
                    ├──► Model Registry (register candidate, promote)
                    ├──► Deployment Service (deploy new active version)
                    └──► Monitoring Service (baseline new version)
```

---

# Best Practices

## Start Manual, Automate Gradually

Begin with manual retraining to learn the capability's behavior. Switch to scheduled, then event-driven, only once patterns are understood.

## Always Gate with Acceptance Criteria

Never auto-promote a model that has not passed acceptance. Automatic retraining without gating causes regressions.

## Compare Against the Active Version

A retrained model should beat the currently active version, not just an absolute threshold. This prevents gradual erosion of quality.

## Use Cooldowns

Noisy signals can fire rules repeatedly. Cooldowns prevent wasteful retraining runs and compute spend.

## Prefer Feedback Over Raw Refresh

Labeled feedback produces better retraining than raw data refresh. Design capabilities to collect outcomes from consumers.

## Retain Failed Runs

Failed retraining runs are evidence. They show what did not work and prevent repeating mistakes.

## Notify on Every Automatic Action

Every automatic promotion or rollback should notify the owner. Silent automation erodes trust and hides regressions.

## Monitor the Monitor

If monitoring itself is broken, retraining triggers fire on bad data. Health-check the monitoring pipeline as carefully as the models.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Model | 07-ai-model.md |
| Training Engine | 10-training-engine.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Model Evaluation | 12-model-evaluation.md |
| Model Registry | 13-model-registry.md |
| Model Deployment | 14-model-deployment.md |
| Monitoring | 16-monitoring.md |