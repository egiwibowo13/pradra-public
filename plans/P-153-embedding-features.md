# P-153 — Embedding-as-Feature (Hybrid Pattern 2)

- Milestone: M12
- Status: Deferred
- Dependencies: P-140, P-143, P-122, P-034, P-082
- Doc Ref: docs/future/09-llm-ml-hybrid.md
- Started: -
- Finished: -

## Goal
Kolom teks dataset → embedding → fitur model klasik, dengan model embedding di-pin di lineage feature set (disiplin P-088 verbatim).

## Scope
In:
- transform kind baru `embedding` — out-of-process (runtime/plugin P-122), BUKAN ekstensi grammar `expr.go`
- pin model embedding eksak di transform lineage feature set version; serving replay versi sama
- upgrade model embedding = feature set version baru + retrain, dipaksa struktural; mismatch pin gagal saat deployment start (gate pola P-089)
- materialisasi: batch, cache by content hash, budget (P-145)
- drift: ringkasan skalar (distance-to-centroid, norm distribution) via mesin P-082, rule `skipped`-never-zero tetap
Out:
- PSI per dimensi embedding (noise)
- embedding on-the-fly tanpa pin

## Tasks
- [ ] transform kind embedding di Go + mirror `transforms.py` (aturan §6.2: dua sisi harus sepakat)
- [ ] pin + validasi dimensi di skema feature set
- [ ] gate deployment start untuk pin mismatch
- [ ] cache content-hash + batch embed saat materialisasi
- [ ] drift skalar untuk fitur embedding
- [ ] tests (termasuk: serving dengan model embedding beda versi → ditolak)

## Acceptance Criteria
- [ ] nilai fitur embedding identik train vs serve untuk input sama (uji e2e)
- [ ] upgrade embedding model tidak mungkin tanpa version+retrain baru
- [ ] biaya materialisasi terukur & terbudget

## Notes
Pola hybrid dengan tepi skew paling tajam — pin adalah intinya, jangan "diperbaiki".

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
