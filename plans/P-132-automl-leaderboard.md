# P-132 — AutoML Leaderboard, Recommendation & UI

- Milestone: M10
- Status: Deferred
- Dependencies: P-130, P-051
- Doc Ref: docs/future/01-automl.md, docs/27-ui-ux-guidelines.md
- Started: -
- Finished: -

## Goal
Leaderboard trial + rekomendasi yang bisa dipertanggungjawabkan, register kandidat pilihan lewat jalur normal, plus UI.

## Scope
In:
- leaderboard: rank per objective metric; algo, hyperparams, metrics, durasi per trial
- record rekomendasi: kenapa menang (nilai metrik, margin vs runner-up, tie-breaker)
- `POST /automl-searches/{id}/register` → kandidat via P-044; gate P-051 tetap berlaku
- FE: halaman search (submit + budget form), progress, leaderboard, register
Out:
- auto-promote tanpa manusia (register saja; promote tetap flow registry)

## Tasks
- [ ] API leaderboard + recommendation record
- [ ] register trial pilihan (rekomendasi atau manual)
- [ ] FE pages (reuse DataTable/StatusBadge/ConfirmDialog; `pnpm api:gen`)
- [ ] tests

## Acceptance Criteria
- [ ] rekomendasi selalu punya rationale, bukan cuma "terbaik"
- [ ] register → evaluate → publish jalur existing, gate tidak dilewati
- [ ] user bisa register trial non-rekomendasi

## Notes
Kandidat AutoML = kandidat biasa setelah register; tidak ada jalur promosi khusus.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
