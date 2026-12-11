# P-051 — Acceptance Criteria Gate

- Milestone: M5
- Status: DONE
- Dependencies: P-050, P-021
- Doc Ref: docs/06-capability.md, docs/12-model-evaluation.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Gate publish berdasarkan acceptance criteria per capability: min metric thresholds, auto-check vs evaluation report, pass/fail dengan reason.

## Scope
In:
- Field `acceptance_criteria` pada capability (rules JSON: min metric thresholds)
- Auto-check criteria vs evaluation report
- Pass/fail result dengan reason
- Integrasi ke publish flow (P-052)
Out:
- Custom rules engine (post-MVP)

## Tasks
- [x] Criteria config schema (rules JSON: metric → threshold, operator)
- [x] Check service (eval report vs criteria)
- [x] Pass/fail result dengan reason detail
- [x] Integrate ke publish flow (P-052)
- [x] Tests unit + integration

## Acceptance Criteria
- [x] Criteria tersimpan per capability
- [x] Publish diblokir jika fail, dengan reason jelas
- [x] Pass menampilkan green/ok pada publish flow

## Notes
Rules JSON sederhana (metric + operator + threshold) cukup untuk MVP; engine kompleks (conditional/expression) ditunda. Check dilakukan terhadap evaluation report terbaru untuk candidate.

Keputusan implementasi:
- `acceptance_criteria` jsonb di ai_capabilities (migration 0017, default {}): `{"rules":[{"metric","operator","threshold"}]}`, operator >=, <=, >, <, ==.
- Check logic pure di package ai_capability (`acceptance.go`): `AcceptanceCriteria.Check(metrics)` → `AcceptanceCheck{Passed, Checks[]}` per-rule dengan actual value + reason; metric hilang/null/non-numeric → fail dengan reason jelas; criteria kosong → pass. `FailureReason()` merangkum rule yang gagal.
- Criteria di-set via PATCH /capabilities/{id} (validasi operator/metric); publish flow + endpoint preview check terintegrasi di P-052 (block publish bila fail, expose hasil check green/ok).
- OpenAPI: AcceptanceOperator/AcceptanceRule/AcceptanceCriteria + field di Capability & CapabilityUpdate; regen Go gen + FE schema.d.ts.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | Migration 0017, acceptance.go (validate+check+reason), PATCH criteria, unit (operators/missing/null/empty/int) + repo integration round-trip green; integrasi publish di P-052. |