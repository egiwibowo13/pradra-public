# P-131 — AutoML Feature Auto-Selection

- Milestone: M10
- Status: Deferred
- Dependencies: P-130, P-033, P-034
- Doc Ref: docs/future/01-automl.md
- Started: -
- Finished: -

## Goal
Seleksi fitur otomatis (statistik + importance dari trial awal) yang hasilnya termaterialisasi sebagai feature set version normal.

## Scope
In:
- filter statistik: variance, korelasi dengan target
- importance-based pruning dari trial awal search
- output = feature set version biasa (reviewable, versioned, identik train/serve)
- user bisa lihat & override seleksi sebelum promote
Out:
- deep feature synthesis / fitur generatif
- perubahan grammar transform (P-088 tetap whitelist-only)

## Tasks
- [ ] filter statistik di training runtime
- [ ] pruning berbasis importance antar-trial
- [ ] materialisasi subset → feature set version + lineage `search_id`
- [ ] API lihat/override seleksi
- [ ] tests

## Acceptance Criteria
- [ ] kandidat hasil seleksi serve dengan definisi fitur identik training (no skew path)
- [ ] seleksi bisa di-override manual sebelum register

## Notes
Jalan pintas "subset hanya di memori training" dilarang — sumber training-serving skew.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
