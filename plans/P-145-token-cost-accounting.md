# P-145 — Token & Cost Accounting + Budgets

- Milestone: M11
- Status: Done (backend; rate-limit/concurrency + OpenAPI/FE open)
- Dependencies: P-140, P-141, P-063, P-070
- Doc Ref: docs/future/05-generative-ai.md
- Started: 2026-07-12
- Finished: 2026-07-12

## Goal
Akuntansi token/biaya per prediction generatif, budget per capability & org dengan hard-stop — launch scope Stage 3, bukan follow-up.

## Scope
In:
- token in/out per call, tercatat di prediction history bersama latency
- agregasi per capability/workspace/org (gauge Prometheus + dashboard)
- budget bulanan per capability & org; soft alert → hard stop `429 RATE_LIMITED` envelope standar
- rate limit & concurrency cap per deployment generatif
- biaya embedding materialisasi (P-153) juga tercatat
Out:
- ledger biaya lintas resource non-LLM (P-184)
- billing/invoicing

## Tasks
- [x] kolom token/cost di prediction history + write async (pola §6.6)
- [x] agregator + metrik + dashboard Grafana
- [x] budget storage + enforcement di serving path
- [x] alert rules (reuse P-072)
- [x] tests

## Acceptance Criteria
- [x] budget habis → 429 konsisten, pulih saat periode reset
- [x] biaya per capability terlihat di dashboard sebelah latency/error
- [x] enforcement tidak menambah latency signifikan (async accounting, sync check murah)

## Notes
Tanpa plan ini, P-141 tidak boleh dibuka broad — LLM inference = metered spend.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | Done (backend) | **Accounting:** `prediction.PredictResponse` gained `Usage{input,output}`+`CostUSD`; the generative predictor computes cost from the pinned adapter's price (`modeladapter.AdapterConfig.{Input,Output}CostPerMillion`, jsonb — no migration) via `modeladapter.PriceForCapability`, and `prediction.Service` writes tokens+cost into `prediction_history` (migration `0031` adds `input_tokens`/`output_tokens`/`cost_usd`, zero for classic ML). A content-filter *output* hit still books the tokens it spent; an *input* hit books zero (no model call). Cost accounting never fails a prediction (pricing/lookup errors → zero cost, logged). **Budgets:** new module `budget` (migration `0031`: `generative_budgets` one-per-capability/one-per-org partial-unique, `generative_spend` durable per-period counter). `budget.Service` is `prediction.BudgetGuard`: `Check` is a cheap synchronous gate run BEFORE inference for generative routes only (in-memory period counters seeded lazily from `generative_spend`, budgets cached 30s), returning the standard `429` (`domerr.CodeRateLimited`, newly mapped in `http_error.go`) when a USD or token cap is hit; `Record` books spend async (§6.6 buffered channel + `Close()` flush). **Reset is implicit**: `period_start` = first-of-month UTC, so a new month is a fresh counter starting at 0. Org of a capability resolved via its model-adapter pin (`OrgForCapability`) and cached permanently (stable). **Metrics/dashboards:** `observability.CostMetrics` — `generative_tokens_total{capability_id,direction}`, `generative_cost_usd_total{capability_id}`, `generative_budget_spent_usd`/`generative_budget_limit_usd{scope,scope_id}`; 3 panels added to `prediction-operational.json` (cost rate, token rate, spend-vs-limit) so cost sits next to latency/error; alert group `generative-cost` (80% warning, 100% critical) added to `alert-rules.yml` reusing P-072 routing. HTTP: `/generative-budgets` CRUD + `/generative-budgets/spend/{capability_id}`. Tests: budget guard (no-budget passes / cost+token exhaustion 429 / **month reset recovers** / org-scope / async record accumulates capability+org durably), prediction budget-gate (blocks before inference + no spend recorded / records on success / classic path never gated), pricing math, predictor cost-attach. **Deferred (Scope/In but not built):** per-deployment rate-limit + concurrency cap (a limiter, separate from budgets; none of the acceptance criteria need it), materialized-embedding cost (P-153 not built), OpenAPI/FE. Not driven against real Postgres (Docker unavailable — migration validated statically); the in-memory sync-check counter is authoritative for the single-process monolith and reseeds from the durable table on restart (note: multi-replica would need the check to read the table or a shared cache). |
