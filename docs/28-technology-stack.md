# 28-technology-stack.md

# Technology Stack

## Purpose

This document captures the technology choices used to build Pradra Studio.

The stack is chosen to support an API-first, multi-tenant, cloud-native platform that starts as a modular monolith and evolves toward deployable services.

This document covers frontend, backend, database, infrastructure, and development tools.

---

# Selection Principles

* **Boring where it matters** — proven technologies for stateful and security-critical components
* **Modern where it helps** — current frameworks for developer productivity
* **Portable** — no hard dependency on a single cloud provider
* **Observable by default** — logging, metrics, and tracing built in
* **Open standards** — REST, OpenAPI, S3, SQL, containers

Where a technology is listed as an example, it is the default choice; alternatives are noted where the platform must remain portable.

---

# Frontend

## Web UI

| Concern | Choice |
| --- | --- |
| Language | TypeScript |
| Framework | React |
| Build tool | Vite |
| State management | TanStack Query for server state; Zustand for UI state |
| Routing | React Router |
| UI components | A headless component library (e.g. Radix UI) with a styling layer (Tailwind CSS) |
| Charts | a charting library (e.g. Recharts, ECharts) |
| Forms | React Hook Form with Zod validation |
| API client | Generated from OpenAPI |

## Frontend Principles

* The UI is a thin client over the API
* No business logic in the frontend
* Type sharing via generated types from OpenAPI
* Desktop-first, responsive down to tablet

## CLI

| Concern | Choice |
| --- | --- |
| Language | Go (compiled, single binary, cross-platform) |
| Distribution | Homebrew, apt/yum repositories, standalone binary |
| Auth | API tokens stored in a local config file |

The CLI wraps the same REST API used by the UI and SDK.

## SDKs

| SDK | Language |
| --- | --- |
| Python | For data teams and notebooks |
| TypeScript | For web application integrations |
| Go | For backend service integrations |

SDKs are generated from the OpenAPI spec to stay in sync with the API.

---

# Backend

## Application Stack

| Concern | Choice |
| --- | --- |
| Language | Go (primary) and Python (ML workloads) |
| API style | REST + OpenAPI |
| API framework | Go: a standard router (e.g. Chi, Echo) with OpenAPI generation |
| ML runtime | Python with scikit-learn, XGBoost, LightGBM, PyTorch, TensorFlow |
| Inter-service messaging | gRPC for internal; REST for public |
| Background jobs | Message queue with workers |

## Why Go for the Control Plane

* Strong concurrency model for API serving
* Single binary deployment
* Excellent tooling and standard library
* Predictable performance under load

## Why Python for ML

* Dominant ecosystem for ML and data processing
* Native support for training and inference frameworks
* Mature libraries for evaluation and drift detection

## Service Boundaries

The platform starts as a Go modular monolith with strict module boundaries. Each module maps to a future service:

```text
Go Monolith
    │
    ├── organization module
    ├── workspace module
    ├── ai_solution module
    ├── ai_capability module
    ├── dataset module
    ├── feature_engineering module
    ├── training module (orchestration)
    ├── experiment module
    ├── model_registry module
    ├── deployment module
    ├── prediction module
    ├── monitoring module
    └── retraining module
```

Training and inference runtimes are separate Python processes orchestrated by the Go control plane.

---

# Database

## Relational Database

| Concern | Choice |
| --- | --- |
| Engine | PostgreSQL |
| Version | Latest stable |
| High availability | Primary + replicas with automated failover |
| Migrations | Versioned, forward-compatible, run as a Job |
| Extensions | `pg_trgm` (search), `uuid` (if needed), `pgvector` (future, for embeddings) |

PostgreSQL is chosen for its robustness, JSONB support, and portability across cloud and self-hosted environments.

## Time-Series Store

| Concern | Choice |
| --- | --- |
| Engine | A time-series or wide-column store (e.g. TimescaleDB, ClickHouse) |
| Use | Monitoring metrics, prediction history |
| Retention | Configurable per metric class |

## Cache

| Concern | Choice |
| --- | --- |
| Engine | Redis |
| Use | Session cache, hot configuration, rate limit counters |

## Search (Optional)

| Concern | Choice |
| --- | --- |
| Engine | Optional full-text search (e.g. OpenSearch) |
| Use | Search across resources and audit logs at scale |

For early versions, PostgreSQL full-text search is sufficient.

---

# Infrastructure

## Container Orchestration

| Concern | Choice |
| --- | --- |
| Orchestrator | Kubernetes |
| Deployment | Helm charts |
| Autoscaling | HPA for inference; scaled Jobs for training; cluster autoscaler for nodes |

## Object Storage

| Concern | Choice |
| --- | --- |
| API | S3-compatible |
| Providers | AWS S3, MinIO, Google Cloud Storage, Azure Blob (S3-compatible gateway) |

## Secrets and Keys

| Concern | Choice |
| --- | --- |
| Secrets store | HashiCorp Vault or cloud-native secret manager |
| Key management | KMS (AWS KMS, GCP KMS, or Vault Transit) |

## Message Queue

| Concern | Choice |
| --- | --- |
| Engine | A durable queue (e.g. Kafka, NATS JetStream, RabbitMQ) |
| Use | Job dispatch, event distribution, retraining triggers |

## Observability

| Concern | Choice |
| --- | --- |
| Logs | Structured JSON to a central log store (e.g. Loki, Elasticsearch) |
| Metrics | Prometheus with Grafana dashboards |
| Tracing | OpenTelemetry with a trace store (e.g. Tempo, Jaeger) |
| Alerting | Prometheus AlertManager routed to chat, email, and pager |

## CI/CD

| Concern | Choice |
| --- | --- |
| CI | GitHub Actions or GitLab CI |
| Container registry | Private registry with image signing |
| CD | GitOps (e.g. Argo CD) or Helm-based pipeline |
| Image scanning | A vulnerability scanner (e.g. Trivy) |

---

# Development Tools

## Source Control and Collaboration

| Concern | Choice |
| --- | --- |
| Source control | Git (GitHub or GitLab) |
| Issue tracking | Linked to source control |
| Documentation | Markdown in the repository (this docs folder) |

## Local Development

| Concern | Choice |
| --- | --- |
| Environment | Docker Compose for dependencies; local app run |
| Dependencies | PostgreSQL, Redis, MinIO, mock queue |
| Seeding | A seed script with sample organization, workspace, and dataset |

## Testing

| Concern | Choice |
| --- | --- |
| Unit tests | Language-native frameworks |
| Integration tests | Against a Docker Compose stack |
| API tests | Generated from OpenAPI where possible |
| Load tests | k6 or Locust for inference endpoints |

## Code Quality

| Concern | Choice |
| --- | --- |
| Linting | golangci-lint (Go), ruff/mypy (Python), ESLint + Prettier (frontend) |
| Formatting | gofmt, black, Prettier |
| Pre-commit hooks | Run lint and tests before push |

## API Contract

| Concern | Choice |
| --- | --- |
| Spec | OpenAPI 3.1 |
| Spec source | Code-first with generation, or spec-first with codegen |
| Validation | Request and response validation against the spec |

---

# Stack Summary

| Layer | Technology |
| --- | --- |
| Web UI | React + TypeScript + Vite + Tailwind + Radix |
| CLI | Go |
| SDKs | Python, TypeScript, Go (generated) |
| Control plane | Go modular monolith |
| ML runtime | Python (scikit-learn, XGBoost, PyTorch, TensorFlow) |
| Database | PostgreSQL |
| Time-series | TimescaleDB or ClickHouse |
| Cache | Redis |
| Object storage | S3-compatible |
| Queue | Kafka / NATS JetStream / RabbitMQ |
| Orchestration | Kubernetes + Helm |
| Secrets | Vault or cloud secret manager |
| Observability | Prometheus + Grafana + OpenTelemetry + Loki |
| CI/CD | GitHub Actions / GitLab CI + Argo CD + Trivy |

---

# Best Practices

## Keep the Control Plane in One Language

A Go monolith for the control plane keeps deployment and tooling simple. Introducing many languages early fragments effort.

## Isolate ML in Runtimes

Run training and inference in dedicated Python runtimes. Mixing ML libraries into the control plane couples release cycles and complicates scaling.

## Generate SDKs from OpenAPI

Hand-written SDKs drift from the API. Generated SDKs stay in sync and reduce client bugs.

## Prefer Portable Choices

Favor S3-compatible storage, PostgreSQL, and Kubernetes so the platform can run on any cloud or on-prem.

## Boring Stateful Components

Use PostgreSQL and Redis. Their behavior is well understood. Novel datastores add risk in the most sensitive layer.

## Observability from Day One

Add metrics, logs, and traces in the first commit. Retrofitting observability is expensive and incomplete.

## Lock Versions

Pin language, library, and image versions. Floating versions break builds reproducibly and unpredictably.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| API Design | 22-api-design.md |
| Database Design | 23-database-design.md |
| Storage Design | 24-storage-design.md |
| Security | 25-security.md |
| Deployment Architecture | 26-deployment-architecture.md |
| UI/UX Guidelines | 27-ui-ux-guidelines.md |