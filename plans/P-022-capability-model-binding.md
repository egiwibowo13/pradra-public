# P-022 — Capability Model Binding

- Milestone: M2
- Status: DONE
- Dependencies: P-021, P-052
- Doc Ref: docs/06-ai-capability.md, docs/07-ai-model.md
- Started: 2026-07-07
- Finished: 2026-07-07

## Goal
Satu active model version terikat ke capability.

## Scope
In:
- `capability_bindings` table (capability_id, model_version_id, active bool).
- Set active version (deactivate others).
- Get active binding.
- Binding history.

Out:
- A/B multiple active (post-MVP).
- Shadow (post-MVP).

## Tasks
- [x] Migration: create `capability_bindings` table — migration 0008 (capability_id FK CASCADE, model_version_id uuid opaque stub, active bool, note, version, UNIQUE(capability_id,model_version_id), partial unique index WHERE active=true)
- [x] Service layer (SetActive atomic via InTx, GetActive, ListHistory)
- [x] Handlers (POST set active, GET active, GET history) under `/api/v1/capabilities/{id}/bindings`
- [x] Tests (unit service+HTTP, integration repo vs DB incl. only-one-active + reactivation version bump + FK)
- [x] Fallback to candidate model (stub binding) — model_version_id opaque uuid, FK ke model_versions ditunggu P-052

## Acceptance Criteria
- [x] Set/get active binding
- [x] Only one active per capability (partial unique index + tx deactivate-then-upsert)
- [x] History queryable (GET /capabilities/{id}/bindings, active first)

## Notes
Untuk MVP boleh pakai candidate model sementara jika P-052 belum selesai — buat stub binding ke candidate.

Implementasi: internal/modules/capability_binding (model/repository/service/http). Migration 0008. SetActive dalam transaksi (db.Pool.InTx): deactivate active lalu upsert (ON CONFLICT capability_id,model_version_id DO UPDATE active=true, version+1). Partial unique index `idx_capability_bindings_active` menjamin max satu active. GetActive → not-found bila belum ada. Endpoint `/capabilities/{id}/bindings` (POST/GET) + `/capabilities/{id}/bindings/active` (GET). Authenticated + audited. **Fix kritis**: refact ai_solution + ai_capability + capability_binding + organization MountRoutes ke direct route registration (tanpa r.Route untuk prefix bersama) karena chi v5 PANIC saat dua r.Route("/capabilities") / r.Route("/ai-solutions") di-mount di router yang sama — bug ini sudah ada sejak P-021 (server akan panic saat startup) dan terungkap saat P-022 menambah route /capabilities kedua. Combined routing test memverifikasi koeksistensi route.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-07 | DONE | Capability binding: internal/modules/capability_binding (model/repository/service/http). Migration 0008_capability_bindings (partial unique index WHERE active=true → max satu active per capability; model_version_id opaque stub). SetActive via InTx (deactivate active + upsert ON CONFLICT, version bump saat reaktivasi). GetActive (not-found bila none), ListHistory (active first). Endpoint `/capabilities/{id}/bindings` POST/GET + `/capabilities/{id}/bindings/active` GET. OpenAPI: 3 endpoints + schema (CapabilityBinding/Envelope/List/Set). **Fix kritis chi double-mount**: ai_solution, ai_capability, capability_binding, organization MountRoutes diubah ke direct route registration (bukan r.Route) karena chi v5 panic bila dua module r.Route prefix sama (/ai-solutions dipakai ai_solution+ai_capability, /capabilities dipakai ai_capability+capability_binding) — bug sejak P-021 yang membuat server panic saat startup; combined routing test verify. Tests: unit (only-one-active, reactivation version bump, GetActive not-found, history, validation) + HTTP (set/get active/history, validation) + integration vs DB (only-one-active via partial index, reactivation, history, GetActive not-found, capability FK not-found) + combined routing. go build/vet/test green, openapi-lint + codegen green. M2: 3/3 — M2 complete. |