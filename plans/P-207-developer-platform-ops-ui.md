# P-207 — FE: worker pool + form tool external/webhook

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-201 (toolworker), P-206 (transport webhook), P-148 (secret store + `SecretPicker`), P-160 (registry tool)
- Doc Ref: docs/36-developer-platform.md, docs/27-ui-ux-guidelines.md, web/DESIGN.md
- Started: 2026-07-31
- Finished: 2026-07-31

## Goal

Menutup satu-satunya jalur M17 yang **buntu di console**: sebuah produk tidak bisa memakai Pradra
sebagai AI backend-nya tanpa `curl`, karena worker pool wajib ada sebelum `runWorker()` bisa
register, dan tool webhook tidak punya manifest sehingga console adalah satu-satunya jalur manusia.

## Kenapa ini plan pertama dari tiga

Dua slice FE M17 lainnya (P-208 visibility, P-209 chat) memperbaiki hal yang **sudah berjalan**.
Yang ini memperbaiki hal yang **tidak bisa dimulai**: tanpa pool, `runWorker()` menjawab 404 dan
onboarding produk pertama berhenti di langkah nol.

## Scope

In:
- Halaman `/tool-workers`: daftar pool, create/edit/delete, dan daftar worker instance per pool.
- `AgentToolsPage`: cabang backing `external` di form create/edit, dua transport:
  - `worker` → pilih pool dari daftar (bukan ketik nama; nama yang salah ketik = 404 saat dispatch),
  - `webhook` → URL + `SecretPicker` (P-148) + timeout opsional.
- Kolom transport/pool pada tabel tool, supaya "tool ini dieksekusi di mana" terbaca sekilas.
- Nav item baru di grup **Automation**, di-gate `manage:tool_worker` (org scope).

Out:
- Tampilan antrian job (`tool_jobs`) dan metrik queue depth — observability, bukan pembuka jalur.
  Ditunda sampai ada permintaan nyata.
- Mengedit tool `managed_by = 'sdk'` dari console (fence D2: definisinya milik manifest worker).
- Registrasi worker dari browser (worker adalah proses developer, bukan tab browser).
- Chat UI (P-209), routing/app-context (P-208).

Tidak boleh tersentuh: seluruh halaman FE existing selain `AgentToolsPage`, dan empat langkah
kebijakan `Dispatch()` (ini murni FE — tidak ada perubahan Go).

## Endpoint yang dipakai (semua sudah ada)

| Aksi | Endpoint |
| --- | --- |
| List/create pool | `GET/POST /api/v1/organizations/{id}/tool-worker-pools` |
| Get/update/delete pool | `GET/PUT/DELETE .../tool-worker-pools/{poolID}` |
| Worker terhubung | `GET .../tool-worker-pools/{poolID}/workers` |
| Tool CRUD | `GET/POST/PUT/DELETE /api/v1/organizations/{id}/agent-tools` |

Semua di-gate `manage:tool_worker` (pool) dan `manage:agent_tool` (tool) di server; FE
menyembunyikan menu dengan `requires` di `Sidebar`, **bukan** sebagai kontrol keamanan — server
tetap yang menolak.

## Desain UI

**`/tool-workers`** — satu halaman, dua bagian:

1. `DataTable` pool: nama, deskripsi, status (`StatusBadge`: active hijau / disabled netral),
   jumlah worker terhubung, jumlah tool terdaftar. Aksi baris: edit, disable/enable, delete.
2. Detail pool (expand atau drawer): daftar worker instance — `instance_id`, `sdk_version`,
   `last_seen_at` relatif, daftar `tool_names`.

**Aturan yang harus terlihat di UI, bukan hanya di dokumen:**

- **Delete pool ditolak (409) selama masih ada tool yang menunjuknya.** Pesan server disurfacekan
  apa adanya; jangan diganti teks generik "gagal menghapus" — angkanya (`in use by N`) adalah
  informasi yang dipakai operator.
- **Worker yang tidak terhubung bukan error.** Pool tanpa worker ditampilkan netral dengan
  penjelasan ("belum ada worker yang connect"), bukan merah — pool memang dibuat lebih dulu.
- **`last_seen_at` basi ≠ mati.** Tampilkan waktu, jangan simpulkan status; tabel ini murni
  observability, tidak ada yang di-dispatch berdasarkan baris ini.

**Form tool — cabang `external`:**

```
Backing: [native | connector | plugin | external]
  external →  Transport: (o) Worker   ( ) Webhook
    Worker  →  Pool: [select dari /tool-worker-pools]
    Webhook →  URL: [https://…]        (https wajib)
               Signing secret: [SecretPicker type=opaque]
               Timeout (detik): [30]   opsional, 1–120
```

Aturan:

- **URL divalidasi di klien hanya untuk `https` + bentuk URL.** Penolakan alamat privat/loopback/
  metadata adalah keputusan **server** (dan dialer-nya) — jangan menduplikasi daftar rentang IP di
  FE, karena dua salinan aturan keamanan akan berbeda pada hari mereka berbeda. FE menampilkan
  422 dari server sebagai pesan di field.
- **Secret dipilih, tidak diketik.** `SecretPicker` sudah bisa membuat secret baru inline (P-148),
  jadi alur "belum punya secret" tidak keluar dari dialog.
- **Tool `managed_by = 'sdk'` read-only** di form (badge "dikelola worker"), konsisten dengan
  fence D2 — edit console akan tertimpa manifest berikutnya.

## Tasks

- [x] `web/src/features/toolworker/toolworker.ts`: tipe + fungsi list/create/update/delete pool,
      list worker. Pola sama seperti `features/agenttool/agenttool.ts`.
- [x] `web/src/pages/tool-workers/ToolWorkersPage.tsx` + dialog create/edit + `ConfirmDialog`
      untuk delete.
- [x] Nav: item `Tool workers` di grup Automation, `requires { action: 'manage', resource:
      'tool_worker', scope: 'org' }`; route di `App.tsx`.
- [x] `AgentToolsPage`: tambahkan `'external'` ke `BACKINGS`, cabang transport, pool select,
      URL + `SecretPicker` + timeout.
- [x] Kolom `Transport` di tabel tool (worker/webhook/—) dan badge `managed_by`.
- [x] Surface 409 delete-pool dan 422 URL sebagai pesan field/toast yang membawa teks server.
- [x] Test vitest: form membangun `backing_ref` yang benar untuk kedua transport; delete pool
      yang masih dipakai menampilkan pesan server; pool tanpa worker tampil netral; tool
      `managed_by=sdk` tidak bisa diedit.
- [x] `pnpm tsc -b`, `vite build`, `eslint`, `vitest` hijau.

## Acceptance Criteria

- [x] Sebuah produk baru bisa dibawa dari nol sampai worker terhubung **tanpa `curl`**: buat pool
      di console → jalankan `runWorker()` → instance-nya muncul di daftar worker. *(Mekanismenya
      lengkap dan ter-test; belum dijalankan di browser terhadap worker SDK yang hidup.)*
- [x] Tool webhook bisa dibuat sepenuhnya dari console, termasuk memilih/membuat signing secret.
- [x] URL non-https ditolak sebelum request; URL privat/metadata ditolak oleh server dan pesannya
      tampil di field, bukan sebagai "internal error".
- [x] Menghapus pool yang masih dipakai tool menampilkan alasan, dan pool tetap ada. *(Teks server
      apa adanya; server hari ini tidak menyertakan angka — lihat Status Log.)*
- [x] Tabel tool memperlihatkan tool mana yang dieksekusi di kode developer, lewat transport apa.
- [x] Halaman baru memakai `PageHeader`, `DataTable`, `StatusBadge`, `ConfirmDialog` — tidak ada
      tabel/tombol yang dibangun ulang (§6.8).

## Notes

**Kenapa pool dipilih dari daftar, bukan diketik.** `backing_ref.pool` di-resolve ke `pool_id`
saat simpan, jadi nama yang salah ketik memang sudah ditolak 404 di server. Tapi menolak di server
setelah operator mengisi seluruh form adalah pengalaman yang buruk untuk satu-satunya field yang
punya daftar tertutup.

**Kenapa antrian job ditunda.** `tool_jobs` menarik untuk debugging, tapi tidak ada yang buntu
tanpanya: kegagalan tool sudah muncul sebagai observasi di trace run (`/agent-runs/{id}`), yang
sudah punya halaman. Menambah tampilan queue sekarang adalah menambah permukaan sebelum ada yang
mengeluh.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-31 | TODO | Plan dibuat setelah audit FE menemukan jalur console buntu untuk P-201/P-206. |
| 2026-07-31 | DONE | Murni FE — tidak ada perubahan Go, tidak ada endpoint baru, `Dispatch()` tidak tersentuh. |

**Apa yang dibangun.** `features/toolworker/toolworker.ts` (CRUD pool + list worker +
`relativeSeen`), halaman `/tool-workers` (`DataTable` pool → klik baris membuka daftar worker
instance), dan cabang `external` di `AgentToolsPage` yang sekarang juga punya **edit**, bukan hanya
create. Nav `Tool workers` (ikon `Cpu`, grup Automation) di-gate `manage:tool_worker` di sidebar
**dan** di route lewat `RequirePermission` — menyembunyikan link saja tetap meninggalkan halaman
bisa di-deep-link.

**Keputusan yang menahan beban.**

- **`httpsUrlError` hidup di `features/agenttool/agenttool.ts`, bukan di halaman**, dan hanya
  memeriksa *bentuk URL + skema https*. Penolakan loopback/private/link-local/metadata sengaja
  tidak diduplikasi: server memvalidasi saat simpan **dan** dialer-nya memeriksa ulang setiap
  alamat yang ter-resolve saat dispatch — sesuatu yang pemeriksaan klien tidak akan pernah bisa
  lakukan. Dua salinan aturan keamanan akan berbeda pada hari mereka berbeda. 422 dari server
  dipetakan ke field URL, bukan ke toast generik.
- **Edit tool meng-echo balik apa yang tidak diedit form.** `PUT` adalah upsert yang MENGGANTI
  baris (`repository.Update` menulis semua kolom, dan `Validate` men-default `status` ke `enabled`
  serta `managed_by` ke `console` bila kosong). Jadi edit mengirim ulang `input_schema`,
  `output_schema`, `status` dan `routing` (P-206) milik baris itu — tanpa itu, menyimpan perubahan
  deskripsi akan diam-diam menghapus skema tool, menyalakan kembali tool yang dinonaktifkan, dan
  membuang metadata routing-nya.
- **Tool `managed_by = 'sdk'` tidak bisa diedit dari console** (tombol Edit disabled + badge
  "managed by worker"). Bukan sekadar kerapian fence D2: `AgentToolUpsert` tidak membawa
  `managed_by`, sehingga satu simpanan dari console akan **menurunkan** baris itu jadi tool console
  sebelum manifest berikutnya menimpanya kembali.
- **Pool dipilih dari daftar tertutup**, seperti yang diminta Notes: `backing_ref.pool` di-resolve
  ke `pool_id` saat simpan, jadi salah ketik = 404 setelah seluruh form diisi.
- **Pool tanpa worker = netral, bukan merah.** Pool memang dibuat lebih dulu; "None connected"
  plus penjelasan cara menyambungkan, dan `last_seen_at` ditampilkan sebagai waktu relatif
  (dengan waktu absolut di `title`) tanpa menyimpulkan hidup/mati — tabel ini murni observability,
  tidak ada yang di-dispatch dari baris ini.
- **`SecretPicker` dapat prop `triggerId`** (aditif, dua pemakainya tidak berubah) supaya
  `<Label htmlFor>` benar-benar menamai combobox-nya — sebelumnya label di form adapter/connector
  tidak punya kontrol yang ditunjuk sama sekali.

**Temuan.** Plan menulis pesan 409 delete-pool sebagai `in use by N`; server sebenarnya menjawab
`"worker pool still has registered tools; remove them first"` **tanpa angka**
(`toolworker.Service.DeletePool`). FE menyurfacekan teks server apa adanya sesuai aturan plan —
menambahkan angka adalah perubahan Go, dan plan ini "tidak ada perubahan Go". Kalau angkanya
memang dibutuhkan operator, itu satu baris di `DeletePool` dan pantas jadi item terpisah.

**Verifikasi.** `pnpm tsc -b`, `pnpm build`, `pnpm eslint src` (5 warning, semuanya pre-existing
`react-refresh` di `StatusBadge`/`badge`/`button`/`tabs` — nol dari perubahan ini), `pnpm vitest
run` hijau: 382 test (+17), 75 file. Test baru: `ToolWorkersPage.test.tsx` (pool tanpa worker
netral; daftar worker instance + heartbeat; 409 delete menampilkan teks server dan pool tetap
ada), `AgentToolsPage.test.tsx` (kolom transport worker/webhook; edit tool `managed_by=sdk`
disabled; `backing_ref` benar untuk kedua transport; URL non-https memblokir submit sebelum ada
request; 422 server tampil di field URL), dan `agenttool.test.ts` (pembaca `backing_ref` tahan
ref kosong/salah tipe, `httpsUrlError` menerima `https://169.254.169.254` — kebijakan alamat
sengaja diserahkan ke server).

**Belum dilakukan.** Tidak dijalankan di browser terhadap backend hidup (postur sama dengan
P-141–206): yang terbukti adalah request yang dibangun form, bukan render-nya di layar. `tool_jobs`
queue view tetap Out sesuai plan.
