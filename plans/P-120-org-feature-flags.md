# P-120 — Organization Feature Flags

- Milestone: M9
- Status: DONE
- Dependencies: P-010
- Doc Ref: docs/future/README.md
- Started: 2026-07-11
- Finished: 2026-07-11

## Goal
Fasilitas feature flag per organisasi — prasyarat bersama semua future enhancement ("ship behind flags, enable per org once proven").

## Scope
In:
- flag definition (key, tipe boolean/config JSON, default off)
- nilai flag per org, admin API untuk set/unset
- helper Go `flags.Enabled(ctx, org, key)` dengan cache (Redis) + invalidation
- audit log tiap perubahan flag
Out:
- percentage rollout / A-B testing
- flag per workspace atau per user

## Tasks
- [x] tabel `feature_flags` + `org_feature_flags` (migrasi `0026`)
- [x] modul `internal/modules/featureflag` (model/repo/service/http/cache)
- [x] admin API: catalog `/api/v1/feature-flags` (platform admin) + per-org `/api/v1/organizations/{id}/feature-flags`
- [x] helper `Service.Enabled(ctx, orgID, key)` + cache (TTL pendek, invalidate on set/unset)
- [x] audit log perubahan (via middleware existing, otomatis)
- [x] tests (service, HTTP, cache, integrasi DB)

## Acceptance Criteria
- [x] flag off by default; enable per org efektif tanpa restart
- [x] modul lain bisa gate fitur dengan satu pemanggilan helper (`featureflag.Gate`)
- [x] perubahan flag ter-audit

## Notes
Dibangun sekali, dipakai semua P-12x s/d P-18x. Jangan bikin gating per-enhancement sendiri-sendiri.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-11 | DONE | Modul `featureflag`: catalog global (`feature_flags`) + override per-org (`org_feature_flags`), migrasi `0026`. **Cache in-process bukan Redis**: repo belum punya redis client sama sekali (go.mod kosong), monolith 1-proses → `Cache` interface + `NewMemoryCache` TTL 30s, set/unset invalidate langsung; swap ke Redis saat multi-replica tanpa ubah service. **FK gotcha**: `org_feature_flags.flag_key` FK ke `feature_flags(key)` butuh UNIQUE *nyata* — partial unique index (`WHERE deleted_at IS NULL`) tak bisa jadi target FK (`no unique constraint matching`). Solusi: catalog = platform-global code-config, drop soft-delete, `key text UNIQUE` + hard delete (cascade override). `Enabled()` **fail closed**: unknown key / error / nilai non-boolean → off, tak pernah buka fitur tak sengaja. Guard: catalog = `admin:platform` (platform_admin), per-org = `manage:feature_flag` scoped org (platform_admin + org_admin, seeded di `0026`). Diverifikasi live end-to-end: off-by-default, override→enabled langsung, cross-org 403, define oleh org_admin 403, nilai boolean invalid 422, unset 204, audit tercatat (`audit_logs`). Migrasi up/down bersih, integrasi DB hijau. `openapi/aiforge.yaml` diperluas 7 endpoint (lint hijau) + `pnpm api:gen` regen `schema.d.ts` (tsc hijau). Belum: FE toggle UI (P-116 plan terpisah), Redis-backed cache (saat scale-out). |
