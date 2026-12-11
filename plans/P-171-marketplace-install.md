# P-171 — Marketplace Install, Licensing & Reviews

- Milestone: M14
- Status: Deferred
- Dependencies: P-170, P-051
- Doc Ref: docs/future/04-ai-marketplace.md
- Started: -
- Finished: -

## Goal
Instantiate listing ke workspace konsumen sebagai objek platform normal, license acceptance tercatat, rating per listing version.

## Scope
In:
- `POST /marketplace/listings/{id}/install` (202; copy artifact long-running) → objek normal dengan `source_listing_id`
- license acceptance tercatat: accepted_by, listing version, hash terms
- shared model tetap lewat gate P-051 milik KONSUMEN sebelum deploy — starting point, bukan pre-approved
- update opt-in: version baru → notifikasi, konsumen pilih re-instantiate; producer tidak bisa push
- rating/review per listing version, hanya dari org yang install
- FE: browse/search, detail listing, install flow, review
Out:
- pembayaran/monetisasi

## Tasks
- [ ] install pipeline per tipe asset (copy, remap ID, lineage)
- [ ] record license acceptance + audit
- [ ] notifikasi version baru
- [ ] rating/review API + moderasi dasar
- [ ] FE pages
- [ ] tests

## Acceptance Criteria
- [ ] hasil install berperilaku persis objek buatan sendiri (lifecycle penuh)
- [ ] shared model tidak bisa deploy di konsumen tanpa lolos acceptance criteria konsumen
- [ ] install tanpa accept license → ditolak

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
