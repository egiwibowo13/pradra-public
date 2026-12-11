# P-160 — Agent Tool Registry

- Milestone: M13
- Status: Done
- Dependencies: P-141, P-085, P-122, P-014
- Doc Ref: docs/future/06-ai-agent-support.md
- Started: 2026-07-16
- Finished: 2026-07-16

## Goal
Registry tool untuk agent: fungsi terdaftar dengan skema typed, side-effect class, permission — dispatch selalu lewat control plane.

## Scope
In:
- tabel `agent_tools`: schema input/output, side_effect_class (`read_only` | `reversible_write` | `consequential`), cost weight, permission
- tool platform-native (predict capability lain, statistik dataset), connector-backed (kredensial via P-085, agent tidak pernah pegang), plugin tools (isolasi P-122)
- allowlist eksplisit per agent capability — tidak ada "all tools"
- validasi input tool terhadap skema sebelum dispatch; gagal = observation, bukan eksekusi tebakan
Out:
- loop agent (P-161)
- tool dengan efek destruktif tanpa klasifikasi — wajib berkelas

## Tasks
- [x] skema DB + modul registry
- [x] 2-3 tool native pertama (predict, dataset stats)
- [x] wiring connector & plugin sebagai backing
- [x] enforcement allowlist + permission RBAC
- [x] tests

## Acceptance Criteria
- [x] tool tak terdaftar / di luar allowlist tidak resolvable
- [x] input tool invalid tidak pernah dieksekusi
- [x] kredensial connector tidak pernah bocor ke konteks agent

## Notes
Model runtime boleh minta tool call; hanya control plane yang mengeksekusi — permission/guardrail/audit di sisi platform dari seam.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-16 | Done | Module `agenttool` (migration `0041`: `agent_tools` org-scoped registry + `agent_tool_grants` per-capability allowlist, permission `manage:agent_tool` platform_admin+org_admin). `UpsertInput.Validate` reuses `ai_capability` contract vocabulary (`ValidateContract`/`ValidateInputTypes`) for the tool's input/output schema — one whitelist for capabilities and tools. `Dispatch` is the control-plane seam: resolve via `GetGranted` (unknown and ungranted answer the same not-found, so an agent can't probe past its allowlist) → validate args against the schema via `ai_capability.CheckValues` (new: mirrors `prediction/validate.go`'s type rules without temporal canonicalization) → RBAC permission check (invoker, or approver at approval time) → side-effect gate (`read_only` free, `reversible_write` needs the capability's opt-in, `consequential` always needs `ApprovedBy`) → execute. Every policy refusal is a typed `DispatchOutcome` (`not_allowed`/`invalid_args`/`permission_denied`/`approval_required`/`not_executed`/`failed`), never a Go error — the loop treats it as an observation. Backings: native (`predict` via `Predictor` seam, `dataset_stats` via `DatasetStatsSource`), connector (`ConnectorSyncer` — triggers a P-085 inbound sync, credentials never leave connector module), plugin (validated at save; execution deferred until the plugin runtime grows a tool op, same "gate enforced, backend pending" posture as P-144 provider fine-tuning). `Redact` masks credential-shaped output keys recursively as belt-and-braces on top of backings that shouldn't return secrets at all. A native `predict` tool's target capability is checked same-org at both create and grant (cross-org answers not-found). Tests: table-driven validation refusals, dispatch precedence (ungranted → invalid args → permission → side-effect gate → execute), dry-run skip for eval mode, cross-org grant refusal, redaction — all offline against a fake repo/predictor/authz. DB integration test (`repository_test.go`) verified live against ephemeral `pgvector/pgvector:pg16` on `:5433`: org-name case-insensitive uniqueness, grant join, and "deleted tool stops resolving through an existing grant" all confirmed on real Postgres. Migration 0041 verified up/down/up. OpenAPI: `Agent Tools` tag + 6 paths (`/organizations/{id}/agent-tools` CRUD, `/capabilities/{id}/agent-tools` grant/list/revoke) + schemas, lint-clean, `pnpm api:gen` regenerated. FE: `web/src/features/agenttool/agenttool.ts` + `/agent-tools` org registry page (Automation nav group) + a `ToolsTab` on the agent capability detail page (pick-to-grant, revoke). Not driven in a browser against a live backend (same posture as P-141-149).
