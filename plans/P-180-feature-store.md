# P-180 — Feature Store

- Milestone: M15
- Status: Deferred
- Dependencies: P-034, P-088
- Doc Ref: docs/future/08-other-ideas.md
- Started: -
- Finished: -

## Goal
Serving fitur online (Redis, lookup by entity) + offline (materialisasi point-in-time-correct) dari satu definisi fitur — generalisasi jaminan konsistensi P-088.

## Scope
In:
- konsep entity first-class (blocker desain — belum ada di platform)
- offline store: formalisasi CSV materialisasi + retrieval point-in-time
- online store: Redis keyed by entity ID, diisi job materialisasi
- jaminan: satu definisi, dua path serving, nilai provably identik
Out:
- definisi fitur terpisah online vs offline — dilarang (recreate skew)

## Tasks
- [ ] desain entity model (butuh keputusan produk dulu)
- [ ] offline retrieval point-in-time
- [ ] online store + populasi + TTL/invalidations
- [ ] uji konsistensi online==offline otomatis
- [ ] tests

## Acceptance Criteria
- [ ] nilai fitur online == offline untuk entity+waktu sama (uji e2e)
- [ ] prediksi bisa lookup fitur by entity ID tanpa kirim raw input penuh

## Notes
Unstaged — mulai hanya setelah entity model diputuskan.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
