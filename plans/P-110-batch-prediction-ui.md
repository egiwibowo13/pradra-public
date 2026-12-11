# P-110 — Batch Prediction UI

- Milestone: FE
- Status: Done
- Dependencies: P-081, P-100, P-107
- Doc Ref: docs/15-prediction-service.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
UI untuk submit, memantau, dan mengunduh hasil batch prediction job. Tanpa ini,
P-081 hanya bisa dipakai lewat `curl` — satu-satunya bagian ML lifecycle yang
tidak punya layar.

## Scope
In:
- halaman `/batch-predictions` (list lintas capability, filter status)
- halaman `/batch-predictions/:jobId` (detail, progress, download)
- section "Batch" di `DeploymentDetailPage` (submit cepat + job terakhir)
- submit dua mode: paste JSON inline, atau upload file `.csv`/`.jsonl`
- cancel job (queued/running) dengan `ConfirmDialog`
- polling status selama job belum terminal
Out:
- form input per-field yang di-generate dari contract capability (paste JSON dulu)
- preview isi file hasil di browser (unduh saja)
- chart/agregat hasil batch
- schedule / recurring batch job (bukan bagian P-081)

## Tasks
- [x] `src/features/batch/submit.ts` — helper submit (JSON + multipart)
- [x] `src/features/batch/job.ts` — status/progress helpers + polling interval
- [x] `src/pages/batch/BatchPredictionsPage.tsx` — list + filter + pagination
- [x] `src/pages/batch/BatchPredictionDetailPage.tsx` — detail + download + cancel
- [x] `src/pages/batch/BatchSubmitDialog.tsx` — dua mode input
- [x] `src/pages/deployments/BatchSection.tsx` — embed di DeploymentDetailPage
- [x] route + nav item di `Sidebar.tsx` (grup Operations)
- [x] tests: vitest per komponen, mirror pola `MonitoringSection.test.tsx`

## Acceptance Criteria
- [x] submit inline JSON → job muncul `queued` → polling → `succeeded`
- [x] submit file CSV → job jalan → hasil terunduh
- [x] job `failed` menampilkan `error` dan tetap menawarkan unduh (file berisi error per baris)
- [x] cancel job `running` → status `cancelled`, tanpa link download
- [x] tanpa deployment aktif → submit ditolak dengan pesan jelas (bukan 500)

## Notes

### Penempatan (diputuskan)
**Halaman sendiri + section di deployment detail**, sesuai rekomendasi.
`/batch-predictions` di grup "Operations" pada `Sidebar.tsx` (sebelah
Deployments/Monitoring), plus `BatchSection` di `DeploymentDetailPage` — sejajar
`MonitoringSection` — untuk submit cepat dan 5 job terakhir capability itu.

### Yang sudah disediakan backend
`openapi/aiforge.yaml` sudah memuat lima endpoint dan skema `BatchPredictionJob`,
`BatchPredictionAccepted`, `BatchPredictionDownload`. `pnpm api:gen` sudah
menaipkan semuanya di `src/api/schema.d.ts` — jangan tulis tipe tangan.

### Submit: multipart tidak nyaman lewat openapi-fetch
Presedennya sudah ada di `src/features/datasets/upload.ts`: `openapi-fetch`
menaipkan body multipart sebagai objek JSON dengan field binary string, jadi
upload dikirim lewat `XMLHttpRequest` + `FormData` langsung dengan bearer token,
sekalian dapat progress. Ikuti pola itu, jangan bikin pendekatan baru. Mode
inline tetap lewat `api.POST` biasa.

Backend menolak `input_key` di body JSON dengan 422 — FE tidak boleh mengirimnya
sama sekali. Object key dibuat server-side; UI tidak pernah melihat atau
menyentuhnya.

### Tiga jebakan yang sudah diketahui

**1. Presigned URL harus terjangkau browser.** (Terverifikasi, lalu
didokumentasikan.) `PresignGet` memakai `AIFORGE_STORAGE_ENDPOINT` apa adanya
sebagai host URL — dicek langsung: endpoint `http://minio:9000` menghasilkan
`http://minio:9000/aiforge/...`, nama service internal yang tak bisa di-resolve
browser. Jalur `make run` default aman (`.env.example` sudah `localhost:9000`,
dan Compose hanya menjalankan infra); yang kena adalah control plane
terkontainerisasi seperti pada blok `docker run` di `docs/LOCAL_DEV.md`. Tidak
diproxy lewat control plane — itu perluasan scope; caveat-nya ditulis di
`docs/LOCAL_DEV.md` di sebelah blok `docker run` yang menyebabkannya.

**2. `total_rows` = 0 untuk input file sampai job selesai.** Row count sebuah file
tidak diketahui sampai dibaca (lihat `resolveInput`). Jadi progress bar
persentase tidak bisa dibuat untuk job file — tampilkan `processed_rows` sebagai
angka berjalan, dan baru tunjukkan `processed/total` untuk job inline (yang
`total_rows`-nya diisi saat submit). Menampilkan `0%` selama satu jam adalah bug
UI, bukan bug backend.

**3. `succeeded` tidak berarti semua baris berhasil.** `failed_rows > 0` pada job
`succeeded` itu normal: baris yang gagal validasi contract dapat sel `error` di
file hasil, chunk-nya tetap diskor. UI harus menampilkan `failed_rows` menonjol
(amber, bukan hijau) supaya orang tidak mengunduh file yang separuhnya error dan
mengira bersih. Job yang **semua** barisnya gagal dilaporkan `failed` tapi tetap
punya file hasil — tombol download harus tetap muncul di state itu.

### Polling
`useQuery` dengan `refetchInterval` yang mati sendiri saat status terminal
(`succeeded`/`failed`/`cancelled`) — pola `refetchInterval` sudah dipakai di
`DeploymentDetailPage` (`healthQuery`, 10 detik). Jangan poll job terminal.

### Reuse & desain
Pakai `DataTable`, `PaginationBar`, `StatusBadge`, `ConfirmDialog` yang sudah ada.
`StatusBadge` sudah memetakan kelima status batch (`queued` neutral, `running`
green, `succeeded` green, `failed` red, `cancelled` neutral) — tidak perlu
ditambah. Warna dan spacing ikut `web/DESIGN.md`: pakai token semantik
(`bg-muted`, `text-muted-foreground`), bukan `slate-*` hardcoded. Cancel adalah
aksi destruktif → `ConfirmDialog` (docs/27).

Batas inline 10.000 baris divalidasi di FE sebelum submit, dengan pesan yang
mengarahkan ke upload file — bukan menunggu 422 dari server.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | `features/batch/{submit,job}.ts` + `pages/batch/{BatchPredictionsPage,BatchPredictionDetailPage,BatchSubmitDialog}.tsx` + `pages/deployments/BatchSection.tsx`, route di `App.tsx`, nav "Batch predictions" (ikon `Layers`) di grup Operations. Upload lewat XHR/FormData mengikuti `features/datasets/upload.ts` — `openapi-fetch` tak nyaman menaipkan multipart, dan XHR memberi progress. FE tak pernah mengirim `input_key`; server yang menamai objeknya (P-081). |
| 2026-07-10 | Done | Tiga jebakan dari plan tertangani dan diuji: `progressLabel`/`progressPercent` menampilkan hitungan berjalan (bukan 0%) saat `total_rows = 0`; `failed_rows` dirender amber pada job `succeeded`; `canDownload` tetap true untuk job `failed` karena di file itulah alasan per-baris berada. Presigned-URL trap diverifikasi empiris (endpoint `minio:9000` → host `minio:9000`) lalu didokumentasikan di `docs/LOCAL_DEV.md`, bukan diproxy. |
| 2026-07-10 | Done | Tests: 35 vitest baru (10 `submit`, 8 `job`, 6 dialog, 5 list, 8 detail, 4 section). Suite penuh 112/112 hijau, `pnpm lint` 0 error (3 warning lama), `pnpm build` bersih. Dua tes sempat lulus/gagal karena alasan salah dan diperbaiki: `findByText('succeeded')` di halaman list cocok dengan `<option>` filter, bukan baris tabel (kini `within(table)` setelah menunggu sel baris); dan stub cancel semula selalu membalas `running`, jadi refetch pasca-cancel tak membuktikan apa pun (kini stateful). |
| 2026-07-10 | Done | Tidak diverifikasi end-to-end di browser terhadap backend hidup — butuh rantai penuh solution→capability→dataset→train→publish→deploy sebelum sebuah capability punya deployment aktif untuk diskor. Jalur backend sudah tercakup tes Go (submit→process→download, termasuk upload multipart); jalur FE tercakup tes komponen dengan `fetch` di-stub. Verifikasi visual/browser masih tersisa. |
