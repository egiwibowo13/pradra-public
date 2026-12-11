# P-152 — Extraction Front-End Composition (Hybrid Pattern 1)

- Milestone: M12
- Status: Deferred
- Dependencies: P-141, P-142, P-121
- Doc Ref: docs/future/09-llm-ml-hybrid.md
- Started: -
- Finished: -

## Goal
Komposisi extraction (LLM) → prediksi (ML) sebagai workflow dua step dengan cross-check kontrak save-time dan golden set end-to-end.

## Scope
In:
- cross-check kontrak: output extraction ⊇ input ML (nama, tipe, required, kanonikalisasi temporal via `internal/pkg/temporal`) saat komposisi disimpan
- kontrak berubah → komposisi `invalid`, tolak run baru
- field gagal ekstrak = null eksplisit, di-handle rules required/nullable kontrak ML
- routing confidence rendah → approval step (P-121) untuk flow konsekuensial
- lineage: prediction history ML merujuk run extraction
- golden set end-to-end per komposisi (input mentah → output final) di evaluation
Out:
- engine workflow sendiri — pakai P-121

## Tasks
- [ ] validator cross-check kontrak antar capability
- [ ] template komposisi extraction→predict di workflow
- [ ] lineage antar step di history
- [ ] golden set end-to-end runner
- [ ] promosi salah satu stage → re-check komposisi + flag workflow dependent (pola P-083: re-check, jangan percaya hasil tersimpan)
- [ ] tests

## Acceptance Criteria
- [ ] kontrak tidak cocok gagal saat save, bukan row-by-row di production
- [ ] halusinasi field tipe salah → error terstruktur sebelum sentuh model ML
- [ ] dua stage lolos sendiri tapi komposisi gagal golden set e2e → tidak bisa production

## Notes
Confidence extraction ≠ kalibrasi — jangan dipakai sebagai probabilitas di downstream.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
