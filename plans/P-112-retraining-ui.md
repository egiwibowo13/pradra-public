# P-112 — Retraining UI

- Milestone: FE
- Status: Done
- Dependencies: P-083, P-100, P-103
- Doc Ref: docs/17-retraining.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
UI untuk retraining policy dan retraining run (P-083): mengatur trigger dan
safety control per capability, memantau run, serta menyetujui atau menolak
kandidat yang menunggu persetujuan. Tanpa layar approval, `approval_mode:
approval_required` — yang merupakan **default** — tidak bisa dijalankan sama
sekali dari produk; satu-satunya jalan adalah `curl`.

## Scope
In:
- `RetrainingSection` di `CapabilityDetailPage` (policy melekat ke capability)
- form policy: enable, schedule, drift trigger + threshold, cooldown, budget,
  approval mode
- tombol "Retrain now" (+ opsi `force` melewati cooldown)
- riwayat run dengan status, trigger, dan alasan
- approve / reject kandidat `awaiting_approval`, keduanya lewat `ConfirmDialog`
- panel keputusan: hasil `acceptance_check` + `reason` (perbandingan vs model aktif)
Out:
- cron / calendar schedule (backend hanya fixed-interval)
- konfigurasi notifikasi (notifier backend masih logger)
- rollback dari layar ini (sudah ada di Model Registry)
- chart metrik kandidat vs aktif antar waktu

## Tasks
- [x] `src/features/retraining/policy.ts` — konversi satuan detik ⇄ jam/hari + validasi
- [x] `src/features/retraining/run.ts` — guard status terminal, label alasan
- [x] `src/pages/solutions/RetrainingSection.tsx` — policy form + trigger + riwayat
- [x] ~~`RetrainingRunsTable.tsx`~~ — riwayat cukup satu `DataTable` di dalam section
- [x] `src/pages/solutions/ApproveRunDialog.tsx` — dialog sendiri, bukan `ConfirmDialog`
- [x] tambah enam status ke `StatusBadge`
- [x] tests: vitest per komponen

## Acceptance Criteria
- [x] policy tersimpan; cooldown di bawah batas ditolak di FE sebelum 422
- [x] `max_auto_promotions: 0` terkirim sebagai `0`, bukan hilang dari body
- [x] "Retrain now" saat cooldown aktif → 409 ditampilkan + tawaran `force`
- [x] run `awaiting_approval` menonjol; approve → status `promoted`
- [x] approve menampilkan `acceptance_check` dan `reason` sebelum konfirmasi
- [x] run `rejected` tidak dirender merah seperti `failed`
- [x] polling berhenti di status terminal **dan** di `awaiting_approval`

## Notes

### Penempatan
`CapabilityDetailPage`, karena `retraining_policies` unik per `capability_id`,
dan halaman itu sudah menjadi tempat `acceptance_criteria` diedit — gate yang
sama yang dipakai retraining. Menaruhnya di halaman Deployments akan memisahkan
policy dari kriteria yang menentukan nasibnya.

### Yang sudah disediakan backend
`schema.d.ts` memuat `RetrainingPolicy`, `RetrainingPolicyRequest`,
`RetrainingRun`, `RetrainingRunStatus`, `RetrainingTrigger`,
`RetrainingApprovalMode`, plus `AcceptanceCheck` yang sudah dipakai halaman
capability. Enam endpoint: GET/PUT/DELETE `/capabilities/{id}/retraining-policy`,
GET/POST `/capabilities/{id}/retraining-runs`, GET `/retraining-runs/{id}`,
POST `/retraining-runs/{id}/approve` dan `/reject`.

### Sepuluh jebakan yang sudah diketahui

**1. `rejected` bukan `failed`.** Kandidat yang kalah di gate meninggalkan versi
produksi utuh — itu safety control yang bekerja, bukan insiden. Merender
`rejected` merah mengajari pengguna bahwa sistemnya rusak setiap kali ia justru
melindungi mereka. Amber atau netral; merah hanya untuk `failed`.

**2. `max_auto_promotions: 0` bermakna "jangan pernah auto-promote".** Ini persis
bug yang sudah diperbaiki di backend (`0` sempat dibaca sebagai "tidak diisi").
Jangan ulangi di FE: form tidak boleh membuang nilai falsy dari body JSON. Kirim
`0` secara eksplisit; menghilangkannya berarti server memakai default `2`, dan
capability yang dikira aman malah auto-promote dua kali sehari.

**3. Semua durasi adalah detik.** `min_interval_seconds`, `schedule_interval_seconds`.
Manusia berpikir dalam jam dan hari. Konversikan di FE (input "7 hari" → `604800`)
dan tampilkan balik dalam satuan manusiawi; jangan pertontonkan `86400` ke
pengguna. Backend sengaja tidak memakai `time.Duration` karena akan ter-marshal
sebagai nanodetik.

**4. `min_interval_seconds` minimal 60, dan `schedule_enabled` wajib disertai
`schedule_interval_seconds`.** Keduanya divalidasi di FE sebelum submit; 422 dari
server hanya jaring pengaman. Pesan errornya harus menjelaskan *kenapa* — cooldown
nol membuat sinyal drift yang berkedip melatih ulang tanpa henti.

**5. `force` hanya untuk trigger manual.** Backend menolak `force` pada trigger
schedule/drift. UI hanya boleh menampilkannya pada tombol "Retrain now", dan
harus menjelaskan bahwa ini melewati cooldown. Perlakukan sebagai aksi yang
disengaja, bukan checkbox default.

**6. 409 punya tiga sebab berbeda.** Run sedang berjalan, cooldown belum lewat,
atau policy dinonaktifkan (untuk trigger otomatis). Pesan servernya sudah
membedakan ketiganya — tampilkan apa adanya, jangan diseragamkan jadi "gagal".
Untuk cooldown, pesannya memuat sisa waktu.

**7. `awaiting_approval` bukan status terminal, tapi juga tidak bergerak.**
Polling harus berhenti di sana: tidak akan berubah sampai ada manusia yang
menekan tombol. Poll hanya selama `pending`/`training`/`evaluating`. Ini berbeda
dari `BatchSection.tsx:29`, yang berhenti hanya pada status terminal — jangan
salin predikatnya mentah-mentah.

**8. Approve menjalankan ulang acceptance gate.** Kandidat bisa **ditolak saat
approve** kalau laporan evaluasi atau kriteria berubah selama ia menunggu. UI
harus menangani 422 dari `/approve` sebagai hasil yang sah (run jadi `rejected`),
bukan sebagai bug jaringan.

**9. Approve mengubah versi produksi.** Aksi production-affecting → `ConfirmDialog`
wajib (docs/27). Dialognya harus menampilkan `acceptance_check` (rule mana lulus,
nilai aktualnya) dan `reason` (perbandingan terhadap model aktif). Tombol approve
tanpa dasar keputusan hanyalah tombol; owner sedang menandatangani perubahan
produksi.

**10. PUT policy butuh `workspace_id` di body.** Ambil dari `useContextStore`
(`stores/context.ts`, field `workspaceId`), bukan dari form.

### StatusBadge
Enam status baru tidak ada di `statusClasses`: `pending`, `training`,
`evaluating`, `awaiting_approval`, `promoted`, `rejected`. Semua akan jatuh ke
fallback abu-abu. Pemetaan yang dimaksud:
`promoted` hijau; `training`/`evaluating` hijau (sedang berjalan, sejajar
`running`); `awaiting_approval` amber (menunggu tindakan); `rejected` amber atau
netral — **bukan** merah; `pending` netral. `failed`/`cancelled` sudah ada.

Utang teknis yang sama seperti P-111: file itu memakai `slate-*` hardcoded,
sedangkan `web/DESIGN.md` menuntut token semantik. Konversikan barisnya saat
menyentuhnya.

### Polling
`useQuery` + `refetchInterval` yang mati sendiri, mengikuti `healthQuery` di
`DeploymentDetailPage` dan `BatchSection`. Perhatikan jebakan 7: predikat
berhentinya berbeda.

### Reuse
`DataTable`, `PaginationBar`, `StatusBadge`, `ConfirmDialog`. Form policy memakai
React Hook Form + Zod seperti form lain, dengan skema Zod yang menegakkan batas
di jebakan 4 sebelum request dikirim.

### Yang berubah dari rencana

- `ApproveRunDialog` **tidak** memakai `ConfirmDialog`. Komponen itu hanya
  menerima `description: string`, sedangkan owner yang menyetujui perubahan
  produksi harus melihat acceptance check per-rule beserta nilai aktualnya.
  Dialog sendiri di atas Radix, `ConfirmDialog` tetap dipakai untuk reject dan
  untuk konfirmasi `force`.
- `RetrainingRunsTable.tsx` tidak dibuat; riwayatnya satu `DataTable` di dalam
  section, sama seperti keputusan di P-111.
- Jebakan 4 di plan ini (validasi cooldown di FE) ternyata **berlapis tiga**:
  `min={1}` pada input dijalankan browser (dan jsdom) sebelum submit, lalu skema
  Zod, lalu 422 server. Lapisan pertama yang benar-benar ditemui user, jadi itu
  yang diuji di tes komponen; pesan Zod diuji langsung di `policy.test.ts`.

### Dua bug yang ditemukan saat membangun

1. **Form ter-reset diam-diam.** `values` milik react-hook-form dibuat sebagai
   objek baru setiap render, jadi setiap refetch — dan section ini melakukan
   polling saat ada run berjalan — mengembalikan isian user. Diperbaiki dengan
   `useMemo`, plus form tidak dirender sebelum query policy selesai (mengetik
   sebelum data datang tetap tertimpa).
2. **Pesan Zod untuk cooldown adalah kode mati.** Zod melewati `superRefine`
   begitu pemeriksaan tipe dasar gagal, jadi pesan "retrain in a loop" tak pernah
   muncul untuk nilai `0` — nilai yang paling membutuhkannya. Pesan dipindah ke
   `.positive()`; refinement disimpan sebagai backstop.

Selain itu, embed di `CapabilityDetailPage` memecahkan tiga tes lama: stub
`fetch`-nya menjawab semua GET dengan objek capability, termasuk endpoint
retraining yang baru, sehingga daftar run menerima objek alih-alih envelope.
Stub lama diajari endpoint barunya, dan `pollInterval` kini menjaga diri dengan
`Array.isArray` — ia berjalan di dalam `refetchInterval`, tempat sebuah throw
muncul sebagai kegagalan di tes yang tak berhubungan.

### Verifikasi

Kontrak diperiksa terhadap backend hidup: `PUT` dengan `max_auto_promotions: 0`
benar-benar kembali sebagai `0` (lolos `Normalize` backend), `min_interval_seconds`
dan `schedule_interval_seconds` bolak-balik sebagai detik (`86400`, `604800`),
`next_run_at` terisi saat schedule diaktifkan, cooldown `1` detik ditolak `422`
dengan `details[0].field = min_interval_seconds`, `GET` policy yang belum ada
membalas `404`, dan envelope daftar run adalah `{data, page}`.

Dua jebakan di-mutation-test: membuang `0` yang falsy dari body PUT membuat 2 tes
gagal; memasukkan `awaiting_approval` ke daftar status yang di-poll membuat 1 tes
gagal.

Belum diverifikasi visual di browser, dan alur approve → promoted belum
dijalankan melawan pipeline nyata (butuh model aktif hasil training Python).

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | `features/retraining/{policy,run}.ts`, `pages/solutions/{RetrainingSection,ApproveRunDialog}.tsx`, enam status baru di `StatusBadge` (`rejected` amber, bukan merah), embed di `CapabilityDetailPage`. Polling berhenti di `awaiting_approval` — non-terminal tapi tak bergerak tanpa manusia. |
| 2026-07-10 | Done | 37 tes baru (14 policy, 13 run, 10 komponen). Suite penuh 169/169, `tsc` bersih, `pnpm lint` 0 error, `pnpm build` bersih. Kontrak policy diverifikasi ke backend hidup, termasuk `max_auto_promotions: 0` yang bertahan. |
