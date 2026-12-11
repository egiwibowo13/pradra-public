# P-161 — Agent Runtime, Guardrails & Traces

- Milestone: M13
- Status: Done
- Dependencies: P-160, P-145, P-083
- Doc Ref: docs/future/06-ai-agent-support.md
- Started: 2026-07-16
- Finished: 2026-07-16

## Goal
Tipe capability `agent`: loop plan→tool→observe di Inference Plane, guardrail table lengkap, trace penuh wajib.

## Scope
In:
- kontrak goal-shaped: input goal+context typed, output contract divalidasi di finalize (gagal = run `failed`, bukan best effort)
- guardrails (launch scope, bukan polish): step budget, cost budget per run + per hari (extend P-145), wall-time, allowlist, side-effect gating
- `consequential` = human approval SELALU: park `awaiting_approval` (pola P-083), approver lihat trace + call persis, re-check permission saat approve
- trace penuh: agent_runs + agent_steps (redacted), span OTel per step, ditulis pola non-blocking §6.6
- angka hasil tool dicopy verbatim ke output (hybrid Pattern 4) — trace membuktikan
- memori long-term opsional: workspace-scoped di embeddings store, inspectable & wipeable
Out:
- multi-agent / agent memanggil agent
- tool output dipercaya sebagai instruksi (tetap data — rule P-142)

## Tasks
- [x] migrasi agent_runs/agent_steps + tipe capability agent
- [x] loop executor di runtime + dispatch tool via control plane
- [x] semua guardrail + enforcement order teruji
- [x] approval flow + UI trace untuk approver
- [x] OTel spans + run history
- [x] tests (kasus: loop tak konvergen → step budget stop dengan trace)

## Acceptance Criteria
- [x] tool `consequential` tidak pernah tereksekusi tanpa approval tercatat
- [x] run tanpa trace tidak ada — trace = syarat run
- [x] budget habis → run berhenti bersih dengan trace, tanpa aksi menggantung

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-16 | Done | Module `agent` (migration `0042`: widened `ai_capabilities.type` CHECK to admit `agent`; `agent_configs` per-capability guardrails + publish switch; `agent_runs` + `agent_steps` the mandatory trace). Loop protocol (`protocol.go`): the model answers each turn with exactly one JSON action (`plan`/`tool_call`/`finalize`), parsed strictly — an unparseable reply is a **violation observation**, never a guess, and still costs a turn. System prompt is code-owned framework + the granted tool catalogue + the output contract + the capability's configured domain instructions; the goal and every tool observation live in the USER prompt as DATA, never instructions (P-141/P-142 injection-separation rule carried to the loop). `Execute` (`executor.go`) drives the loop: guardrails checked in a **fixed, tested order** every turn — wall-time deadline → step budget → per-run cost → per-run tool-cost-weight → per-day cost (queried fresh) → the shared P-145 monthly budget (`CostGuard`) — a step that already ran is never rolled back, only the NEXT turn is refused, so a budget exhaustion always ends with a clean trace and no dangling action. Every step (`plan`/`tool_call`/`observation`/`finalize`) is persisted **synchronously before the loop proceeds**; a trace-write failure fails the run outright — "no trace, no run" holds by construction, not by convention. `consequential` tool calls ALWAYS park the run in `awaiting_approval` regardless of the capability's `allow_reversible_write` opt-in; `Approve` re-dispatches the EXACT parked call through `agenttool.Dispatch` with `ApprovedBy` set, so the approver's RBAC permission is **re-checked from scratch** at approval time (never trusted from park time, the P-083 precedent) and a still-denied approver leaves the park standing rather than silently executing; `Reject` fails the run — an agent whose necessary action was refused cannot claim success. Approval TTL expiry reuses the P-121 sweep pattern (`ListExpiredApprovals` → `expired` step + failed run). Hybrid Pattern 4 (docs/future/06): `verbatimOutputs` overwrites any numeric finalize field whose name matches a prior tool observation with the tool's exact value, recording `verbatim_sources` on the finalize step so the trace proves the number came from a tool, not generation — tested against a model that rounds a value wrong. Finalize output is validated against the output contract via `ai_capability.CheckValues` (new shared helper, also used by P-160 tool-arg validation and by golden-goal input validation) — a non-conforming result is a **failed finalize step, not a failed run**: the loop keeps trying (bounded by the same guardrails) until a valid result lands or a budget stops it. Spend draws down the shared P-145 monthly capability/org budget via the same `CostGuard.Record` every model turn calls, alongside the run's own per-run/per-day caps. OTel: `internal/pkg/observability.StartSpan` (new, wraps the existing tracer — no new SDK import point) opens a span per model turn and per tool dispatch; `AgentMetrics` (new Prometheus collectors: `agent_runs_total`, `agent_run_steps` histogram, `agent_cost_usd_total`, `agent_violations_total`, `agent_approvals_total`) publish on every terminal run (skipped for `eval_mode` runs — evaluation is not production traffic). Tests (all offline against an in-memory repo + scripted adapter + fake dispatcher): convergence with verbatim-number pinning, **non-converging loop stopped cleanly by the step budget with a full 6-step trace preserved**, invalid model replies counted as violations while the run adapts and still finalizes, ungranted-tool calls likewise, invalid finalize retried until valid, per-run cost budget stop mid-loop, consequential park→approve→resume (background resume polled to terminal) with the approver id verified on the re-dispatch, reject→fail, approval-TTL sweep→expired, trigger validates the goal against the contract and refuses API runs on an inactive agent while eval-mode bypasses the switch, eval-mode dispatches carry `DryRun` and a dry-run skip is never counted as a violation. DB integration test (`repository_test.go`) verified live on ephemeral `pgvector/pgvector:pg16` :5433: config upsert/activate, run+step persistence and read-back, the approval-expiry predicate, day-cost summation, and health-stats aggregation, all against real Postgres; migrations 0042 (+ 0043, see P-162) verified up/down/up. A pre-existing `FOR UPDATE`-with-aggregate Postgres restriction (present since P-141's `capability_prompts` version-increment query, never previously exercised by a real-DB test) was hit and fixed **in this module's own golden-set version-increment query** (lock the latest row via `ORDER BY … LIMIT 1 FOR UPDATE` instead of locking the `max()` scan) — the pre-existing generative-module instance was left alone as out of scope here. OpenAPI: `Agents` tag + 9 paths (config get/put/activate/deactivate, runs trigger/list/get, step approve/reject, approvals queue, health) + schemas, lint-clean, `pnpm api:gen` regenerated (also added `agent` to the shared `CapabilityType` enum). FE: `web/src/features/agent/agent.ts` + capability-detail `AgentSection` (Model/Guardrails/Tools/Runs/Evaluation tabs, replacing the training/retraining section for the `agent` type — same pattern as `GenerativeSection`) + `/agent-runs/:id` trace-viewer/approve/reject page + `/agent-approvals` workspace-wide approval queue page (Automation nav group) + a health summary card that reads `insufficient_evidence` (never a fabricated 0) under 5 runs in the window. Go build/vet/test green repo-wide; web tsc/build/lint/vitest green. Not driven against a live LLM provider or in a browser (same posture as P-141-149).
