# P-184 — Cost Management

- Milestone: M15
- Status: Deferred
- Dependencies: P-043, P-063, P-070
- Doc Ref: docs/future/08-other-ideas.md
- Started: -
- Finished: -

## Goal
Ledger biaya terpadu: metered events (menit training, call prediksi, byte storage, token P-145) diatribusikan capability → solution → workspace → org, dengan budget.

## Scope
In:
- ledger event + atribusi hirarki
- budget org & capability: soft alert → hard stop 429 (envelope standar)
- dashboard Grafana biaya per capability di sebelah metrik operasional
- unifikasi dengan P-145 (token) bila sudah ada — satu ledger, bukan dua
Out:
- billing/invoice/payment
- biaya infra bersama (per-cluster) — atribusi kasar dulu

## Tasks
- [ ] skema ledger + writer async (pola §6.6)
- [ ] meter: training (durasi experiment), predict (count history), storage (scan berkala)
- [ ] budget enforcement + alert rules
- [ ] dashboard
- [ ] tests

## Acceptance Criteria
- [ ] "berapa biaya capability X bulan ini" terjawab dari satu query/dashboard
- [ ] budget habis → stop konsisten, teraudit

## Notes
Melengkapi guiding question platform: "masalah bisnis apa" + "berapa biayanya".

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
