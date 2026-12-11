# P-162 — Agent Evaluation, Monitoring & UI

- Milestone: M13
- Status: Done
- Dependencies: P-161, P-051, P-070
- Doc Ref: docs/future/06-ai-agent-support.md
- Started: 2026-07-16
- Finished: 2026-07-16

## Goal
Golden goal set untuk evaluasi agent sebelum publish, monitoring produksi, dan UI trace/run.

## Scope
In:
- golden goal set: goal + expected outcome; metrik task success rate, steps, cost, violation count → gate P-051 bentuk sama
- monitoring: success rate, cost/run, distribusi step, violation rate, approval rate; traffic sepele = `skipped`, never fabricated health (rule P-082)
- FE: daftar run, detail trace step-by-step, halaman approval dengan proposed call, konfigurasi guardrail
Out:
- self-improvement otomatis dari trace

## Tasks
- [x] golden goal runner di evaluation pipeline
- [x] gauges + alert rules (reuse P-072)
- [x] FE pages (trace viewer, approval queue)
- [x] tests

## Acceptance Criteria
- [x] agent gagal golden goal set → tidak bisa publish
- [x] approver bisa lihat trace penuh sebelum approve dari UI
- [x] traffic rendah tampil "not enough evidence", bukan sehat/0

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-16 | Done | Same module `agent` (migration `0043`: `agent_golden_sets` versioned goal+expected pairs with the single-active partial unique index, mirroring generative golden sets P-142; `agent_eval_runs`). `EvalService.Run` drives every golden goal through the **real agent loop** via `Service.TriggerSync` with `EvalMode: true` — the exact same executor code path production runs use, just with `DryRun` propagated into every tool dispatch (side-effectful tools return `not_executed`, never actually run, and never park for approval) — so an evaluation score is never a simulation of the loop, it IS the loop. `score` distinguishes an **infrastructure failure** (broken model, missing pin, trace-write failure — `isInfraFailure` pattern-matches the executor's own error-message prefixes) from a **legitimate scored outcome** (the agent ran cleanly but didn't achieve the goal) — only the former fails the whole evaluation run; the latter just scores 0 for that goal. `expectedMatch` compares every key in a goal's `expected` map against the run's `result` (numeric within a 1e-9 tolerance for JSON round-trip safety, exact otherwise) — a partial output that's missing an expected field fails that goal. Named metrics (`MetricTaskSuccessRate`, `MetricAvgSteps`, `MetricAvgCostUSD`, `MetricViolationCount`, `MetricGoldenGoalScore`) land in `report.metrics`, read **unchanged** by `EvalService.Gate` which is the exact P-051 shape (empty criteria pass trivially; criteria with no succeeded run fail every rule; otherwise `AcceptanceCriteria.Check`) — wired as `agent.Service.Gate` so `Activate` refuses publish until a passing evaluation exists. Golden goal inputs are validated against the capability's input contract at `CreateGoldenSet` time via the same `ai_capability.CheckValues` P-160/P-161 already share — one whitelist, three consumers. Monitoring: new `observability.AgentMetrics` (see P-161 status log) plus 3 new Prometheus alert rules in `observability/alert-rules.yml` (`AgentHighFailureRate`, `AgentViolationSpike`, `AgentCostSpike`) all computed as `increase()` over a real traffic window — an idle agent produces no series and therefore no fabricated alert, matching the drift-monitoring posture (P-082); production health additionally exposed via `Service.Health` (`GET /capabilities/{id}/agent-health`) which returns `insufficient_evidence` with **no rates at all** under a 5-run floor in the window, tested explicitly (2 runs → insufficient_evidence, +4 more → ok with the correct rates). Tests (offline, in-memory): golden-set scoring with a mixed pass/fail set producing the exact expected `task_success_rate`/`avg_steps` numbers, golden-set save-time contract validation (bad input type refused, empty set refused), the full gate lifecycle (unevaluated agent can't activate → a failing evaluation still blocks → a passing one activates), health's insufficient-evidence floor. DB integration test extended (same `repository_test.go` as P-161) to also round-trip golden sets (including the single-active-version invariant across two versions) and eval runs with a `metrics` report, live on Postgres; migration 0043 verified up/down/up together with 0042. FE: `web/src/pages/solutions/agent/EvalTab.tsx` (create/list/activate golden goal sets, run evaluation, per-run named-metric table) added to `AgentSection`'s tab set; the trace viewer (`AgentRunDetailPage`, built in P-161) already shows the full step-by-step trace with proposed-call detail to an approver before they act, and `AgentApprovalsPage` is the cross-run approval queue the acceptance criterion asks for. Go build/vet/test green repo-wide; web tsc/build/lint (3 pre-existing warnings)/vitest green (306 tests, +5 new: `agent.test.ts`, `agenttool.test.ts`). `make openapi-lint` clean; `pnpm api:gen` regenerated. Not driven against a live LLM provider or in a browser (same posture as P-141-149, P-160, P-161). Deferred, matching the doc's explicit out-of-scope: self-improvement automation from trace; multi-agent/agent-calling-agent; the plugin-tool execution backend (seam enforced and tested, backend pending like P-144's provider path).
