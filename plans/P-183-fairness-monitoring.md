# P-183 — Bias & Fairness Monitoring

- Milestone: M15
- Status: Deferred
- Dependencies: P-082, P-072, P-181
- Doc Ref: docs/future/08-other-ideas.md
- Started: -
- Finished: -

## Goal
Tracking fairness per segmen berjalan terus — template mesin drift P-082 (scheduled run, gauges, alert rules, `skipped`-never-good-score).

## Scope
In:
- deklarasi atribut segmen/sensitif per capability (harus contract field / kolom dataset)
- fairness run: metrik per segmen (selection rate, error-rate parity) — pakai label P-181 bila ada, distribusi prediksi bila tidak
- threshold di alert rules (P-072); pelanggaran → alert manusia — platform menampilkan disparitas, manusia menilai
- proteksi: atribut sensitif access-controlled, tidak di log, count segmen < minimum di-suppress (stabilitas + anti re-identifikasi)
Out:
- mitigasi bias otomatis (reweighting dll)

## Tasks
- [ ] deklarasi atribut + access control
- [ ] fairness runner + tabel runs (pola drift_runs)
- [ ] gauges + alert rules
- [ ] suppression minimum group size
- [ ] FE section di monitoring
- [ ] tests

## Acceptance Criteria
- [ ] segmen kecil tampil suppressed, tidak pernah angka tidak stabil
- [ ] evidence kurang = `skipped`, bukan skor baik
- [ ] atribut sensitif tidak muncul di log/audit

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
