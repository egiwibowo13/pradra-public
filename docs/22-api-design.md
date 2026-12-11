# 22-api-design.md

# API Design

## Purpose

This document defines the standards and structure of the REST APIs exposed by Pradra Studio.

Pradra Studio is an API-first platform. Every capability is accessible through versioned, consistent, and secure APIs.

This document covers API standards, endpoint structure, authentication, error handling, and examples.

---

# API Standards

## Principles

* **API First** — every feature is designed as an API before any UI
* **RESTful** — resources are named, operations are HTTP verbs
* **Versioned** — APIs are versioned in the path
* **Consistent** — naming, paging, filtering, and errors follow the same rules everywhere
* **Stateless** — each request carries everything needed to serve it
* **Secure** — every endpoint requires authentication and authorization

## Conventions

| Convention | Rule |
| --- | --- |
| Base path | `/api/v1` |
| Resource naming | plural, lowercase, kebab-case (e.g. `/datasets`, `/ai-solutions`) |
| Identifiers | opaque string IDs, not sequential integers |
| Field naming | snake_case in JSON |
| Time | ISO 8601 with timezone (UTC preferred) |
| Encoding | JSON (`application/json`) |

## HTTP Verbs

| Verb | Meaning | Idempotent |
| --- | --- | --- |
| GET | Read a resource or list | Yes |
| POST | Create a resource or trigger an action | No |
| PUT | Replace a resource | Yes |
| PATCH | Partially update a resource | No |
| DELETE | Remove a resource | Yes |

## Common Query Parameters

| Parameter | Description |
| --- | --- |
| `page` | Page number (1-based) |
| `page_size` | Items per page (max 100) |
| `sort` | Sort field, with optional `-` prefix for descending |
| `filter` | Field-level filter expression |
| `fields` | Sparse fieldset selection |
| `include` | Related resources to include |

## Pagination

List endpoints return paginated results.

```json
{
  "data": [ ... ],
  "page": {
    "number": 1,
    "size": 20,
    "total_pages": 7,
    "total_items": 134
  }
}
```

---

# Endpoint Structure

Endpoints are organized by domain. Each domain maps to a service group.

## Resource Path Pattern

```
/api/v1/{domain}/{resource}/{id}/{sub-resource}
```

## Core Endpoints

| Domain | Endpoints |
| --- | --- |
| Organizations | `/organizations`, `/organizations/{id}` |
| Workspaces | `/organizations/{org_id}/workspaces`, `/workspaces/{id}` |
| Users | `/users`, `/users/me` |
| AI Solutions | `/workspaces/{ws_id}/ai-solutions`, `/ai-solutions/{id}` |
| AI Capabilities | `/ai-solutions/{sol_id}/capabilities`, `/capabilities/{id}` |
| Datasets | `/workspaces/{ws_id}/datasets`, `/datasets/{id}/versions` |
| Feature Sets | `/datasets/{id}/feature-sets`, `/feature-sets/{id}` |
| Models | `/capabilities/{id}/models`, `/models/{id}/versions` |
| Experiments | `/capabilities/{id}/experiments`, `/experiments/{id}` |
| Deployments | `/capabilities/{id}/deployments`, `/deployments/{id}` |
| Predictions | `/capabilities/{id}/predictions`, `/capabilities/{id}/predictions/batch` |
| Monitoring | `/deployments/{id}/metrics`, `/deployments/{id}/alerts` |

## Long-Running Operations

Long-running operations (training, batch prediction, retraining) are submitted via POST and return a job reference.

```text
POST /capabilities/{id}/training-jobs
    │
    ▼ 202 Accepted
{
  "job_id": "job_01HZK...",
  "status": "queued",
  "status_url": "/api/v1/jobs/job_01HZK..."
}
```

The client polls `status_url` until the job reaches a terminal state.

## Job Status Endpoint

```
GET /api/v1/jobs/{job_id}
```

```json
{
  "job_id": "job_01HZK...",
  "type": "training",
  "status": "running",
  "started_at": "2026-07-07T10:00:00Z",
  "links": {
    "experiment": "/api/v1/experiments/exp_01HZK..."
  }
}
```

---

# Authentication

## Token-Based Authentication

Every request must carry a valid bearer token.

```http
GET /api/v1/datasets
Authorization: Bearer <access_token>
```

## Token Acquisition

| Method | Endpoint |
| --- | --- |
| Password login | `POST /auth/login` |
| Refresh | `POST /auth/refresh` |
| SSO callback | `POST /auth/sso/callback` |
| API token (service account) | Configured out of band |

## Tenant Resolution

The token carries the caller's organization context. The API Gateway resolves the tenant and propagates it to services.

## API Tokens

Service accounts and CLI sessions use long-lived API tokens sent as bearer tokens.

```http
Authorization: Bearer <api_token>
```

API tokens are scoped to an organization and a role, and can be revoked at any time.

## Rate Limiting

Every endpoint is rate-limited per token and per organization.

```http
HTTP/1.1 429 Too Many Requests
Retry-After: 30
X-RateLimit-Limit: 1000
X-RateLimit-Remaining: 0
```

---

# Error Handling

Errors follow a consistent structure across all endpoints.

## Error Response Format

```json
{
  "error": {
    "code": "VALIDATION_FAILED",
    "message": "Required field 'name' is missing",
    "request_id": "req_01HZK...",
    "details": [
      { "field": "name", "issue": "missing" }
    ]
  }
}
```

## Standard Error Codes

| Code | HTTP | Meaning |
| --- | --- | --- |
| UNAUTHORIZED | 401 | Missing or invalid token |
| FORBIDDEN | 403 | Caller lacks permission |
| NOT_FOUND | 404 | Resource does not exist |
| CONFLICT | 409 | State conflict (e.g. duplicate name) |
| VALIDATION_FAILED | 422 | Input does not match schema |
| RATE_LIMITED | 429 | Rate limit exceeded |
| MODEL_UNAVAILABLE | 503 | No active deployment for capability |
| INTERNAL | 500 | Unexpected server error |

## Request ID

Every response includes a `request_id` in headers and (for errors) in the body. Support and audit use this to trace a request across services.

## Validation Errors

Validation errors return per-field details so clients can render targeted feedback.

```json
{
  "error": {
    "code": "VALIDATION_FAILED",
    "message": "Input validation failed",
    "request_id": "req_01HZK...",
    "details": [
      { "field": "inputs.operating_hours", "issue": "must be a number" },
      { "field": "inputs.temperature", "issue": "must be between -50 and 200" }
    ]
  }
}
```

## Idempotency

For non-idempotent operations that may be retried, clients may pass an `Idempotency-Key` header. Repeated requests with the same key return the original result.

---

# Examples

## Create an AI Solution

```http
POST /api/v1/workspaces/ws_01HZ/ai-solutions
Authorization: Bearer <token>
Content-Type: application/json

{
  "name": "Asset Intelligence",
  "description": "Reduce unplanned downtime across the fleet.",
  "business_domain": "manufacturing"
}
```

Response:

```json
{
  "data": {
    "id": "sol_01HZK...",
    "name": "Asset Intelligence",
    "status": "draft",
    "created_at": "2026-07-07T10:00:00Z"
  }
}
```

## Upload a Dataset

```http
POST /api/v1/workspaces/ws_01HZ/datasets
Authorization: Bearer <token>
Content-Type: multipart/form-data

name=Equipment Telemetry
file=@telemetry.csv
```

Response:

```json
{
  "data": {
    "id": "ds_01HZK...",
    "version": 1,
    "status": "validating",
    "upload_job_id": "job_01HZK..."
  }
}
```

## Trigger Training

```http
POST /api/v1/capabilities/cap_01HZ/training-jobs
Authorization: Bearer <token>
Content-Type: application/json

{
  "algorithm": "gradient_boosting",
  "dataset_version": "ds_01HZK:1",
  "feature_set_version": "fs_01HZK:1",
  "compute_profile": "medium"
}
```

Response:

```json
{
  "job_id": "job_01HZK...",
  "status": "queued",
  "status_url": "/api/v1/jobs/job_01HZK..."
}
```

## Real-Time Prediction

```http
POST /api/v1/capabilities/predictive-maintenance/predictions
Authorization: Bearer <token>
Content-Type: application/json

{
  "inputs": {
    "asset_age_months": 48,
    "operating_hours": 12000,
    "temperature": 72
  }
}
```

Response:

```json
{
  "outputs": {
    "failure_probability": 0.82,
    "predicted_failure_class": "mechanical"
  },
  "model_version": "v3",
  "capability_id": "predictive-maintenance",
  "request_id": "req_01HZK...",
  "served_at": "2026-07-07T10:32:14Z"
}
```

## Promote a Model

```http
POST /api/v1/models/mod_01HZ/versions/3/promote
Authorization: Bearer <token>
Content-Type: application/json

{
  "environment": "production",
  "reason": "Improved f1 from 0.84 to 0.90"
}
```

Response:

```json
{
  "data": {
    "model_id": "mod_01HZ",
    "version": 3,
    "stage": "production",
    "active": true,
    "promoted_at": "2026-07-07T11:00:00Z"
  }
}
```

---

# API Design in the Platform

## Responsibilities

* Define and enforce API standards across all services
* Provide a consistent error model
* Expose versioned, documented endpoints
* Generate OpenAPI specifications
* Enforce authentication, authorization, and rate limits

## Interactions

```text
Client
    │
    ▼
API Gateway
    │
    ├──► Authentication Service (validate token)
    ├──► Role & Permission Service (authorize action)
    ├──► Domain Services (serve request)
    └──► Administration Service (audit, rate limits)
```

---

# Best Practices

## Version from Day One

Start with `/api/v1` even for the first endpoint. Adding versioning later is a breaking change.

## Be Consistent

Use the same naming, paging, filtering, and error model everywhere. Inconsistency forces every client to learn multiple dialects.

## Document Everything

Generate OpenAPI specs from code and publish them. Undocumented APIs are unusable APIs.

## Use the Right Verb

Don't overload POST for reads or GET for state changes. Verbs carry semantics that clients and tooling depend on.

## Return Useful Errors

Errors should help the client fix the problem. `message` for humans, `code` and `details` for code.

## Plan for Long-Running Work

Never block a request on training or batch scoring. Submit a job and let the client poll.

## Keep Tokens Scoped

Issue tokens scoped to an organization and role. Avoid tokens that span everything the user can do.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| Prediction Service | 15-prediction-service.md |
| User Management | 20-user-management.md |
| Role & Permission | 21-role-permission.md |
| Security | 25-security.md |