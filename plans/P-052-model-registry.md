# P-052 — Model Registry

- Milestone: M5
- Status: DONE
- Dependencies: P-044
- Doc Ref: docs/13-model-registry.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Registry stages (candidate/staging/prod/archived), publish, active version per capability, rollback, dan riwayat promosi.

## Scope
In:
- Model version stages (candidate/staging/prod/archived)
- Publish action (candidate → staging, staging → prod)
- Set active version per capability (integrate P-022)
- Rollback ke prior active version
- History of promotions
- Handlers `/v1/models/{id}/publish`, `/v1/models/{id}/activate`, `/v1/models/{id}/rollback`
- Integrate acceptance gate (P-051)
Out:
- Multi-env promotion full (P-080)

## Tasks
- [x] Stage transitions (candidate/staging/prod/archived) dengan validasi
- [x] Publish action (candidate → staging, staging → prod)
- [x] Activate version per capability (integrate P-022)
- [x] Rollback ke prior active version
- [x] History of promotions (audit row per action)
- [x] HTTP handlers publish/activate/rollback
- [x] Integrate acceptance gate P-051 (block publish jika fail)
- [x] Tests unit + integration

## Acceptance Criteria
- [x] Publish candidate → staging → prod sukses
- [x] Set active version per capability berfungsi
- [x] Rollback mengembalikan prior active version
- [x] History promosi tercatat
- [x] Publish diblokir jika acceptance gate fail (dengan reason)

## Notes
Hanya satu version aktif per capability pada satu waktu; promosi sebelumnya otomatis archived saat versi baru di-activate. Rollback tidak menghapus history, hanya mengubah pointer active.

Keputusan implementasi:
- Migration 0018_model_promotions: audit row per action (publish/activate/rollback/archive) dengan from/to stage, capability_id, detail jsonb (mis. hasil gate). Rollback berjalan dari history ini.
- Repo: UpdateStage optimistic (WHERE stage=from; salah stage → 409, id hilang → 404), CreatePromotion, ListPromotionsByModel, ListActivationsByCapability (activate+rollback saja, newest first).
- Publish ladder candidate→staging→production (`publishTarget`); production/archived ditolak. Gate P-051: bila capability_id dikirim dan criteria non-empty → Check vs metrics `LatestSucceededReport`; belum ada evaluation → rules fail dengan reason "missing"; fail → 422 "publish blocked by acceptance criteria: <reason>" + hasil check tetap dikembalikan untuk display; stage tidak berubah. Pass → check disimpan di promotion detail.
- Activate: wajib stage production; SetActive via capability_binding (P-022); model aktif sebelumnya (berbeda) yang masih production → auto-archive + promotion row archive; binding id lama non-registry di-skip.
- Rollback(model, capability): model harus active binding saat ini; cari model berbeda terakhir di history activations; restore archived→production bila perlu; SetActive prev; promotion rollback dengan detail rolled_back_from. Pointer pindah, history utuh.
- Endpoints: POST /models/{id}/publish ({capability_id?}), /activate, /rollback ({capability_id}), POST /models/{id}/acceptance-check (preview tanpa state change), GET /models/{id}/promotions.
- Interfaces: CapabilitySource (ai_capability), ReportSource (evaluation, interface di model_registry untuk hindari import cycle), BindingService (capability_binding). Wiring cmd/aiforge.
- Catatan dependency P-022: binding kini di-set dari registry (model production), melengkapi stub model_version_id.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | Migration 0018, stage ladder + gate + activate/rollback + history; unit (ladder, gate pass/blocked/no-eval/empty, activate+auto-archive, rollback+restore, validasi) + repo integration (UpdateStage conflict/notfound, promotion round-trip, activations filter) green; openapi 5 endpoint + schemas + regen. |