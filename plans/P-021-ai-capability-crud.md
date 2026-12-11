# P-021 — AI Capability CRUD

- Milestone: M2
- Status: DONE
- Dependencies: P-020
- Doc Ref: docs/06-ai-capability.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Capability dalam solution + input/output contract.

## Scope
In:
- `ai_capabilities` table (solution_id, type [classification/regression/forecasting/clustering], input schema JSON, output schema JSON, name, description).
- Handlers `/v1/solutions/{id}/capabilities`.
- Contract validation on save.

Out:
- Binding (P-022).
- Prediction endpoint (P-061).

## Tasks
- [x] Migration: create `ai_capabilities` table — migration 0007 (solution_id FK CASCADE, type enum, input/output_schema jsonb, status enum, version, audit cols, soft delete, UNIQUE(solution_id,name))
- [x] Repo layer
- [x] Service layer
- [x] Handlers `/api/v1/ai-solutions/{solution_id}/capabilities` (POST/GET) + `/api/v1/capabilities/{id}` (GET/PATCH/DELETE)
- [x] JSON schema validation (input/output contract) — ValidateContract cek struktur inputs/outputs array (name+type wajib)
- [x] Tests (unit service+HTTP, integration repo vs DB)

## Acceptance Criteria
- [x] CRUD capability
- [x] Contract stored & validated
- [x] List per solution

## Notes

Endpoint: POST/GET `/api/v1/ai-solutions/{solution_id}/capabilities`, GET/PATCH/DELETE `/api/v1/capabilities/{id}`. Tipe: classification/regression/forecasting/clustering/recommendation/anomaly_detection/time_series_anomaly. Contract input_schema/output_schema jsonb; ValidateContract menolak field tanpa name/type. Per-solution name unique → 409; solution FK → 404. Authenticated + audited via middleware. Lifecycle status disimpan (draft..retired) tapi transition endpoint tidak di P-021 (datang bersama training/deployment).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | AI Capability module: internal/modules/ai_capability (model/repository/service/http). Migration 0007_ai_capabilities. Type enum (7 jenis) + status enum (draft/configured/trained/deployed/monitored/retired). ValidateContract (inputs/outputs array, tiap field name+type wajib; empty object OK untuk draft). Per-solution name unique → 409; solution FK → 404. Endpoint nested `/ai-solutions/{solution_id}/capabilities` (POST/GET) + `/capabilities/{id}` (GET/PATCH/DELETE). OpenAPI tag Capabilities + 5 endpoints + schema (CapabilityType/Status/Capability/Envelope/List/Create/Update). Wiring cmd/aiforge (capSvc, MountRoutes). Tests: unit (validation: name/type/contract, valid contract, per-solution name conflict, list requires solution) + HTTP (create/list/get/update/delete, validation 422) + integration vs DB (create/get, solution not found, name conflict, list isolation by solution, delete). go build/vet/test green, openapi-lint + codegen green. M2: 2/3. |