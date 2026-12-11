# 29-development-roadmap.md

# Development Roadmap

## Purpose

This document defines the implementation plan and milestones for Pradra Studio.

The roadmap breaks the platform into incremental releases that each deliver usable value. Each release builds on the previous one and stays consistent with the long-term vision in `02-product-vision.md`.

This document covers MVP scope, version planning, milestones, and release strategy.

---

# Guiding Principles

* **Vertical slices first** — ship a thin end-to-end flow before deepening any layer
* **Business value per release** — every release is usable by someone
* **Stabilize before extending** — a release is done when it is stable, not when features are added
* **Reuse documented concepts** — implementation follows the concepts in `03-core-concepts.md`
* **API First** — every release exposes its features through the API before the UI

---

# MVP Scope

The MVP delivers the smallest end-to-end AI Solution lifecycle that is usable by a real team.

## MVP In Scope

| Area | MVP Includes |
| --- | --- |
| Organization & Workspace | Single organization, single workspace, members |
| Users | Password login, API tokens |
| AI Solution | Create, list, update, lifecycle |
| AI Capability | Create, define contract, bind active model |
| Dataset | Upload (CSV), validation, versioning, statistics |
| Feature Engineering | Manual feature selection, target, encoding, scaling |
| Training Engine | Manual training, a few algorithms, synchronous job status |
| Experiment Tracking | Parameters, metrics, logs, artifacts |
| Model Evaluation | Basic classification and regression metrics |
| Model Registry | Version, publish, active version |
| Deployment | Single environment (production), REST endpoint |
| Prediction Service | Real-time predictions only |
| Monitoring | Operational metrics and latency |

## MVP Out of Scope

| Area | Deferred |
| --- | --- |
| Multi-environment promotion | Staging environment comes after MVP |
| Batch prediction | Post-MVP |
| Retraining | Post-MVP |
| Drift detection | Post-MVP |
| SSO | Post-MVP |
| Connectors | Post-MVP |
| Custom roles | Post-MVP |
| CLI and SDKs | Post-MVP (API first) |

## MVP Success Criteria

The MVP is complete when a user can:

1. Create an organization, workspace, and AI Solution
2. Upload a CSV dataset and have it validated and versioned
3. Define features and a target
4. Train a model and see experiment results
5. Evaluate the model against metrics
6. Publish the model and deploy it
7. Call the prediction endpoint from an external application
8. See operational metrics for the deployment

---

# Version Planning

Releases are numbered semantically. Each release maps to a Stage in the long-term vision.

```text
v0.x ──► v1.0 ──► v1.x ──► v2.0 ──► v3.0 ──► ...
        │            │        │        │
     Stage 1      Stage 1   Stage 2  Stage 3
                  mature    AutoML   GenAI
```

## Release Tracks

| Track | Cadence | Purpose |
| --- | --- | --- |
| Patch (x.y.Z) | As needed | Bug fixes and security patches |
| Minor (x.Y.0) | Monthly | New features within a stage |
| Major (X.0.0) | Per stage | New stage of the long-term vision |

## Version Mapping

| Version | Stage | Theme |
| --- | --- | --- |
| v0.x | Pre-MVP | Foundations and infrastructure |
| v1.0 | Stage 1 | Enterprise Machine Learning Platform (MVP) |
| v1.x | Stage 1 | Maturity: staging, batch, monitoring, retraining |
| v2.0 | Stage 2 | AutoML Platform |
| v3.0 | Stage 3 | Generative AI Integration |
| v4.0 | Stage 4 | Agentic AI Platform |
| v5.0 | Stage 5 | AI Marketplace & Federated Learning |

This document details Stage 1 (v0.x and v1.x). Later stages are summarized in `30-future-enhancement.md`.

---

# Milestones

## Stage 1 — Enterprise Machine Learning Platform

### M0 — Foundations

Goal: runnable platform skeleton.

| Deliverable | Description |
| --- | --- |
| Repository and CI | Source control, CI pipeline, Docker images |
| Modular monolith skeleton | Go project with module boundaries |
| Database schema | Core tables and migrations |
| API Gateway | Auth, tenant resolution, routing |
| Local dev stack | Docker Compose with dependencies |
| Observability | Logging, metrics, tracing |

Exit: a request can authenticate and reach a health endpoint.

### M1 — Tenant and Identity

Goal: organizations, workspaces, and users.

| Deliverable | Description |
| --- | --- |
| Organization CRUD | Lifecycle and configuration |
| Workspace CRUD | Membership and roles |
| User accounts | Password login, API tokens |
| RBAC | Roles and permissions |
| Audit log | Append-only events |

Exit: an admin can provision an organization, invite members, and assign roles.

### M2 — AI Solution and Capability

Goal: business layer.

| Deliverable | Description |
| --- | --- |
| AI Solution CRUD | Lifecycle and metadata |
| AI Capability CRUD | Type, input/output contract |
| Capability-model binding | One active model version |

Exit: a user can model a business problem as an AI Solution with capabilities.

### M3 — Dataset and Feature Engineering

Goal: data layer.

| Deliverable | Description |
| --- |--- |
| Dataset upload | CSV, multipart, staging |
| Validation and statistics | Schema and quality checks, profiling |
| Dataset versioning | Immutable versions |
| Feature set definition | Manual selection, target, encoding, scaling |
| Feature set versioning | Immutable feature sets |

Exit: a user can upload data and produce a versioned, model-ready feature set.

### M4 — Training and Experiments

Goal: training layer.

| Deliverable | Description |
| --- | --- |
| Training job orchestration | Queue, worker, status |
| Algorithms | Logistic/linear regression, random forest, gradient boosting |
| Experiment tracking | Parameters, metrics, logs, artifacts |
| Candidate model registration | Version and lineage |

Exit: a user can train a model and inspect the experiment.

### M5 — Evaluation and Registry

Goal: quality gate and registry.

| Deliverable | Description |
| --- | --- |
| Evaluation pipeline | Held-out split, metrics, report |
| Acceptance criteria | Per capability |
| Model registry | Stages, publish, active version, rollback |

Exit: a user can evaluate a model, see a report, and publish it.

### M6 — Deployment and Prediction

Goal: serving layer.

| Deliverable | Description |
| --- | --- |
| Deployment service | Provision runtime, load model |
| API generation | REST endpoint from contract |
| Prediction service | Real-time predictions |
| Prediction history | Record and retain |

Exit: an external application can call the prediction endpoint.

### M7 — Monitoring

Goal: observation.

| Deliverable | Description |
| --- | --- |
| Operational metrics | Request rate, error rate, latency |
| Dashboards | Per deployment |
| Alerting | Latency and error rate alerts |

Exit: v1.0 MVP — all MVP success criteria met.

### M8 — Maturity (v1.x)

Goal: round out Stage 1.

| Deliverable | Description |
| --- | --- |
| Staging environment | dev → staging → production |
| Batch prediction | Async batch jobs |
| Drift detection | Data and model drift |
| Retraining | Manual and scheduled |
| SSO | SAML / OIDC |
| Connectors | Database and object storage ingestion |
| CLI | Go CLI |
| SDKs | Python, TypeScript |

Exit: Stage 1 is production-grade and broadly usable.

---

# Release Strategy

## Environments per Release

Every release moves through dev → staging → production as described in `26-deployment-architecture.md`.

| Environment | Audience | Promotion |
| --- | --- | --- |
| dev | Engineering | Automatic on green build |
| staging | Internal QA | Automatic after smoke tests |
| production | Customers | Manual approval |

## Release Readiness

A release is ready when:

* All planned features are merged and tested
* Acceptance criteria for the milestone are met
* No open critical or high-severity bugs
* Documentation is updated
* Migration scripts are forward-compatible and tested
* Security scan is clean

## Rollback Plan

* Every release has a rollback path
* Database migrations are reversible where possible
* Model deployments support rollback to prior versions
* If rollback is not safe, the release is staged longer before promotion

## Communication

| Audience | Channel |
| --- | --- |
| Customers | Release notes and email |
| Internal teams | Changelog and chat |
| Developers | API changelog and OpenAPI diff |

## Support

* Patch releases are produced for the latest two minor versions
* Security fixes are backported to supported versions
* End-of-life versions are announced with a migration path

---

# Risk Management

| Risk | Mitigation |
| --- | --- |
| Scope creep in MVP | MVP scope is fixed; new ideas go to v1.x or later |
| Integration risk | Vertical slices end-to-end from M1 |
| Migration risk | Forward-compatible migrations and tested rollback |
| Performance risk | Load tests on inference from M6 |
| Security risk | Security review before v1.0 production launch |

---

# Best Practices

## Ship Vertical Slices

A thin end-to-end flow that works beats a deep layer that does not. Each milestone should be demonstrable.

## Freeze MVP Scope

The MVP scope is the contract. New features discovered during MVP go to v1.x, not into v1.0.

## Stabilize Each Milestone

Before moving to the next milestone, fix critical bugs and pay down tech debt in the current one.

## API Before UI

Build and test the API for each feature before the UI. The UI is a thin client; if the API is wrong, the UI will be wrong.

## Document as You Build

Update the relevant docs (08–27) as each module is implemented. Documentation written months later is incomplete.

## Test Migrations in Staging

Never run a migration in production for the first time. Run it in staging with a production-like dataset.

## Communicate Releases

Quiet releases surprise customers. Publish release notes and breaking-change lists for every minor and major release.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Product Vision | 02-product-vision.md |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Deployment Architecture | 26-deployment-architecture.md |
| Technology Stack | 28-technology-stack.md |
| Future Enhancement | 30-future-enhancement.md |