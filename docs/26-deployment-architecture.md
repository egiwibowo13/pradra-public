# 26-deployment-architecture.md

# Deployment Architecture

## Purpose

This document describes how Pradra Studio is deployed and operated.

Pradra Studio is a cloud-native platform. Its deployment topology is designed to scale horizontally, tolerate failure, and evolve from a modular monolith into independently deployable services.

This document covers Docker, Kubernetes, environments, CI/CD, scaling, and high availability.

---

# Deployment Overview

Pradra Studio is split into three planes that scale independently.

```text
┌─────────────────────────────────────────────────────┐
│                   Control Plane                      │
│  API Gateway · Platform/Solution/Data/ML/Serving/   │
│  Operations Services                                │
│  Relational DB · Cache · Message Queue · Scheduler  │
└─────────────────────────────────────────────────────┘
          │                          │
          ▼                          ▼
┌────────────────────┐    ┌──────────────────────────┐
│   Training Plane    │    │     Inference Plane       │
│   Training Workers  │    │     Inference Servers     │
│   (scale on jobs)   │    │     (scale on traffic)    │
└────────────────────┘    └──────────────────────────┘
          │                          │
          └────────────┬─────────────┘
                       ▼
            ┌─────────────────────────┐
            │     Object Storage       │
            │     Datasets · Models    │
            │     Artifacts            │
            └─────────────────────────┘
```

| Plane | Scales On | State |
| --- | --- | --- |
| Control Plane | API traffic | Mostly stateless; relies on DB and cache |
| Training Plane | Job queue depth | Stateless workers |
| Inference Plane | Request traffic | Stateless servers with cached models |

---

# Docker

Every Pradra Studio component is packaged as a Docker image.

## Image Organization

| Image | Contents |
| --- | --- |
| `aiforge/api-gateway` | API Gateway |
| `aiforge/control` | Control plane services |
| `aiforge/training-worker` | Training plane worker |
| `aiforge/inference-server` | Inference plane server |
| `aiforge/migrations` | Database migrations runner |

## Image Principles

* One process per container
* Images are built from a minimal base (distroless or slim)
* Images are scanned for vulnerabilities before release
* Images are tagged with semantic version and git SHA
* Images are signed and verified at deployment

## Build

Images are built in CI from a Dockerfile per component. Build artifacts are pushed to a private registry.

---

# Kubernetes

Pradra Studio runs on Kubernetes. The platform uses standard Kubernetes primitives so it is portable across managed and self-hosted clusters.

## Workload Mapping

| Plane | Workload Type | Why |
| --- | --- | --- |
| Control Plane | Deployment | Long-running, horizontally scalable |
| Training Plane | Job / scaled Job | Runs to completion, scales with queue |
| Inference Plane | Deployment + HPA | Long-running, scales with traffic |

## Core Resources

| Resource | Purpose |
| --- | --- |
| Namespace | Per environment isolation |
| Deployment | Control and inference planes |
| Job | Training runs |
| HorizontalPodAutoscaler | Inference autoscaling |
| Service | Stable network identity |
| Ingress | External traffic routing |
| ConfigMap | Non-secret configuration |
| Secret | Secrets (mirrored from secrets store) |
| ServiceAccount | Per-service identity |

## Namespaces

| Namespace | Contents |
| --- | --- |
| `aiforge-system` | Platform-wide services |
| `aiforge-{env}` | Environment-scoped workloads |
| `aiforge-jobs` | Training jobs |

## Model Loading at Inference

Inference servers load model binaries from object storage at startup and cache them in memory. On a model version change, the deployment is rolled so the new version is loaded.

---

# Environments

Pradra Studio is deployed across multiple environments.

| Environment | Purpose | Stability |
| --- | --- | --- |
| dev | Developer experimentation | Low |
| staging | Pre-production validation | Medium |
| production | Live traffic | High |

## Environment Isolation

* Each environment has its own cluster or namespace
* Each environment has its own database and object storage bucket (or prefix)
* No cross-environment data sharing
* Promotions move artifacts, not data

## Environment Promotion

```text
dev ──► staging ──► production
```

A model version is deployed to dev first, validated in staging, and promoted to production. See `13-model-registry.md` and `14-model-deployment.md`.

## Production Hardening

| Hardening | Description |
| --- | --- |
| Resource limits | Every pod has requests and limits |
| Pod disruption budgets | Protect against voluntary disruptions |
| Network policies | Restrict pod-to-pod traffic |
| TLS everywhere | All internal traffic encrypted |

---

# CI/CD

## Pipeline Stages

```text
Commit
    │
    ▼
Build ──► Unit Tests ──► Image Build ──► Scan
    │
    ▼
Integration Tests
    │
    ▼
Deploy to dev
    │
    ▼ smoke tests
Deploy to staging
    │
    ▼ validation tests
Promote to production (with approval)
```

## Continuous Integration

| Step | Tooling |
| --- | --- |
| Build | Build tool per language |
| Unit tests | Per-service test suite |
| Image build | Docker build |
| Image scan | Vulnerability scanner |
| Integration tests | Against a dev cluster |

## Continuous Deployment

| Environment | Strategy |
| --- | --- |
| dev | Automatic on green build |
| staging | Automatic after dev smoke tests |
| production | Manual approval, then rolling update |

## Deployment Strategies

| Strategy | Use |
| --- | --- |
| Rolling update | Default for control and inference planes |
| Canary | For high-risk control plane changes |
| Recreate | For breaking migrations (rare) |
| Blue/Green | Optional for zero-downtime control plane updates |

## Database Migrations

Migrations are versioned and run as a Job before the new deployment rolls out.

* Migrations are forward-compatible (the new code works with old and new schema)
* Breaking migrations are split across two releases
* Migrations are reversible where possible

---

# Scaling

## Control Plane Scaling

* Horizontal scaling behind a load balancer
* Stateless services scale by replica count
* Stateful dependencies (DB, cache, queue) scale separately

## Inference Plane Scaling

| Signal | Action |
| --- | --- |
| request_rate | Add replicas |
| cpu_utilization | Add replicas |
| latency_p95 | Add replicas |
| low traffic for sustained period | Remove replicas down to min_replicas |

```text
Traffic
   ▲
   │      ╱╲
   │     ╱  ╲      ╱╲
   │    ╱    ╲    ╱  ╲
   │___╱______╲__╱____╲___ Replicas
   └─────────────────────── time
```

## Training Plane Scaling

| Signal | Action |
| --- | --- |
| Queued jobs | Add workers |
| Idle workers | Remove workers down to min |
| Quota exceeded | Do not add; queue waits |

Training workers are cheap to scale because they are stateless and pull jobs from the queue.

## Cluster Autoscaling

When workloads need more capacity than the cluster has, the cluster autoscaler adds nodes. When capacity is unused, it removes nodes.

---

# High Availability

## Principles

* No single point of failure
* Stateful components run in replicated configurations
* Traffic is balanced across multiple replicas
* Failure of one replica does not affect the others

## Component Availability

| Component | HA Strategy |
| --- | --- |
| API Gateway | Multiple replicas behind a load balancer |
| Control plane services | Multiple replicas |
| Relational database | Primary + replicas with automated failover |
| Cache | Clustered (e.g. Redis Cluster) |
| Message queue | Clustered (e.g. Kafka, RabbitMQ cluster) |
| Object storage | Provider-managed durability + cross-region replication |
| Training workers | Stateless; failure retries the job |
| Inference servers | Multiple replicas; HPA keeps capacity |

## Failure Handling

| Failure | Response |
| --- | --- |
| Service replica crash | Restarted by Kubernetes |
| Database primary failure | Promote a replica automatically |
| Cache failure | Services degrade to database with higher latency |
| Object storage outage | Retry; serve from replicated region if regional |
| Training job failure | Retried on transient errors; marked failed otherwise |
| Inference replica failure | Traffic routed to remaining replicas |

## Health Checks

Every workload exposes liveness and readiness probes.

| Probe | Purpose |
| --- | --- |
| Liveness | Restart the pod if unhealthy |
| Readiness | Remove the pod from the load balancer if not ready |

## Rolling Updates and Rollbacks

* Updates roll out progressively across replicas
* If health checks fail during rollout, the update pauses
* Failed updates can be rolled back to the previous revision

---

# Deployment Architecture in the Platform

## Responsibilities

* Package components as portable images
* Deploy across environments consistently
* Scale planes independently based on their signals
* Provide high availability for stateful and stateless components
* Automate safe rollouts and rollbacks

## Interactions

```text
CI/CD
    │
    ▼
Registry ──► Kubernetes Cluster
                 │
                 ├──► Control Plane
                 ├──► Training Plane
                 ├──► Inference Plane
                 └──► Data Plane (DB, Cache, Queue, Object Storage)
```

---

# Best Practices

## Keep Images Small

Small images build faster, scan faster, and have a smaller attack surface. Use slim or distroless bases.

## Separate Planes

Do not run training jobs on the same capacity as inference. Training can saturate nodes and starve real-time predictions.

## Always Set Resource Requests and Limits

Unbounded pods can destabilize a node. Requests and limits keep scheduling predictable.

## Use Forward-Compatible Migrations

Never ship a migration that requires the new code to be running before it applies. Forward-compatible migrations enable zero-downtime rollouts.

## Require Approval for Production

Automate everything up to production. Production deployment should be an explicit, recorded human decision.

## Probe Everything

Liveness and readiness probes are how Kubernetes knows when to act. Without them, failures go undetected.

## Test Failover

Failover that has never been tested is theoretical. Run failover drills regularly, especially for the database.

## Tag and Sign Images

Tag images with version and git SHA, and sign them. Verifying signatures at deploy time prevents supply-chain attacks.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Model Deployment | 14-model-deployment.md |
| Prediction Service | 15-prediction-service.md |
| Storage Design | 24-storage-design.md |
| Security | 25-security.md |
| Technology Stack | 28-technology-stack.md |