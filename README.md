# README.md

# Pradra Studio

> AI Solution Lifecycle Platform

Pradra Studio is a platform that enables organizations to build, train, deploy, and monitor AI solutions without building machine learning infrastructure from scratch.

The platform provides an end-to-end AI solution lifecycle, allowing developers, data engineers, and business teams to create AI-powered applications using their own datasets.

Unlike traditional AI platforms that focus on data scientists, Pradra Studio focuses on simplicity, extensibility, and seamless integration into enterprise applications.

---

# Vision

Become the enterprise standard platform for managing the complete lifecycle of AI-powered business solutions.

---

# Mission

* Simplify AI development.
* Reduce AI infrastructure complexity.
* Provide reusable AI services.
* Accelerate AI adoption across industries.
* Enable any application to consume AI through APIs.

---

# Core Principles

* API First
* Multi Tenant
* Scalable
* Modular
* Domain Independent
* Extensible
* Cloud Native

---

# AI Lifecycle

```text
Create AI Solution
      ↓
Add AI Capability
      ↓
Prepare Dataset
      ↓
Validate Dataset
      ↓
Feature Engineering
      ↓
Train
      ↓
Evaluate
      ↓
Publish
      ↓
Deploy
      ↓
Consume API
      ↓
Monitor
      ↓
Retrain
```

---

# Main Modules

* Organization Management
* Workspace Management
* User Management
* Authentication & Authorization
* AI Solution Management
* AI Capability Management
* AI Model Management
* AI Template Library
* Dataset Management
* Feature Engineering
* Training Engine
* Experiment Tracking
* Model Registry
* Deployment
* Prediction Service
* Monitoring
* Retraining
* Administration

---

# Supported Domains

The platform is generic and can be used for:

* Asset Management
* Facility Management
* Manufacturing
* Healthcare
* Retail
* Logistics
* Finance
* Human Resources
* Agriculture
* Smart Building
* Smart City

---

# Long-Term Roadmap

Stage 1

* Enterprise Machine Learning Platform

Stage 2

* AutoML Platform

Stage 3

* Generative AI Integration

Stage 4

* Agentic AI Platform

Stage 5

* AI Marketplace & Federated Learning

---

# Development

Pradra Studio control plane is a Go modular monolith. ML workloads run in separate
Python runtimes orchestrated by the control plane.

## Repository Layout

```text
cmd/aiforge/        process entrypoint (serve subcommand)
internal/
  modules/           domain modules (one folder per future service)
    organization workspace ai_solution ai_capability dataset
    feature_engineering training experiment model_registry
    deployment prediction monitoring retraining
  pkg/              shared libraries (config, logger, errors, db, httpserver)
  server/           HTTP mux wiring
docs/               architecture and design documents
plans/              per-feature execution plans (P-XXX)
```

## Quickstart

Requires Go 1.22+.

```bash
make build         # build ./bin/aiforge
make run           # build then run `aiforge serve`
make test          # go test ./...
make vet           # go vet ./...
make lint          # golangci-lint run ./...
make fmt           # gofmt -s -w .
make openapi-lint   # lint openapi/aiforge.yaml (redocly, via Docker)
make openapi-codegen # generate Go types from OpenAPI into internal/api/gen
```

Configuration is loaded from environment variables (all optional):

| Env | Default | Description |
| --- | --- | --- |
| `AIFORGE_HTTP_ADDR` | `:8080` | HTTP listen address |
| `AIFORGE_LOG_LEVEL` | `info` | debug, info, warn, error |
| `AIFORGE_SHUTDOWN_TIMEOUT` | `15s` | graceful shutdown deadline |
| `AIFORGE_DB_DSN` | _empty_ | PostgreSQL DSN (used from P-003) |
| `AIFORGE_REDIS_ADDR` | _empty_ | Redis address |

Liveness probe:

```bash
curl http://localhost:8080/healthz
```

Other endpoints:

| Endpoint | Purpose |
| --- | --- |
| `GET /healthz` | Liveness (process alive) |
| `GET /readyz` | Readiness (pings DB when a DSN is configured) |
| `GET /api/v1` | API root with service metadata |

Every response carries an `X-Request-Id` header (honoured when the client sends
one). Errors follow the docs/22 envelope:

```json
{ "error": { "code": "NOT_FOUND", "message": "...", "request_id": "req_..." } }
```

## Status

The platform is under active foundation work. See `PLAN.md` for the live
execution tracker and `plans/` for per-feature plans.
