# Future Enhancement — AI Workflow

**Stage:** Cross-cutting (candidate for v2.x+) · **Summary:** `docs/30-future-enhancement.md` · **Status:** Direction only, not committed

## Purpose

Compose multiple deployed AI Capabilities into end-to-end workflows that solve a larger business process — e.g. "on a new asset event, predict failure risk; if risk is high, estimate remaining useful life; then create a work order in the external CMMS."

Workflows **orchestrate** capabilities; they do not replace them. Every predictive node in a workflow is an invocation of a capability that already exists, is already deployed, and already has a contract.

---

# Concepts

## Workflow

A directed acyclic graph (DAG) of steps. Versioned like everything else on the platform: editing a workflow creates a new version; runs pin the version they started with.

Step types:

| Step type | What it does |
| --- | --- |
| Capability step | Calls `POST /api/v1/predict/{capability}` for a deployed capability |
| Condition step | Branches on an expression over prior step outputs |
| External action step | Calls a registered outbound webhook/connector (e.g. create work order) |
| Human approval step | Pauses the run until an authorized user approves or rejects |
| Transform step | Maps/reshapes fields between steps (declarative mapping, not code) |

## Triggers

| Trigger | Behavior |
| --- | --- |
| API call | `POST /api/v1/workflows/{id}/runs` with an input payload |
| Schedule | Fixed-interval / cron, same scheduling approach as retraining policies (P-083) |
| Event | A platform event (e.g. batch prediction completed, drift run succeeded) starts a run |

## Data Passing and Design-Time Validation

Each step's inputs are declared as mappings from trigger payload fields or prior step outputs. Because every capability has a typed input/output contract (P-089), the workflow editor can validate the whole graph **at save time**:

* every capability step's required input fields are satisfied by mapped upstream fields,
* mapped field types are compatible (including temporal canonicalization rules from `internal/pkg/temporal`),
* condition expressions reference only fields that exist upstream.

This is the same philosophy as the P-089 deployment cross-check: fail loudly when the definition is saved, never silently at run time. A workflow referencing a capability whose contract later changes is flagged `invalid` and refuses new runs until re-validated — it must not start failing row-by-row in production.

## Human-in-the-Loop

An approval step parks the run in `awaiting_approval` (same vocabulary as retraining runs, P-083). Approval requires a permission, records `approved_by`, and — following the retraining precedent — re-evaluates the step's guard condition at approval time rather than trusting a stale evaluation.

---

# Architecture Fit

## Execution model

A `workflow` Go module owning definitions, and a run executor driven by the existing NATS JetStream queue (own subject, same pattern as `batch-predictions` in P-081):

```text
Trigger ──► workflow_runs row (queued)
                │  NATS: workflow-runs
                ▼
        Run executor (Go)
                ├─ step 1: call prediction API (internal client, not loopback HTTP)
                ├─ step 2: evaluate condition
                ├─ step 3: external action (retry with backoff, idempotency key)
                └─ step 4: approval → park run, resume on approval event
```

Rules the executor must follow:

* **Idempotency:** every step run records an idempotency key; retried external actions must not double-create side effects.
* **Snapshot at start:** a run pins the workflow version and each capability's active deployment at start time (the P-081/P-088 snapshot lesson: long-running work must not see the world change mid-run).
* **Step retries** are per-step-type policy: capability steps retry on `MODEL_UNAVAILABLE`/timeouts; external actions retry only when the connector is declared idempotent; condition/transform steps never retry (they're deterministic).
* **Timeouts and TTLs:** a parked approval step expires after a configurable TTL into `expired`, never hangs forever.

## Data model sketch

```text
workflows:          id, org_id, workspace_id, name, status, created_at/updated_at/deleted_at
workflow_versions:  id, workflow_id, version, definition (jsonb DAG), validation_status
workflow_runs:      id, workflow_version_id, trigger, status, input (jsonb),
                    started_at, finished_at, error
workflow_step_runs: id, run_id, step_key, status, input/output (jsonb),
                    attempt, idempotency_key, approved_by
```

## API sketch

```text
POST /api/v1/workflows                        create (returns validation result)
GET  /api/v1/workflows/{id}                   definition + versions
POST /api/v1/workflows/{id}/runs              start run (202 + status_url)
GET  /api/v1/workflow-runs/{id}               run detail incl. step runs
POST /api/v1/workflow-step-runs/{id}/approve  human-in-the-loop approval
```

---

# Governance and Tenancy

* A workflow lives in a workspace and may only reference capabilities in that workspace.
* External action steps use **connectors** (P-085) for credentials — workflow definitions never embed secrets, and (per the P-085 rule) credentials never appear in audit payloads or step-run records.
* Every run and approval is audit-logged through the existing non-blocking audit pattern (`CLAUDE.md` §6.6).
* Production-affecting workflows (any external action step) require a confirmation on manual trigger, per the UI reversibility principle (`docs/27`).

---

# Risks

| Risk | Mitigation |
| --- | --- |
| Workflows become a shadow app platform (arbitrary code) | Step types are a closed set; transforms are declarative mappings, not scripts. Custom logic belongs in plugins (see `03-plugin-system.md`), isolated |
| Contract drift breaks running workflows | Save-time validation + `invalid` flagging on contract change; runs pin versions |
| Duplicate side effects on retry | Idempotency keys mandatory on external actions |
| Runaway recursion (workflow triggers itself via events) | Cycle detection across trigger graph; per-org run-rate quota |
| Long-parked approvals hold state forever | Approval TTL → `expired` status |

---

# Related Documents

| Topic | Document |
| --- | --- |
| AI Capability & contract | `docs/06-ai-capability.md` |
| Prediction Service | `docs/15-prediction-service.md` |
| Retraining (approval + scheduling precedents) | `docs/17-retraining.md`, `plans/P-083-retraining.md` |
| Summary | `docs/30-future-enhancement.md` |
