# 13-model-registry.md

# Model Registry

## Purpose

This document describes how production-ready AI models are managed in Pradra Studio.

The Model Registry is the system of record for model versions that have been approved for deployment. It governs promotion, release management, rollback, and metadata.

This document covers the model version, the registry, release management, rollback, and metadata.

---

# Model Registry Definition

The Model Registry is the authoritative store for models that are ready for deployment.

It is:

* **Authoritative** — the single source of truth for what is deployed
* **Gated** — only models that pass acceptance criteria enter the registry
* **Versioned** — every published version is immutable and retained
* **Promotable** — supports staged promotion across environments
* **Reversible** — supports rollback to prior versions

```text
Candidate Model
    │
    ▼ passes acceptance
Model Registry
    │
    ├── staging
    │     │
    │     ▼ approved
    ├── production (active)
    │
    └── archived
```

The registry is distinct from the AI Model Service: the AI Model Service tracks all model versions, while the Registry tracks only those that have been promoted toward production.

---

# Model Version

A model version is a specific, immutable trained artifact that has been registered.

## Version Identity

| Field | Description |
| --- | --- |
| model_id | Identifier of the model family |
| version | Version number within the family |
| capability_id | Capability the model backs |
| experiment_id | Experiment that produced it |
| algorithm | Algorithm used |
| status | staging, production, archived |
| stage_updated_at | When the status last changed |

## Version Stage

A registered model version moves through stages.

```text
Registered → Staging → Production → Archived
```

| Stage | Meaning |
| --- | --- |
| Registered | Entered the registry after passing acceptance |
| Staging | Deployed to a staging environment for validation |
| Production | Approved for production deployment |
| Archived | No longer active; retained for rollback and audit |

Only one version per capability is in Production as the active version at a time.

## Version Contents

A registered version bundles everything needed to deploy and reason about the model.

| Component | Description |
| --- | --- |
| model_binary | The serialized model |
| preprocessors | Encoders and scalers |
| feature_set_version | Features the model expects |
| input_contract | Input schema |
| output_contract | Output schema |
| evaluation_report | Metrics and acceptance result |
| lineage | Dataset, feature set, experiment references |

---

# Registry

The Registry organizes model families and their versions.

## Registry Structure

```text
Registry
    │
    ├── Model Family: Predictive Maintenance
    │       ├── v1 (archived)
    │       ├── v2 (archived)
    │       ├── v3 (production, active)
    │       └── v4 (staging)
    │
    ├── Model Family: Remaining Useful Life
    │       ├── v1 (production, active)
    │       └── v2 (registered)
    │
    └── Model Family: Churn Prediction
            └── v1 (production, active)
```

## Registry Operations

| Operation | Description |
| --- | --- |
| Register | Add a candidate version that passed acceptance |
| List | List families and versions |
| Get | Retrieve a version and its metadata |
| Search | Find versions by capability, status, or tag |
| Archive | Mark a version as no longer relevant |

## Access Control

Registry operations are governed by RBAC:

* Contributors can register and view versions
* Approvers can promote versions across stages
* Administrators can archive and purge versions

---

# Release Management

Release management governs how a version moves from registered to production.

## Promotion Flow

```text
Registered
    │
    ▼ deploy to staging
Staging
    │
    ▼ validation in staging
Staging Validated
    │
    ▼ approved by owner
Production
    │
    ▼ supersedes previous active
Previous Active → Archived (retained for rollback)
```

## Promotion Stages

| Transition | Trigger |
| --- | --- |
| Registered → Staging | Deployed to staging environment |
| Staging → Production | Validated and approved by capability owner |
| Production → Archived | Superseded by a newer production version |

## Approval

Promotion to production requires explicit approval by the capability owner. Automated pipelines may prepare a version for promotion, but the final approval is a recorded human decision.

## Release Record

Each promotion is recorded as a release event.

| Field | Description |
| --- | --- |
| release_id | Unique identifier |
| model_version | Version being promoted |
| from_stage | Previous stage |
| to_stage | New stage |
| approved_by | User who approved |
| approved_at | Approval timestamp |
| reason | Optional reason or change notes |

Release records form the audit trail of every production change.

## Environments

A version can be deployed to multiple environments independently.

| Environment | Purpose |
| --- | --- |
| dev | Internal experimentation |
| staging | Pre-production validation |
| production | Live traffic |

A version typically moves dev → staging → production. The registry tracks which version is active in each environment per capability.

---

# Rollback

Rollback reverts the active production version to a previously published version.

## Rollback Flow

```text
Current Active: v3
    │
    ▼ rollback triggered
Previous Active: v2
    │
    ▼
v3 → Archived
v2 → Production (active)
```

## Rollback Triggers

| Trigger | Description |
| --- | --- |
| Performance regression | Monitoring detects degraded accuracy |
| Drift beyond tolerance | Model quality collapses on live data |
| Incident | Production issue linked to the model |
| Manual decision | Owner initiates rollback |

## Rollback Properties

* Rollback is a metadata change, not a retraining
* The model binary of the target version already exists in the registry
* The deployment is updated to serve the target version
* The rolled-back version is archived but retained

## Rollback Safety

* Only versions that were previously in Production can be rollback targets
* Rollback is reversible; the archived version can be re-promoted
* Every rollback is recorded as a release event with a reason

---

# Metadata

The registry stores rich metadata for every version.

## Model Metadata

| Field | Description |
| --- | --- |
| name | Model family name |
| description | What the model predicts |
| capability_id | Linked capability |
| owner | Accountable user |
| tags | Free-form labels |
| algorithm | Algorithm used |
| capability_type | Classification, regression, etc. |

## Lineage Metadata

| Field | Description |
| --- | --- |
| experiment_id | Experiment that produced the version |
| dataset_version | Training data |
| feature_set_version | Features used |
| training_config | Full training configuration |
| created_at | Training timestamp |
| created_by | User or system that trained |

## Performance Metadata

| Field | Description |
| --- | --- |
| primary_metric | Name and value |
| secondary_metrics | All evaluation metrics |
| acceptance_result | Pass/fail and criteria |
| evaluation_report_uri | Link to the full report |

## Deployment Metadata

| Field | Description |
| --- | --- |
| active_version | Currently serving version per environment |
| deployment_id | Linked deployment |
| endpoint_url | Inference endpoint |
| serving_since | When the version went live |

---

# Model Registry in the Platform

## Responsibilities

* Store published model versions immutably
* Manage promotion across stages and environments
* Enforce acceptance criteria before registration
* Support rollback to prior versions
* Maintain release history and metadata
* Provide the source of truth for the Deployment Service

## Interactions

```text
Experiment Tracking
    │
    ▼ candidate passes acceptance
Model Registry
    │
    ├──► Deployment Service (deploy to environments)
    ├──► AI Capability Service (bind active version)
    ├──► Monitoring Service (track active version)
    └──► Administration Service (audit release events)
```

---

# Best Practices

## Register Only What Passed Acceptance

Never register a model that failed acceptance criteria. The registry must represent deployable, vetted models.

## Keep One Active Production Version

A capability must have one active production version. Multiple active versions split traffic and make monitoring ambiguous.

## Require Explicit Approval for Production

Automated pipelines can prepare a release, but production promotion should be an explicit, recorded human decision.

## Retain Archived Versions

Never delete archived versions immediately. They are the basis for rollback and audit.

## Record Every Promotion

Every stage transition is a release event with an approver and a reason. Without this, production changes become untraceable.

## Rollback Fast, Investigate After

When a regression is detected, roll back first and investigate second. Prolonged degradation is more costly than a temporary revert.

## Tag Releases

Tag production releases with semantic labels (e.g. `release-2026-07`). This makes communication with consumers clearer than version numbers alone.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Model | 07-ai-model.md |
| Experiment Tracking | 11-experiment-tracking.md |
| Model Evaluation | 12-model-evaluation.md |
| Model Deployment | 14-model-deployment.md |
| Monitoring | 16-monitoring.md |