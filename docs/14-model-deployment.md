# 14-model-deployment.md

# Model Deployment

## Purpose

This document describes how AI models are deployed into production in Pradra Studio.

Deployment is the step that turns a published model version into a live inference service that applications can consume.

This document covers the deployment process, deployment environments, API generation, scaling, and rollback.

---

# Deployment Definition

A Deployment is a running instance of a published model version exposed as an inference service.

A deployment is:

* **Bound** — tied to a specific model version and capability
* **Environment-scoped** — lives in one environment (dev, staging, production)
* **Addressable** — exposes a stable endpoint URL
* **Scalable** — adjusts replicas based on traffic
* **Reversible** — can be rolled back to a prior version

```text
Published Model Version
    │
    ▼
Deployment Service
    │
    ▼
Running Inference Service (endpoint)
```

The Deployment Service consumes versions from the Model Registry and never serves unregistered models.

---

# Deployment Process

The deployment process moves a published model version into a running inference service.

```text
Select Model Version
    │
    ▼
Choose Environment
    │
    ▼
Configure Deployment (replicas, resources, autoscaling)
    │
    ▼
Provision Inference Runtime
    │
    ▼
Load Model Binary and Preprocessors
    │
    ▼
Health Check
    │
    ▼
Endpoint Available
    │
    ▼
Traffic Routed
```

## Deployment Steps

1. **Select** — choose a published model version from the registry.
2. **Scope** — choose the target environment.
3. **Configure** — set replicas, resources, and autoscaling policy.
4. **Provision** — allocate inference runtime instances.
5. **Load** — load the model binary, encoders, and scalers.
6. **Verify** — run health checks and a smoke prediction.
7. **Expose** — register the endpoint URL.
8. **Route** — route traffic to the new deployment.

If any step fails, the deployment is rolled back to its previous state and the failure is recorded.

## Deployment Status

```text
Created → Starting → Running → Updating → Stopped → Deleted
```

| Status | Description |
| --- | --- |
| Created | Deployment request accepted |
| Starting | Runtime provisioning and model loading |
| Running | Serving predictions |
| Updating | Switching to a new model version |
| Stopped | Manually halted but retained |
| Deleted | Removed and resources released |

---

# Deployment Environments

Deployments are isolated by environment to support safe promotion.

| Environment | Purpose |
| --- | --- |
| dev | Internal experimentation and debugging |
| staging | Pre-production validation against realistic data |
| production | Live traffic from enterprise applications |

## Environment Isolation

* Each environment has independent resources and endpoints
* A model version must pass staging validation before being promoted to production
* Environments can have different scaling and resource policies

## Promotion Across Environments

```text
dev ──► staging ──► production
```

A version is typically deployed to dev first, then staging, then production. The Model Registry tracks which version is active in each environment per capability.

## Endpoint Stability

Each capability has one stable endpoint per environment. Switching the active model version updates which version the endpoint serves, but the endpoint URL does not change.

```text
Capability: Predictive Maintenance (production)
Endpoint:   /api/v1/predictions/predictive-maintenance
            │
            ├── serves v2 (yesterday)
            └── serves v3 (today, after promotion)
```

This allows models to be swapped without breaking consumers.

---

# API Generation

The Deployment Service generates an inference API from the capability's input/output contract.

## API Source

The API is derived from:

* The capability's input contract
* The capability's output contract
* The capability's prediction semantics (real-time vs batch)

No manual API coding is required to expose a new model.

## Generated Artifacts

| Artifact | Description |
| --- | --- |
| REST endpoint | HTTP endpoint for real-time predictions |
| Batch endpoint | HTTP endpoint for batch prediction jobs |
| Request schema | JSON schema for requests |
| Response schema | JSON schema for responses |
| OpenAPI spec | Machine-readable API description |
| Client SDK | Optional generated client for the capability |

## API Versioning

The API is versioned with the capability contract, independent of the model version.

| Change | Bumps API Version? |
| --- | --- |
| New model version deployed | No |
| Hyperparameter change | No |
| Contract change (new field, new output) | Yes |
| Breaking contract change | Yes (major version) |

This separation is what lets models be retrained and swapped without consumer changes.

---

# Scaling

Deployments scale to handle variable inference traffic.

## Scaling Dimensions

| Dimension | Description |
| --- | --- |
| Horizontal | Number of inference replicas |
| Vertical | CPU and memory per replica |
| GPU | GPU allocation for deep models |

## Autoscaling

Autoscaling adjusts replica count based on metrics.

| Metric | Description |
| --- | --- |
| request_rate | Requests per second |
| cpu_utilization | Average CPU usage |
| latency_p95 | 95th percentile latency |
| queue_depth | Pending request backlog |

## Autoscaling Policy

| Field | Description |
| --- | --- |
| min_replicas | Minimum replicas (keeps warm) |
| max_replicas | Maximum replicas (cost cap) |
| target_metric | Metric to optimize |
| target_value | Target value for the metric |
| scale_up_cooldown | Seconds before another scale-up |
| scale_down_cooldown | Seconds before another scale-down |

## Scaling Behavior

```text
Traffic
   ▲
   │      ╱╲
   │     ╱  ╲      ╱╲
   │    ╱    ╲    ╱  ╲
   │___╱______╲__╱____╲___ Replicas
   │
   └─────────────────────── time
```

* Scale-up is fast to protect latency
* Scale-down is slow to avoid flapping
* `min_replicas` keeps a baseline warm for low-latency serving

## Resource Limits

Each deployment is bound by the organization's compute quotas. Requests to scale beyond quotas are capped and an alert is raised.

---

# Rollback

Rollback reverts a deployment to a previously published model version.

## Rollback Triggers

| Trigger | Description |
| --- | --- |
| Performance regression | Monitoring detects degraded accuracy or drift |
| Latency violation | Serving latency exceeds the budget |
| Incident | Production issue linked to the model |
| Manual decision | Owner initiates rollback |

## Rollback Process

```text
Current: v3 serving
    │
    ▼ rollback to v2
Provision v2 runtime
    │
    ▼ health check
Route traffic to v2
    │
    ▼
Stop v3 (retained in registry)
```

## Rollback Properties

* The target version must already be in the Model Registry
* Rollback is a deployment update, not a retraining
* The endpoint URL stays the same; consumers are unaffected
* Every rollback is recorded as a release event in the registry

## Rollback vs Redeploy

| Operation | Description |
| --- | --- |
| Rollback | Switch the active deployment to a prior published version |
| Redeploy | Re-deploy the same version after a runtime issue |
| Promote | Deploy a newer published version |

Rollback is the fastest path to restore service when a new version misbehaves.

---

# Deployment in the Platform

## Responsibilities

* Provision and manage inference runtimes
* Generate inference APIs from capability contracts
* Manage environments and endpoint stability
* Scale deployments based on traffic
* Coordinate with the Model Registry for version selection
* Support updates and rollback

## Interactions

```text
Model Registry
    │
    ▼ published version
Deployment Service
    │
    ├──► Prediction Service (expose endpoint)
    ├──► Monitoring Service (track serving health)
    ├──► AI Capability Service (update active version)
    └──► Administration Service (audit deployments)
```

---

# Best Practices

## Promote Through Environments

Never deploy a model directly to production. Move dev → staging → production so issues surface early.

## Keep Endpoints Stable

Consumers depend on the endpoint URL and contract. Change the model, not the API.

## Always Set min_replicas

A `min_replicas` of zero causes cold-start latency. For production, keep at least one warm replica.

## Cap max_replicas

Unbounded autoscaling can consume an organization's entire compute budget in a traffic spike. Set a sane `max_replicas`.

## Health Check Before Traffic

Never route traffic to a deployment that has not passed a health check and a smoke prediction.

## Rollback Fast

When a regression is detected, roll back first and investigate second. Production stability outranks the new version.

## Record Every Deployment Change

Every promotion, rollback, and scale policy change should be recorded for auditability.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Capability | 06-ai-capability.md |
| AI Model | 07-ai-model.md |
| Model Registry | 13-model-registry.md |
| Prediction Service | 15-prediction-service.md |
| Monitoring | 16-monitoring.md |
| Deployment Architecture | 26-deployment-architecture.md |