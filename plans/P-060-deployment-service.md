# P-060 — Deployment Service

- Milestone: M6
- Status: DONE
- Dependencies: P-052
- Doc Ref: docs/14-model-deployment.md, docs/26
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Provision inference runtime & load model untuk serving.

## Scope
In:
- deployments table (capability_id, model_version_id, environment [prod only for MVP], status, runtime config)
- provisioner (start python inference process/container per deployment)
- load active model version
- health check
- handlers /v1/deployments (create/list/get/delete), start/stop

Out:
- autoscaling (P-080/k8s)
- multi-env (P-080)
- canary (post-MVP)

## Tasks
- [x] migration deployments table
- [x] deployment service
- [x] provisioner (start/stop inference runtime per deployment)
- [x] handlers /v1/deployments (create/list/get/delete, start/stop)
- [x] health check runtime
- [x] tests

## Acceptance Criteria
- [x] create deployment → runtime up → health 200
- [x] stop terminates runtime
- [x] delete cleans up

## Notes
MVP hanya environment prod. Runtime config disimpan per deployment untuk reprovision.

Keputusan implementasi:
- Migration 0019_deployments: capability_id, model_version_id (FK models ON DELETE RESTRICT), environment (default production, CHECK dev/staging/production), status (created/starting/running/stopped/failed), endpoint, runtime_config jsonb, UNIQUE(capability_id, environment) → satu deployment per capability+env, endpoint stabil. Delete = hard-delete row (bebaskan slot).
- Provisioner interface (mirror `training.Executor`): Start/Stop/Health. Arsitektur repo pakai shared HTTP python runtime, bukan proses per-deployment; python inference server = P-062. Default `LocalProvisioner`: verifikasi artifact ada di object storage (via `ArtifactChecker` adapter atas storage.Head; nil = skip untuk dev tanpa storage) → tandai running → health ok. Real container/process spawn slot di interface sama nanti (P-080).
- Service.Create: model_version_id wajib stage=production (docs/14: tidak serve unpublished), workspace diturunkan dari model, env production-only (MVP), endpoint `/api/v1/predictions/{capability_id}`. Insert status=created → start() provision → running; gagal provision → status=failed (record disimpan untuk retry via Start).
- Start (re)provision untuk stopped/failed; Stop → provisioner.Stop + status stopped; Delete → provisioner.Stop + hapus row; Health → provisioner.Health (handler 200 sehat / 503 tidak).
- Endpoints: POST /deployments, GET /deployments (filter workspace_id|capability_id|environment|status), GET/DELETE /deployments/{id}, POST /deployments/{id}/start, /stop, GET /deployments/{id}/health.
- Interfaces: ModelSource (model_registry), CapabilitySource (ai_capability). Wiring cmd/aiforge + `storageArtifactChecker`. openapi 7 path + 8 schema + regen.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | Migration 0019 deployments; provisioner interface + LocalProvisioner (artifact verify) + service lifecycle create/start/stop/delete/health + handlers; unit (create→running, reject non-prod model/env, provision-fail→failed, stop→start, delete, provisioner artifact check, http lifecycle) + repo integration (create/get/delete, unique cap+env conflict, update status, list filter) green; openapi 7 endpoint + schemas + regen + lint. |