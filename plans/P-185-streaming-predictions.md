# P-185 — Real-Time Streaming Predictions

- Milestone: M15
- Status: Deferred
- Dependencies: P-081, P-062
- Doc Ref: docs/future/08-other-ideas.md
- Started: -
- Finished: -

## Goal
Prediksi atas stream (NATS subject in → subject out) sebagai continuous micro-batch lewat jalur scoring chunked P-081.

## Scope
In:
- streaming binding: input subject + deployed capability + output subject
- validasi kontrak per message; invalid → dead-letter subject dengan error envelope, tidak pernah drop diam-diam
- transisi versi model eksplisit: stream long-lived BOLEH pindah ke versi baru (beda dengan snapshot beku batch) — event transisi di-log di output subject
- `reference_time` = waktu message (rule live-serving P-088, bukan freeze batch)
- semantik delivery: at-least-once + konsumen idempotent, dinyatakan terang-terangan
Out:
- Kafka sebagai sumber (NATS dulu; Kafka = alternatif future stack)
- exactly-once

## Tasks
- [ ] binding CRUD + lifecycle (running/paused/stopped)
- [ ] consumer loop → micro-batch → `/predict-batch` runtime (assert count == rows, rule P-081)
- [ ] dead-letter + metrik
- [ ] event transisi versi model
- [ ] backpressure/lag monitoring
- [ ] tests

## Acceptance Criteria
- [ ] message invalid ke dead-letter dengan alasan terstruktur
- [ ] pindah versi model tercatat sebagai event, tidak diam-diam
- [ ] lag terlihat di monitoring; binding stopped tidak kehilangan message (durable consumer)

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
