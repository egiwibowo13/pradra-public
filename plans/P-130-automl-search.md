# P-130 — AutoML Search Orchestration & Budgets

- Milestone: M10
- Status: Deferred
- Dependencies: P-120, P-040, P-043, P-044
- Doc Ref: docs/future/01-automl.md
- Started: -
- Finished: -

## Goal
Search controller: satu request → N training job via `training.Submit`, tiap trial = experiment biasa ber-`search_id`, dengan budget wajib.

## Scope
In:
- tabel `automl_searches` + kolom `experiments.search_id`
- search space default per capability type (portfolio LightGBM/XGBoost/sklearn, range hyperparameter di training runtime)
- strategi random search (Bayesian menyusul, API sama)
- budget wajib: max_trials, max_wall_time, max_parallel; kuota org (concurrent search, trial/bulan)
- lifecycle Queued → Running → Completed | Failed | Cancelled; budget habis = Completed partial, bukan Failed
- API: submit (202), status + konsumsi budget, cancel
Out:
- feature auto-selection (P-131), leaderboard/rekomendasi (P-132)
- tipe recommendation (search space belum jelas)

## Tasks
- [ ] migrasi + modul/controller search
- [ ] search space defaults per tipe + override per request
- [ ] eksekusi paralel via queue existing, hormati max_parallel
- [ ] enforcement budget + kuota org (cek sebelum spawn trial)
- [ ] cancel: stop launch trial baru, tandai sisa
- [ ] API + tests

## Acceptance Criteria
- [ ] search tanpa budget ditolak 422
- [ ] trial tampil sebagai experiment normal, queryable per search
- [ ] budget habis → Completed dengan trial parsial

## Notes
Tidak ada mesin eksekusi baru — murni komposisi P-040/041/043. Kalau rebutan queue dengan training manual, pisah subject NATS (pola P-081).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
