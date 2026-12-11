# P-123 — Multi-Cloud Certification & Data Residency

- Milestone: M9
- Status: Deferred
- Dependencies: P-080
- Doc Ref: docs/future/07-multi-cloud.md, docs/26-deployment-architecture.md
- Started: -
- Finished: -

## Goal
Sertifikasi chart P-080 per provider (AWS/GCP/Azure/on-prem) + residency data per org via model cell.

## Scope
In:
- values file per provider (`values-aws.yaml` dst); satu pipeline GitOps untuk semua
- conformance suite: presigned URL round-trip, multipart, ekstensi Postgres, NATS reconnect — jalan terjadwal di CI
- storage adapter seam untuk Azure Blob (atau MinIO gateway)
- residency: org di-pin ke cell (region+provider) saat provisioning; global directory routing login
- backup/restore drill per cell sebagai syarat sertifikasi
Out:
- kode provider-specific di `internal/` (rule: grep SDK provider = kosong)
- satu control plane lintas region (cell-based saja)

## Tasks
- [ ] values per provider + dokumentasi bootstrap per cloud
- [ ] conformance suite + CI schedule
- [ ] adapter/gateway Azure Blob
- [ ] cell directory + org pinning
- [ ] restore drill terdokumentasi
- [ ] tests

## Acceptance Criteria
- [ ] conformance suite hijau di ≥1 cloud publik + on-prem MinIO
- [ ] org ter-pin cell; data & bucket tidak pernah lintas cell
- [ ] grep SDK provider di internal/ kosong (dicek CI)

## Notes
"Supported" = suite lulus, bukan pernah dicoba. Mulai 1 cloud + on-prem; tambah by demand.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
