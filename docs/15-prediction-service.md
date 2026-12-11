# 15-prediction-service.md

# Prediction Service

## Purpose

This document describes how inference APIs are provided to applications in Pradra Studio.

The Prediction Service is the runtime that serves predictions for deployed models. It is the interface between Pradra Studio and the enterprise applications that consume AI.

This document covers real-time prediction, batch prediction, API request, API response, and prediction history.

---

# Prediction Service Definition

The Prediction Service serves inference requests for deployed models.

It is:

* **Consumer-facing** — the only AI surface most applications interact with
* **Contract-bound** — serves according to capability input/output contracts
* **Stateless** — carries no session state between requests
* **Scalable** — scales with the Deployment Service
* **Observable** — every prediction is logged for history and monitoring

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
Deployment (active model version)
    │
    ▼
Prediction
```

The Prediction Service is distinct from the Deployment Service: the Deployment Service manages the lifecycle of inference runtimes, while the Prediction Service routes and serves requests against them.

---

# Real-time Prediction

Real-time prediction serves a single request synchronously with low latency.

## Characteristics

| Characteristic | Description |
| --- | --- |
| Latency | Typically tens to hundreds of milliseconds |
| Payload | One input record |
| Response | Immediate, blocking |
| Use case | Interactive applications, user-facing features |

## Real-Time Request

```http
POST /api/v1/predictions/predictive-maintenance
Content-Type: application/json
Authorization: Bearer <token>

{
  "inputs": {
    "asset_id": "asset-42",
    "asset_age_months": 48,
    "operating_hours": 12000,
    "temperature": 72
  }
}
```

## Real-Time Response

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

## Latency Targets

| Component | Typical Budget |
| --- | --- |
| Network | 10ms |
| Feature preparation | 5ms |
| Model inference | 20–100ms |
| Serialization | 5ms |

Latency-sensitive consumers depend on the prediction service meeting a per-capability latency budget.

---

# Batch Prediction

Batch prediction serves many records asynchronously as a job.

## Characteristics

| Characteristic | Description |
| --- | --- |
| Latency | Minutes to hours, depending on volume |
| Payload | Many input records (file or dataset reference) |
| Response | A job result, not a synchronous prediction |
| Use case | Bulk scoring, scheduled predictions, reporting |

## Batch Request

```http
POST /api/v1/predictions/predictive-maintenance/batch
Content-Type: application/json
Authorization: Bearer <token>

{
  "inputs": [
    { "asset_id": "asset-1", "asset_age_months": 48, "operating_hours": 12000, "temperature": 72 },
    { "asset_id": "asset-2", "asset_age_months": 12, "operating_hours": 3000, "temperature": 68 },
    { "asset_id": "asset-3", "asset_age_months": 96, "operating_hours": 24000, "temperature": 75 }
  ],
  "output": "object-storage://predictions/2026-07-07/"
}
```

## Batch Job Lifecycle

```text
Submitted → Queued → Running → Completed
                          ↘ Failed
```

| State | Description |
| --- | --- |
| Submitted | Request accepted |
| Queued | Waiting for compute capacity |
| Running | Processing records |
| Completed | Results written to output |
| Failed | Execution error |

## Batch Output

Results are written to object storage as a file (CSV or Parquet) and the caller is notified with a result URI.

```text
Batch Job
    │
    ▼
Output File (object storage)
    │
    ▼
Result URI returned to caller
```

## Choosing Real-Time vs Batch

| Need | Mode |
| --- | --- |
| One prediction per user action | Real-time |
| Scoring a dataset overnight | Batch |
| Embedded in a transaction | Real-time |
| Periodic bulk scoring | Batch |

---

# API Request

All prediction requests follow a standard structure derived from the capability contract.

## Request Components

| Component | Description |
| --- | --- |
| Method | POST |
| Path | `/api/v1/predictions/{capability_key}` |
| Headers | Authorization, Content-Type, optional Idempotency-Key |
| Body | Inputs aligned with the input contract |
| Query params | Optional flags (e.g. `?include_explanation=true`) |

## Authentication

Every request must carry a valid token. The Prediction Service validates the token at the API Gateway and resolves the caller's organization and permissions before serving.

## Idempotency

For expensive predictions or unreliable networks, callers may pass an `Idempotency-Key`. Repeated requests with the same key return the original result instead of re-running inference.

## Request Validation

| Check | Description |
| --- | --- |
| Authentication | Token is valid |
| Authorization | Caller may invoke this capability |
| Schema | Inputs match the input contract |
| Required fields | All required inputs are present |

A request that fails validation is rejected with a structured error before inference runs.

---

# API Response

Responses follow a standard structure derived from the capability contract.

## Response Components

| Component | Description |
| --- | --- |
| Status code | 200 on success, 4xx/5xx on error |
| Body | Outputs aligned with the output contract |
| Metadata | model_version, capability_id, request_id, served_at |

## Success Response

```json
{
  "outputs": { ... },
  "model_version": "v3",
  "capability_id": "predictive-maintenance",
  "request_id": "req_01HZK...",
  "served_at": "2026-07-07T10:32:14Z"
}
```

## Error Response

```json
{
  "error": {
    "code": "VALIDATION_FAILED",
    "message": "Required field 'operating_hours' is missing",
    "request_id": "req_01HZK...",
    "details": [
      { "field": "inputs.operating_hours", "issue": "missing" }
    ]
  }
}
```

## Standard Error Codes

| Code | Meaning |
| --- | --- |
| UNAUTHORIZED | Missing or invalid token |
| FORBIDDEN | Caller lacks permission |
| NOT_FOUND | Capability or deployment not found |
| VALIDATION_FAILED | Input does not match contract |
| MODEL_UNAVAILABLE | No active deployment for the capability |
| INTERNAL | Unexpected server error |

---

# Prediction History

Every prediction is recorded as history for audit, monitoring, and retraining feedback.

## History Record

| Field | Description |
| --- | --- |
| prediction_id | Unique identifier |
| request_id | Correlates with the API response |
| capability_id | Capability that served |
| model_version | Version that served |
| deployment_id | Deployment that served |
| caller | Application or user that invoked |
| inputs | The input record (masked if sensitive) |
| outputs | The prediction result |
| latency_ms | Time to serve |
| served_at | Timestamp |
| status | success or error |

## History Storage

* Stored in a time-series store optimized for append and range queries
* Retained per organization retention policy
* Searchable by capability, time range, and caller
* Available as a source for retraining feedback

## Uses of History

| Use | Description |
| --- | --- |
| Audit | Who predicted what, when |
| Monitoring | Aggregate metrics and drift detection |
| Retraining feedback | Inputs paired with later outcomes |
| Debugging | Reconstruct specific predictions |
| Compliance | Evidence for regulated capabilities |

## Privacy and Masking

Sensitive input fields are masked or encrypted in history according to the capability's data policy. Raw sensitive values are never persisted in plain text.

---

# Prediction Service in the Platform

## Responsibilities

* Serve real-time and batch predictions
* Validate requests against capability contracts
* Route requests to the active deployment
* Record prediction history
* Expose consistent error semantics
* Provide observability for monitoring

## Interactions

```text
API Gateway
    │
    ▼
Prediction Service
    │
    ├──► Deployment Service (resolve active deployment)
    ├──► Feature Engineering Service (serving features if needed)
    ├──► Monitoring Service (emit prediction metrics)
    └──► History Store (record prediction)
```

---

# Best Practices

## Respect the Contract

Never serve outputs that do not match the capability's output contract. Consumers depend on the shape of the response.

## Log Every Prediction

Prediction history is the basis for monitoring, audit, and retraining. Skipping it breaks the feedback loop.

## Mask Sensitive Inputs

Apply the capability's data policy to history. Storing sensitive values in plain text creates compliance risk.

## Keep Real-Time Synchronous

Real-time endpoints must respond synchronously. Long-running work belongs in batch, not in a blocking real-time call.

## Use Idempotency for Expensive Calls

For costly predictions, accept an idempotency key so retries do not double-charge compute.

## Separate Real-Time and Batch Capacity

Real-time traffic is latency-sensitive; batch is throughput-sensitive. Run them on separate capacity to avoid batch jobs starving real-time users.

## Return Structured Errors

Always return structured error responses with a code and request_id. Generic 500s make consumer debugging impossible.

---

# Related Documents

| Topic | Document |
| --- | --- |
| Core concepts | 03-core-concepts.md |
| System architecture | 04-system-architecture.md |
| AI Capability | 06-ai-capability.md |
| Model Deployment | 14-model-deployment.md |
| Monitoring | 16-monitoring.md |
| Retraining | 17-retraining.md |
| API Design | 22-api-design.md |
| Security | 25-security.md |