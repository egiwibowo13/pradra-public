# P-111 — Drift Monitoring UI

- Milestone: FE
- Status: Done
- Dependencies: P-082, P-100, P-107, P-108
- Doc Ref: docs/16-monitoring.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Menampilkan hasil drift detection (P-082) di UI: skor terakhir per deployment,
PSI per fitur, riwayat run, dan tombol evaluasi manual. Tanpa ini, satu-satunya
cara melihat drift adalah `curl` atau query Postgres — padahal drift adalah
sinyal yang paling butuh dibaca manusia sebelum retraining (P-112) bertindak
atasnya.

## Scope
In:
- `DriftSection` di `DeploymentDetailPage` (sejajar `MonitoringSection`)
- ringkasan run terakhir: `dataset_drift_score`, severity, `sample_count`, waktu
- tabel PSI per fitur (`features[]`), diurutkan PSI menurun
- model drift (`prediction_drift_score`) sebagai metrik terpisah
- tombol "Evaluate drift now" → `POST /deployments/{id}/drift-runs`
- riwayat run (`GET /deployments/{id}/drift-runs`) dengan pagination
Out:
- chart time-series PSI antar-run (butuh agregasi; run bersifat sparse/hourly)
- konfigurasi threshold dari UI (threshold hidup di `alert-rules.yml`, bukan DB)
- drilldown distribusi bin baseline vs live (baseline tidak diekspos lewat API)
- kolom drift di halaman `/monitoring` (tunda sampai ada kebutuhan nyata)

## Tasks
- [x] `src/features/drift/run.ts` — helper severity/format + guard status
- [x] `src/pages/deployments/DriftSection.tsx` — ringkasan + tabel fitur + trigger
- [x] ~~`DriftRunsTable.tsx`~~ — riwayat cukup jadi tabel di dalam `DriftSection`; file terpisah hanya menambah indireksi
- [x] tambah status `skipped` ke `StatusBadge`
- [x] embed `DriftSection` di `DeploymentDetailPage`
- [x] tests: vitest, mirror pola `MonitoringSection.test.tsx`

## Acceptance Criteria
- [x] deployment dengan drift tinggi → severity `high` merah + fitur terburuk di puncak tabel
- [x] deployment tanpa run → "belum dievaluasi", bukan "tidak ada drift"
- [x] run `skipped` → ditampilkan sebagai "bukti tidak cukup", **bukan** skor 0/hijau
- [x] capability tanpa target column → model drift "tidak diukur", bukan 0
- [x] tanpa object storage (503) → pesan "drift detection tidak dikonfigurasi", bukan error
- [x] "Evaluate now" → run baru muncul di riwayat tanpa reload manual

## Notes

### Penempatan
Section di `DeploymentDetailPage`, bukan halaman baru. Drift dinilai **per
deployment** (baseline terikat ke model yang dilayani), jadi tempatnya di sebelah
`MonitoringSection` yang sudah menampilkan latency/error rate deployment yang
sama. Halaman `/monitoring` global sengaja tidak disentuh: menampilkan drift
lintas deployment butuh endpoint agregat yang belum ada, dan menambahnya adalah
perluasan scope backend.

### Yang sudah disediakan backend
`schema.d.ts` sudah memuat `DriftRun`, `FeatureDrift`, `DriftSeverity`,
`DriftRunStatus`, `DriftRunEnvelope`, `DriftRunList` (regenerasi sudah dilakukan).
Jangan tulis tipe tangan. Tiga endpoint: `GET /deployments/{id}/drift` (run
terakhir), `GET /deployments/{id}/drift-runs` (riwayat), `POST
/deployments/{id}/drift-runs` (evaluasi sekarang).

### Delapan jebakan yang sudah diketahui

**1. `skipped` bukan "tidak ada drift".** Ini jebakan paling berbahaya di plan
ini. Run `skipped` berarti jendela waktu tidak punya cukup prediksi sukses
(default <100) untuk dibandingkan — backend sengaja **tidak** menulis skor, dan
sengaja **menghapus** gauge Prometheus-nya, supaya tidak ada yang mengklaim
"aman" tanpa bukti. `dataset_drift_score` pada run `skipped` bernilai `0` di JSON
karena kolomnya `NOT NULL DEFAULT 0`, bukan karena drift-nya nol. UI yang
merender angka itu apa adanya (0.00, hijau) membalikkan makna yang justru dibuat
jujur di backend. Render sebagai "Bukti tidak cukup (N sampel)" dan sembunyikan
skornya.

**2. `GET /deployments/{id}/drift` membalas 404 kalau belum pernah dievaluasi.**
Itu bukan error — bedanya "belum pernah dinilai" vs "dinilai, tidak drift" adalah
inti P-082. Tangani 404 sebagai state kosong dengan ajakan "Evaluate drift now",
jangan lempar ke error boundary.

**3. `prediction_drift_score` nullable.** `null` = capability tidak punya target
column (unsupervised), atau terlalu sedikit sampel yang membawa prediksi. Bukan
0. Tampilkan "tidak diukur" dengan penjelasan, jangan `?? 0`.

**4. `dataset_drift_score` adalah MAX PSI antar fitur, bukan rata-rata.** Beri
label eksplisit ("skor fitur terburuk"), karena pembaca akan mengira itu rata-rata
dan menyimpulkan "cuma satu fitur yang jelek, keseluruhan aman" — padahal justru
sebaliknya yang dimaksud desainnya.

**5. PSI tidak terbatas di [0,1].** Nilai nyata yang terukur end-to-end pada
P-082: `26.53`. Jangan render sebagai persentase, progress bar, atau gauge 0–100.
Angka desimal + severity badge saja.

**6. `POST /drift-runs` sinkron dan membalas 201, bukan 202.** Kerjanya terbatas
(satu baca baseline yang sudah di-cache + satu jendela history), jadi tidak ada
job id dan tidak perlu polling. Tapi **run pertama untuk sebuah model membangun
baseline dengan membaca CSV training** — bisa beberapa detik untuk dataset besar.
Beri state loading pada tombolnya; jangan pasang timeout pendek.

**7. 503 = tidak dikonfigurasi, bukan gagal.** Tanpa object storage, drift service
tidak bisa membaca CSV training. Pakai pola `QueryResult` yang sudah ada di
`MonitoringSection.tsx` (`{kind:'ok'|'unavailable'|'error'}`) — jangan bikin pola
baru.

**8. Severity ≠ status.** `severity` (low/medium/high) dan `status`
(succeeded/skipped/failed) adalah dua sumbu berbeda. Sebuah run bisa `succeeded`
+ `high`. `StatusBadge` memetakan status; severity butuh pewarnaannya sendiri:
`high` merah, `medium` amber, `low` hijau. Jangan salurkan severity ke
`StatusBadge`.

### StatusBadge
`skipped` belum ada di `statusClasses` (`web/src/components/ui/StatusBadge.tsx`)
dan akan jatuh ke fallback abu-abu — yang kebetulan benar secara warna, tapi
tambahkan eksplisit agar niatnya terbaca. `succeeded`/`failed` sudah terpetakan.

Catatan utang teknis: `StatusBadge` masih memakai `slate-*` hardcoded, sementara
`web/DESIGN.md` menuntut token semantik. Jangan perluas hardcoding itu di kode
baru; kalau menyentuh file itu, konversi barisnya sekalian.

### Polling
Tidak perlu. Drift dinilai per jam oleh sweep backend; UI cukup `useQuery` biasa
plus invalidasi setelah "Evaluate now". Jangan pasang `refetchInterval` — itu
memoles data yang berubah sejam sekali dan hanya membebani API.

### Reuse
`DataTable` + `PaginationBar` untuk riwayat dan tabel fitur, `StatusBadge` untuk
status run. Tidak ada aksi destruktif di sini, jadi `ConfirmDialog` tidak dipakai.

### Yang berubah dari rencana

- `DriftRunsTable.tsx` tidak dibuat. Riwayatnya satu `DataTable` di dalam
  `DriftSection`; file terpisah hanya menambah indireksi tanpa reuse.
- Header kolom skor di tabel riwayat memakai teks berbeda dari label stat tile
  ("Drift score (max PSI)" vs "Worst-feature drift (PSI)"). Awalnya keduanya
  memakai konstanta yang sama, dan tes tidak bisa membedakan keduanya —
  ambiguitas di tes menandakan ambiguitas di UI.
- Grup `neutral` di `StatusBadge` dikonversi dari `slate-*` hardcoded ke token
  semantik (`bg-muted text-muted-foreground`) karena barisnya memang disentuh,
  sesuai catatan utang teknis di plan ini. Grup lain masih berutang.

### Verifikasi

Kontrak diperiksa terhadap backend hidup, bukan hanya terhadap fixture tangan:
`POST /drift-runs` nyata membalas `201` dengan `dataset_drift_score: 26.532358`,
`severity: high`, `features[0] = {age, numeric, psi 12.433856}`, dan
**`prediction_drift_score` tidak ada di body** (capability tanpa target column) —
persis jalur "Not measured". Deployment berisi 5 prediksi membalas
`status: skipped, dataset_drift_score: 0, severity: low` — payload yang, kalau
dirender apa adanya, berbunyi "0.0000 / low / hijau". Envelope daftar memang
`{data, page:{number,size,total_pages,total_items}}`, dan `GET /drift` pada
deployment yang belum pernah dinilai membalas `404 NOT_FOUND`.

Jebakan `skipped` di-mutation-test: mengubah `hasScores` agar menerima `skipped`
membuat 5 tes gagal (2 unit, 3 komponen). Tes yang tidak bisa gagal bukan tes.

Belum diverifikasi visual di browser. Rantai render sudah dibuktikan lewat tes
komponen dengan `fetch` di-stub oleh payload yang identik dengan payload backend
hidup di atas, tapi tata letak dan warna belum dilihat mata.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | `features/drift/run.ts` + `pages/deployments/DriftSection.tsx`, `skipped` ditambahkan ke `StatusBadge` (grup neutral sekalian dikonversi ke token semantik), embed di `DeploymentDetailPage` di bawah `MonitoringSection`. Tanpa `refetchInterval`: sweep backend hanya sejam sekali. |
| 2026-07-10 | Done | 20 tes vitest baru (12 helper, 8 komponen). Suite penuh 132/132 hijau, `tsc --noEmit` bersih, `pnpm lint` 0 error (3 warning lama), `pnpm build` bersih. Bentuk respons diverifikasi terhadap backend hidup + Postgres + MinIO, termasuk payload `skipped` yang membawa `dataset_drift_score: 0`. |
