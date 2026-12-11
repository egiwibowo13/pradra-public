# 04-system-architecture.md

# System Architecture

## Purpose

This document describes the high-level architecture of Pradra Studio and explains how each component interacts.

It provides the technical foundation for the module documents that follow (05–17) and the platform management documents (18–21).

---

# Architectural Style

Pradra Studio is built as a **modular, cloud-native platform** following these principles:

* **API First** — every capability is accessible through versioned REST APIs.
* **Multi Tenant** — organizations are isolated at the data and runtime levels.
* **Modular Services** — each domain is an independent module with clear boundaries.
* **Cloud Native** — containerized, declarative infrastructure, designed to scale horizontally.
* **Extensible** — new capabilities and algorithms can be added without rewriting the platform.
* **Asynchronous by Default** — long-running operations (training, batch prediction, retraining) are executed as background jobs.

The platform starts as a **modular monolith** with strict module boundaries and is designed to evolve into deployable services as scale demands.

---

# High-Level Architecture

```text
┌──────────────────────────────────────────────────────────────┐
│                        Clients                                │
│   Web UI   │   CLI   │   SDK   │   Enterprise Applications   │
└──────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌──────────────────────────────────────────────────────────────┐
│                     API Gateway                               │
│   Authentication · Rate Limit · Routing · Tenant Resolution   │
└──────────────────────────────────────────────────────────────┘
                              │
        ┌─────────────────────┼─────────────────────┐
        ▼                     ▼                     ▼
┌───────────────┐   ┌───────────────────┐   ┌──────────────────┐
│  Platform     │   │   Solution        │   │   Data           │
│  Services     │   │   Services        │   │   Services       │
│               │   │                   │   │                  │
│ Organization  │   │ AI Solution       │   │ Dataset          │
│ Workspace     │   │ AI Capability     │   │ Feature          │
│ User          │   │ AI Model          │   │   Engineering    │
│ Role/Perm     │   │ Template Library  │   │ Storage          │
│ Auth          │   │                   │   │                  │
└───────────────┘   └───────────────────┘   └──────────────────┘
        │                     │                     │
        ▼                     ▼                     ▼
┌───────────────┐   ┌───────────────────┐   ┌──────────────────┐
│  ML Services  │   │  Serving Services │   │  Operations      │
│               │   │                   │   │  Services        │
│ Training      │   │ Deployment        │   │                  │
│   Engine      │   │ Prediction        │   │ Monitoring       │
│ Experiment    │   │   Service         │   │ Retraining       │
│ Model Registry│   │                   │   │ Administration   │
└───────────────┘   └───────────────────┘   └──────────────────┘
        │                     │                     │
        └─────────────────────┼─────────────────────┘
                              ▼
┌──────────────────────────────────────────────────────────────┐
│                    Shared Infrastructure                      │
│  Relational DB │ Object Storage │ Cache │ Message Queue │     │
│  Job Scheduler │ Metadata Store │ Secrets Store              │
└──────────────────────────────────────────────────────────────┘
                              │
                              ▼
┌──────────────────────────────────────────────────────────────┐
│                    Execution Runtime                          │
│   Training Workers   │   Inference Servers   │   Executors    │
└──────────────────────────────────────────────────────────────┘
```

---

# Component Overview

| Layer | Responsibility |
| --- | --- |
| Clients | User-facing entry points (Web UI, CLI, SDK) and external systems that consume prediction APIs |
| API Gateway | Single entry point for all API traffic; handles auth, tenant resolution, rate limiting, and routing |
| Platform Services | Tenant, identity, access, and organizational structure |
| Solution Services | Business-facing modeling of AI Solutions, Capabilities, and Models |
| Data Services | Dataset and feature lifecycle management |
| ML Services | Training, experiment tracking, and model registry |
| Serving Services | Model deployment and prediction serving |
| Operations Services | Monitoring, retraining, and platform administration |
| Shared Infrastructure | Cross-cutting data stores and messaging backbone |
| Execution Runtime | Stateless workers and servers that perform compute-heavy work |

---

# Service Responsibilities

## Platform Services

### Organization Service

Manages organizations, tenants, and global configuration.

* Create and update organizations
* Manage ownership and administrators
* Enforce tenant isolation
* Store organization-level configuration and quotas

### Workspace Service

Manages workspaces within an organization.

* Create workspaces
* Manage memberships and roles
* Apply workspace-level configuration

### User Service

Manages platform users.

* User accounts and profiles
* Invitations
* User directory across organizations

### Role & Permission Service

Controls access across the platform.

* Role-based access control (RBAC)
* Permission definitions and checks
* Authorization for resources and actions

### Authentication Service

Handles identity and session management.

* Login and token issuance
* Token validation
* Integration with external identity providers

---

## Solution Services

### AI Solution Service

Manages AI Solutions as business-driven containers.

* Create and update AI Solutions
* Track solution lifecycle and status
* Link AI Capabilities to a solution
* Store business context and stakeholders

### AI Capability Service

Manages reusable capabilities within solutions.

* Define capability type and input/output schema
* Bind active model version
* Track capability lifecycle
* Expose capability metadata for reuse

### AI Model Service

Manages model definitions and versions.

* Register model definitions
* Track versions and lineage
* Link models to capabilities

### AI Template Library

Provides reusable templates for common AI use cases.

* Predefined solution and capability templates
* Algorithm and pipeline templates
* Quick-start configurations for common domains

---

## Data Services

### Dataset Service

Manages dataset upload, validation, and versioning.

* Ingest from upload or connectors
* Validate schema and quality
* Profile and compute statistics
* Maintain dataset versions and lineage

### Feature Engineering Service

Transforms datasets into model-ready feature sets.

* Define features and target variable
* Apply encoding, scaling, and selection
* Produce versioned feature sets
* Ensure training/serving consistency

### Storage Service

Abstracts object storage for datasets and artifacts.

* Store dataset files
* Store model artifacts and experiment outputs
* Manage file organization and lifecycle

---

## ML Services

### Training Engine

Executes model training jobs.

* Run training pipelines
* Allocate compute resources
* Support hyperparameter tuning
* Produce candidate models and artifacts

### Experiment Tracking

Records every training execution.

* Capture parameters, metrics, logs, and artifacts
* Link dataset and feature set versions
* Support experiment comparison

### Model Registry

Manages published, production-ready models.

* Register and version models
* Promote models across stages (staging, production)
* Support rollback
* Store model metadata

---

## Serving Services

### Deployment Service

Deploys published models as inference services.

* Create and manage deployments
* Manage environments (dev, staging, production)
* Scale replicas
* Support updates and rollback

### Prediction Service

Serves inference requests to applications.

* Real-time prediction API
* Batch prediction jobs
* Prediction history and logging
* Stable API contract per capability

---

## Operations Services

### Monitoring Service

Observes deployed models and platform health.

* Operational metrics (latency, throughput, errors)
* Quality metrics (accuracy, drift)
* Alerting and notifications

### Retraining Service

Automates continuous model improvement.

* Retraining strategies and schedules
* Trigger rules (drift, schedule, dataset update)
* Orchestrate retraining pipelines

### Administration Service

Manages platform-wide operations.

* Platform configuration
* Quotas and limits
* Audit logs
* System health and diagnostics

---

# Data Flow

## Training Flow

```text
User
  │
  ▼
API Gateway
  │
  ▼
AI Capability Service ──► Dataset Service ──► Feature Engineering Service
  │                                                  │
  │                                                  ▼
  │                                          Feature Set (versioned)
  │                                                  │
  ▼                                                  ▼
Training Engine ◄────────────────────────────  Experiment Tracking
  │
  ▼
Candidate Model
  │
  ▼
Model Registry (publish)
```

1. User triggers training on a capability.
2. Dataset and feature set versions are resolved.
3. Training Engine runs the job and records an Experiment.
4. The resulting candidate model is evaluated.
5. Accepted models are published to the Model Registry.

## Prediction Flow

```text
Enterprise Application
  │
  ▼
API Gateway
  │
  ▼
Prediction Service
  │
  ▼
Deployment (running model version)
  │
  ▼
Inference Server
  │
  ▼
Prediction Result
  │
  ▼
Prediction History + Monitoring
```

1. Application calls the capability endpoint.
2. Prediction Service routes to the active deployment.
3. Inference Server returns the prediction.
4. Request is logged for history and monitoring.

## Retraining Flow

```text
Monitoring Service
  │
  ▼ drift / schedule / dataset update
Retraining Service
  │
  ▼
Training Engine ──► Experiment Tracking ──► Model Registry
  │
  ▼
Deployment Service (update / rollback)
```

1. Monitoring detects drift or a scheduled trigger fires.
2. Retraining Service initiates a new training run.
3. New model is registered and evaluated.
4. Deployment is updated to the new model version.

---

# AI Lifecycle Mapping

The AI Solution lifecycle is implemented through cooperation between services.

| Lifecycle Stage | Primary Service |
| --- | --- |
| Create AI Solution | AI Solution Service |
| Add AI Capability | AI Capability Service |
| Prepare Dataset | Dataset Service |
| Feature Engineering | Feature Engineering Service |
| Train Model | Training Engine + Experiment Tracking |
| Evaluate | Experiment Tracking + Model Registry |
| Publish | Model Registry |
| Deploy | Deployment Service |
| Consume API | Prediction Service |
| Monitor | Monitoring Service |
| Retrain | Retraining Service |

---

# Deployment Overview

A high-level view of how Pradra Studio itself is deployed is shown below. The detailed deployment topology is covered in `26-deployment-architecture.md`.

```text
┌──────────────────────────────────────────────┐
│              Control Plane                    │
│  API Gateway · Platform/Solution/Data/ML/     │
│  Serving/Operations Services                  │
│  Relational DB · Cache · Message Queue        │
└──────────────────────────────────────────────┘
                       │
        ┌──────────────┴──────────────┐
        ▼                             ▼
┌──────────────────┐        ┌──────────────────────┐
│  Training Plane   │        │   Inference Plane     │
│  Training Workers │        │   Inference Servers   │
│  (scale on jobs)  │        │   (scale on traffic)  │
└──────────────────┘        └──────────────────────┘
        │                             │
        └──────────────┬──────────────┘
                       ▼
            ┌─────────────────────┐
            │   Object Storage     │
            │   Datasets · Models  │
            │   Artifacts          │
            └─────────────────────┘
```

* **Control Plane** — handles all API requests, metadata, and orchestration.
* **Training Plane** — auto-scaled workers that execute training jobs.
* **Inference Plane** — auto-scaled servers that serve predictions.
* **Object Storage** — shared store for datasets, model artifacts, and experiment outputs.

---

# Cross-Cutting Concerns

## Multi Tenancy

* Tenant context is resolved at the API Gateway and propagated to all services.
* Data is isolated by organization and workspace at the storage and query levels.
* Compute resources are quota-bound per organization.

## Scalability

* Control plane services scale horizontally behind a load balancer.
* Training plane scales based on job queue depth.
* Inference plane scales based on request traffic.

## Reliability

* Stateful components (database, object storage, message queue) are run in high-availability configurations.
* Training jobs are retried on transient failures.
* Deployments support rollback to previous model versions.

## Observability

* Structured logs are emitted by all services.
* Metrics are collected for platform health and model performance.
* Audit logs capture all mutating operations.

## Security

* All communication uses TLS.
* Authentication is enforced at the API Gateway.
* Authorization is checked at each service based on RBAC.
* Secrets are stored in a dedicated secrets store and never persisted in code or logs.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| AI Solution | 05-ai-solution.md |
| AI Capability | 06-ai-capability.md |
| AI Model | 07-ai-model.md |
| API design | 22-api-design.md |
| Database design | 23-database-design.md |
| Storage design | 24-storage-design.md |
| Security | 25-security.md |
| Deployment architecture | 26-deployment-architecture.md |
| Technology stack | 28-technology-stack.md |