# P-170 — Marketplace Listings & Publish Review

- Milestone: M14
- Status: Deferred
- Dependencies: P-120, P-052, P-015
- Doc Ref: docs/future/04-ai-marketplace.md
- Started: -
- Finished: -

## Goal
Modul marketplace: publish solution/capability template & shared model sebagai listing versioned immutable, dengan review sebelum visible.

## Scope
In:
- tabel listings + listing_versions (snapshot immutable; edit producer ≠ mutasi listing)
- asset: solution template, capability template, shared model (artifact+contract+eval report+lineage statistik — DATA TIDAK PERNAH ikut)
- publish = aksi permissioned org admin; review sebelum visible: kontrak lengkap, tanpa secret/PII, license terpasang, shared model wajib eval report
- artifact shared model di-copy ke storage prefix milik marketplace saat publish
- certified tier (review manusia) untuk visibilitas global
Out:
- install/instantiate (P-171), rating (P-171)
- federated learning (P-172)

## Tasks
- [ ] skema DB + modul marketplace
- [ ] snapshot builder per tipe asset
- [ ] pipeline review + checklist otomatis (scan secret/PII)
- [ ] copy artifact + storage prefix terpisah
- [ ] API listings + search (pg_trgm)
- [ ] tests

## Acceptance Criteria
- [ ] listing tidak pernah berisi/menunjuk data training
- [ ] producer hapus model sumber → listing & konsumen tidak rusak
- [ ] listing belum lolos review tidak visible di luar org producer

## Notes
Surface cross-tenant pertama yang disengaja — modul sendiri, jangan melonggarkan scoping existing.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
