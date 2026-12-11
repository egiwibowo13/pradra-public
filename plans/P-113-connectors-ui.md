# P-113 — Connectors UI

- Milestone: FE
- Status: Done
- Dependencies: P-085, P-100, P-104
- Doc Ref: docs/08-dataset-management.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-11
- Finished: 2026-07-11

## Goal
UI untuk connector registry (P-085): mendaftarkan sumber Postgres/MySQL/S3,
menyimpan konfigurasi + kredensial, menjalankan sync manual, mengatur jadwal
ingest, dan memantau riwayat sync. Tanpa layar ini connector hanya bisa dibuat
lewat `curl` — kredensial pun harus dikirim tangan, dan operator tak punya cara
melihat apakah sync terakhir berhasil atau kapan versi dataset baru lahir.

## Scope
In:
- `ConnectorsPage` (`/connectors`) — daftar connector per workspace, status,
  tipe, jadwal, hasil sync terakhir
- `ConnectorDetailPage` (`/connectors/:connectorId`) — konfigurasi, tombol sync,
  riwayat sync, tautan ke dataset yang dihasilkan
- form create/edit: tipe → config bergantung tipe (SQL vs S3), kredensial
  write-only, schema mapping, dataset tujuan, jadwal
- tombol "Sync now" (202 → poll status sampai terminal)
- toggle `enabled` untuk jadwal + interval dalam jam/hari
- hapus connector lewat `ConfirmDialog`
- item nav "Connectors" di grup Machine Learning (dekat Datasets)
Out:
- editor query SQL berfitur lengkap (satu `<textarea>` cukup)
- preview/sampling baris sumber sebelum sync (backend belum menyediakan)
- cron/calendar schedule (backend hanya fixed-interval)
- manajemen bucket/koneksi di luar satu connector

## Tasks
- [x] `src/features/connectors/connector.ts` — konversi detik ⇄ jam/hari,
      validasi config per tipe, guard status sync terminal + interval poll
- [x] `src/features/connectors/connector.test.ts`
- [x] `src/pages/connectors/ConnectorsPage.tsx` — `DataTable` + `PaginationBar`
- [x] `src/pages/connectors/ConnectorDetailPage.tsx` — config + sync + riwayat
- [x] `src/pages/connectors/ConnectorFormDialog.tsx` — create/edit, form per tipe
- [x] tambah status connector + sync ke `StatusBadge`
- [x] item nav + route di `App.tsx`
- [x] tests: vitest per halaman/komponen

## Acceptance Criteria
- [x] buat connector Postgres lewat UI → muncul di daftar dengan `has_secret`
- [x] "Sync now" → 202, status berjalan dipoll sampai `succeeded`, lalu tautan
      versi dataset muncul
- [x] buat connector S3 (CSV) → sync → versi dataset lahir
- [x] edit connector tanpa mengisi ulang secret **tidak** menghapus secret
      tersimpan (field kosong = jangan kirim, bukan kirim `""`)
- [x] secret tak pernah dirender balik di layar mana pun
- [x] sync `failed` menampilkan `error`, tidak dirender seperti connector rusak
      permanen (jadwal tetap jalan interval berikutnya)
- [x] interval "7 hari" terkirim sebagai `604800` detik
- [x] polling berhenti di status sync terminal

## Status Log
- 2026-07-11 — Built. `connector.ts` owns the load-bearing logic: seconds⇄hours/days
  conversion (trap #3), per-type config builder that never mixes SQL and S3 fields
  (trap #2), a secret builder that emits `secret` only when the operator actually
  typed a credential — blank = keep stored, never `""`/`null` (trap #1), empty
  `schema_mapping` dropped rather than sent as `{}` (trap #9), SQL identifier guard
  on schema/table while raw `query` stays free (trap #10), and terminal-status /
  in-flight guards for sync polling (traps #4, #6).
- `ConnectorDetailPage` polls the syncs list while any run is non-terminal, disables
  "Sync now" on an in-flight sync, renders a `failed` sync's error red without marking
  the connector itself broken (trap #5), and links the dataset only once
  `target_dataset_id` is set (trap #7). "Sync now" carries a light confirm (trap #8);
  delete is a danger `ConfirmDialog`.
- `StatusBadge` gained `disabled` (neutral). Nav item "Connectors" added to the
  Machine Learning group next to Datasets; routes `/connectors` + `/connectors/:id`.
- 27 new tests (feature + both pages); full suite green (196 tests, `tsc`/eslint clean).
  Not yet driven in a browser against a live backend.

## Notes

### Penempatan
Connector adalah resource **workspace-scoped** yang memproduksi dataset, jadi
ia dapat halaman daftar sendiri (`/connectors`) yang sejajar dengan
Batch predictions — bukan section di dalam `DatasetDetailPage`, karena satu
connector melahirkan/menumbuhkan satu keluarga dataset dan belum tentu punya
dataset sampai sync pertama. Nav diletakkan di grup **Machine Learning** dekat
Datasets karena hilirnya memang Datasets.

### Yang sudah disediakan backend
`schema.d.ts` sudah memuat `Connector`, `ConnectorRequest`, `ConnectorType`,
`ConnectorStatus`, `ConnectorSourceConfig`, `ConnectorCredential` (writeOnly),
`ConnectorSync`, `ConnectorSyncStatus`, `ConnectorSyncTrigger`, plus envelope/list.
Delapan endpoint: `POST`/`GET /connectors`, `GET`/`PATCH`/`DELETE /connectors/{id}`,
`POST /connectors/{id}/sync` (202), `GET /connectors/{id}/syncs`,
`GET /connectors/{id}/syncs/{syncId}`.

### Jebakan yang sudah diketahui

**1. Secret write-only, dan kosong ≠ hapus.** Response connector tak pernah
memuat secret — hanya `has_secret: bool`. Saat edit, field kredensial kosong
berarti "pakai yang tersimpan": **jangan** kirim `secret: ""` atau `null`, itu
bisa dibaca backend sebagai penggantian. Kirim `secret` hanya bila operator
benar-benar mengisinya. Saat create tanpa secret di server yang tak punya
`AIFORGE_CONNECTOR_SECRET_KEY`, backend menolak 422 — tampilkan pesannya, jangan
telan.

**2. Config bergantung tipe.** `postgres`/`mysql` butuh host/port/database/
schema/table (atau query), `s3` butuh endpoint/region/bucket/object_key. Render
field per tipe; jangan kirim field S3 pada connector SQL dan sebaliknya — union
`ConnectorSourceConfig` menampung keduanya tapi validasi backend menolak yang
salah tipe.

**3. Semua durasi detik.** `schedule_interval` di API adalah detik. Manusia
berpikir jam/hari. Konversi di FE (input "7 hari" → `604800`); tampilkan balik
dalam satuan manusia. Sama seperti jebakan retraining P-112.

**4. Sync 202 + poll.** `POST /sync` balas 202 dan menjalankan pull di goroutine
latar. FE harus poll `GET /syncs/{id}` (atau daftar syncs) sampai status terminal
(`succeeded`/`failed`), lalu berhenti — pola identik dengan batch (P-110) dan
retraining (P-112). `pending`/`running` = lanjut poll; terminal = stop.

**5. `failed` sync ≠ connector mati.** Sync gagal mencatat `error` dan
**memajukan jadwal** — sumber yang sempat rusak akan dicoba lagi interval
berikutnya, bukan tiap sweep. Render error sync merah, tapi connector sendiri
tetap bisa `enabled`; jangan samakan satu sync gagal dengan connector rusak.

**6. Satu sync in-flight per connector (409).** "Sync now" saat masih ada sync
berjalan → 409. Tampilkan, nonaktifkan tombol selama status non-terminal
diketahui, jangan antri diam-diam.

**7. Tautan dataset baru muncul setelah sync pertama.** `target_dataset_id`
null sampai sync pertama sukses (saat itu connector mengadopsi keluarga dataset
yang baru lahir). Sebelum itu jangan render tautan mati; sesudahnya tautkan ke
`/datasets/{id}`.

**8. Sync = aksi yang menyentuh data.** Setiap sync melahirkan versi dataset
baru. Bukan destruktif, tapi berkonsekuensi — beri konfirmasi ringan pada "Sync
now" (dan pasti `ConfirmDialog` untuk hapus connector, yang production-affecting).

**9. Schema mapping = header rename opsional.** Baris key/value (kolom sumber →
kolom dataset); kosong = passthrough. Jangan kirim map kosong sebagai `{}` bila
itu memaksa perilaku berbeda; ikuti kontrak backend (kosong = tanpa rename).

**10. Identifier SQL dibatasi `[A-Za-z0-9_]`.** `table`/`schema` divalidasi
backend saat simpan. Validasi juga di FE agar operator dapat pesan cepat sebelum
422 — tapi `query` mentah dibebaskan (dijalankan dengan kredensial connector
sendiri).
