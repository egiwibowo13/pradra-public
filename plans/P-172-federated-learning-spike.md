# P-172 — Federated Learning Design Spike

- Milestone: M14
- Status: Deferred
- Dependencies: P-170, P-040
- Doc Ref: docs/future/04-ai-marketplace.md
- Started: -
- Finished: -

## Goal
Design spike (bukan build): validasi kelayakan federated training task — training pindah ke data, hanya model update yang kembali.

## Scope
In:
- desain: federated task sebagai tipe listing; partisipasi opt-in via trust machinery marketplace
- studi: secure aggregation, validasi update (anti poisoning), privacy accounting (kebocoran via gradien)
- prototype lokal: 2-3 "org" simulasi, agregasi sederhana, model hasil agregasi masuk gate P-051 sebagai kandidat biasa
- output: dokumen keputusan go/no-go + arsitektur bila go
Out:
- implementasi production
- komitmen scope/tanggal

## Tasks
- [ ] survey pendekatan (FedAvg dkk) + threat model
- [ ] prototype agregasi lokal di training runtime
- [ ] uji: partisipan jahat terdeteksi/terbatas dampaknya?
- [ ] dokumen keputusan

## Acceptance Criteria
- [ ] dokumen keputusan menjawab: aman? layak? apa prasyaratnya?
- [ ] model agregat diperlakukan kandidat biasa (gate tidak dilewati) di prototype

## Notes
Bagian tersulit Stage 5 — spike dulu sebelum plan build apapun.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
