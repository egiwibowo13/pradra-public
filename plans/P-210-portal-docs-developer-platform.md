# P-210 — Dokumentasi portal untuk M17

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-114 (portal + `features/docs/manifest`), P-118 (SEO/prerender), P-201–P-206 (isi yang didokumentasikan)
- Doc Ref: docs/36-developer-platform.md, web/src/content/portal/
- Started: 2026-07-31
- Finished: 2026-07-31

## Goal

Menutup jarak antara apa yang platform lakukan dan apa yang dokumentasi penggunanya katakan. Setelah
M17, dua halaman portal **salah**, dan seluruh kemampuan developer-platform tidak punya halaman.

## Temuan audit (2026-07-31)

Grep `worker|sdk|external|webhook|session|stream` di `web/src/content/portal/` → nol hit relevan.

**Stale — isinya sekarang tidak benar:**

| File | Masalah |
| --- | --- |
| `72-agent-tools-and-approvals.md` | Daftar backing masih tiga (capability / platform action / plugin). Hilang **"kode Anda sendiri"** — justru fitur utama M17. Tidak menyebut tool selection budget. |
| `63-knowledge-sources.md` | "PDF" hanya muncul di kalimat prompt-injection. Tidak ada upload file, format yang didukung, gate kualitas text-layer, retrieval hybrid, atau sitasi `[Judul - Halaman N]` — padahal backend **dan** FE-nya sudah jalan sejak P-203. |
| `41-realtime-predictions.md` | Tidak menyebut streaming sama sekali. |
| `71-agents.md` | Tidak menyebut anggaran tool per giliran maupun app context. |

**Hilang — belum ada halamannya:** developer platform / SDK, tool milik developer sendiri
(worker & webhook), percakapan, streaming.

## Scope

In:
- 4 halaman baru di band Automation (70–79, masih longgar: 70/71/72 terpakai).
- 4 halaman existing diperbarui.
- `90-glossary.md`: worker, principal, session, tool digest, app context.

Out:
- Menyalin `docs/36-developer-platform.md`. Itu **referensi engineering** untuk kontributor;
  portal adalah dokumen **pengguna**. Nada, kedalaman, dan pembacanya berbeda.
- Tutorial video/gambar.
- Perubahan kode apa pun: `manifest.ts` menemukan file lewat glob, dan `gen-seo.mjs` +
  `prerender.mjs` membaca folder yang sama — **taruh file, selesai**. Nav, `sitemap.xml`,
  `llms.txt`, dan rute prerender ikut otomatis.

## Halaman baru

| File | Isi inti |
| --- | --- |
| `73-developer-platform.md` | Pakai Pradra sebagai AI backend produk Anda. Apa yang Pradra miliki vs apa yang tetap milik Anda. `principal` = identitas end-user **Anda**, dan kenapa men-scope data dengan argumen model itu bocor. Satu produk = satu organisasi. |
| `74-your-own-tools.md` | Tool = fungsi biasa yang membungkus service yang sudah ada. Deklarasi side-effect. Dua transport (worker vs webhook: kapan pilih mana). Auto-register + empat pagar. Retry hanya `read_only` dan kenapa. |
| `75-conversations.md` | Session: apa yang diingat dan apa yang tidak. `external_ref` — pelanggan Anda bukan pengguna Pradra. Dua batas replay (jumlah pesan **dan** karakter), rolling summary, tool digest. `principal` dikunci sekali di pembuatan. Retensi. |
| `76-streaming.md` | Jawaban bertahap dan progres agent. Kontrak event. Kenapa `tool_result` tidak membawa payload. Apa yang terjadi saat klien putus (agent selesai; generative berhenti). |

Nomor sengaja berurutan setelah `72`, sehingga grup Automation terbaca sebagai satu alur:
workflows → agents → tools & approvals → developer platform → tool Anda → percakapan → streaming.

## Aturan penulisan

- **Dokumen pengguna, bukan catatan implementasi.** Nama tabel, nama fungsi Go, dan nomor migration
  tidak masuk. Nama endpoint dan potongan SDK masuk — itu yang pembaca ketik.
- **Tiap aturan keamanan disertai kegagalan yang dicegahnya.** Pola ini sudah dipakai portal (lihat
  kotak `principal` di `docs/36`), dan itu yang membuat orang mengikutinya alih-alih mencari
  jalan pintas. Contoh: handler yang men-scope hanya dengan `order_id` dari model akan menyajikan
  baris pelanggan lain saat model menebak id.
- **Tautan silang antar halaman portal** memakai path relatif `NN-slug.md` seperti halaman lain
  (`manifest`/DocPage menulis ulangnya jadi rute).
- **Jangan menjanjikan UI yang belum ada.** Worker pool, chat, dan visibilitas routing sedang
  dikerjakan di P-207/P-208/P-209; sampai itu jadi, tulis alurnya lewat SDK/API dan jangan
  menyebut halaman console yang belum ada.

## Tasks

- [x] Tulis `73-developer-platform.md`.
- [x] Tulis `74-your-own-tools.md`.
- [x] Tulis `75-conversations.md`.
- [x] Tulis `76-streaming.md`.
- [x] Perbarui `72-agent-tools-and-approvals.md`: backing keempat (kode developer, dua transport)
      + satu bagian pendek tentang anggaran tool per giliran.
- [x] Perbarui `63-knowledge-sources.md`: ingest file, format yang didukung + yang ditolak, gate
      kualitas text-layer (ditandai, bukan diam-diam diembed), retrieval hybrid, sitasi berhalaman.
- [x] Perbarui `41-realtime-predictions.md`: satu bagian streaming + tautan ke `76`.
- [x] Perbarui `71-agents.md`: anggaran tool + app context, tautan ke `73`/`76`.
- [x] Perbarui `90-glossary.md`: worker, principal, session, tool digest, app context.
- [x] Jalankan `pnpm build:seo` sekali dan pastikan halaman baru muncul di `sitemap.xml`,
      `llms.txt`, dan daftar rute prerender (jumlah rute bertambah 4).
- [x] `manifest.test.ts` tetap hijau; ditambahkan asersi urutan band Automation.
- [x] `pnpm tsc -b`, `vite build`, `eslint`, `vitest` hijau.

## Acceptance Criteria

- [x] `72` dan `63` tidak lagi memuat pernyataan yang salah tentang platform hari ini.
- [x] Seorang developer bisa membaca dari `73` sampai `76` dan tahu: cara menghubungkan kode
      mereka, transport mana yang dipilih dan kenapa, cara men-scope data pelanggan mereka, dan apa
      yang diingat sebuah percakapan.
- [x] Setiap aturan keamanan di halaman-halaman itu menyatakan kegagalan yang dicegahnya.
- [x] Tidak ada satu baris kode pun berubah selain konten markdown (dan asersi test manifest).
- [x] `pnpm build:seo` hijau dan keempat halaman baru terprerender + terindeks di `llms.txt`.

## Notes

**Kenapa ini plan terpisah, bukan tugas di dalam P-207/208/209.** Isinya melintasi keempat plan
M17 sekaligus dan **tidak butuh backend jalan maupun browser** — jadi ia bisa dikirim lebih dulu
dan paling murah. Menggantungnya pada slice FE berarti dokumentasi yang salah bertahan sampai UI
terakhir selesai.

**Kenapa portal, bukan `docs/`.** `docs/36-developer-platform.md` sudah lengkap dan sudah
diperbarui tiap plan M17. Yang tidak dimiliki pembaca produk adalah versi yang ditulis untuk
mereka: portal-lah yang dirender di `/docs`, di-prerender untuk mesin pencari, dan dikutip oleh
mesin jawaban AI (P-118).

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-31 | TODO | Plan dibuat setelah audit portal menemukan dua halaman stale dan nol halaman M17. |
| 2026-07-31 | DONE | 4 halaman baru, 5 diperbarui. Nol perubahan kode selain asersi test manifest — persis seperti yang dijanjikan Out. |

**Urutan pengiriman berubah, dan itu mengubah satu aturan penulisan.** Plan ini ditulis untuk
dikirim **lebih dulu** dari P-207/208/209 (Notes: "paling murah, tidak butuh backend jalan"),
dengan aturan "jangan menjanjikan UI yang belum ada". Nyatanya ketiganya sudah selesai duluan hari
ini, jadi aturan itu berbalik: menghilangkan halaman console yang **sudah ada** akan sama salahnya
dengan menjanjikan yang belum ada. Halaman **Tool workers**, **Chat**, editor routing dan
`max_tools_per_turn` karena itu disebut sebagai alur yang bisa dipakai, bukan disembunyikan.

**Yang diperbaiki karena memang salah.**

- `72` menyebut tiga backing dan **tidak menyebut kode developer sendiri** — fitur utama M17.
  Sekarang empat, dengan "kode Anda sendiri" di posisi pertama, ditambah bagian tentang anggaran
  tool per giliran dan aturan **"ditawarkan ≠ diizinkan"**.
- `63` sama sekali tidak menyebut ingest file padahal sudah jalan sejak P-203. Sekarang: format
  yang diterima/ditolak (**diputuskan dari byte, bukan dari nama** — `.docx` yang dinamai `.pdf`
  tetap ditolak), gate text-layer, retrieval hybrid dengan alasan konkretnya (nomor part
  `P1042`), neighbour context, dan sitasi berhalaman.
- `41` tidak menyebut streaming maupun session; keduanya kini ada sebagai dua bagian pendek yang
  menaut ke `76`/`75`.
- `71` tidak menyebut anggaran tool maupun app context; keduanya ditambahkan.

**Keputusan penulisan yang menahan beban.**

- **Tiap aturan keamanan membawa kegagalan yang dicegahnya**, bukan larangan telanjang. Yang paling
  penting — `principal` — ditulis sebagai dua blok kode WRONG/RIGHT berdampingan plus paragraf yang
  menjelaskan bahwa handler yang men-scope dengan `order_id` dari model akan menyajikan pesanan
  pelanggan lain dalam prosa yang meyakinkan, tanpa satu pun tanda di jawabannya. Pola sama dipakai
  untuk: URL webhook diperiksa ulang saat dipanggil (DNS rebinding), secret wajib (pintu terbuka ke
  kode bisnis), baca raw body (re-serialisasi mengubah byte yang ditandatangani), retry hanya
  `read_only` (platform tidak tahu apakah write sudah mendarat), empat pagar auto-register, PDF
  tanpa text layer ditandai bukan diam-diam diembed, dan chunk injeksi yang di-drop **dihitung dan
  diberitahukan ke model** (drop diam-diam tidak bisa dibedakan dari dokumen yang memang diam).
- **Tidak ada nama tabel, fungsi Go, atau nomor migration** — tapi nama endpoint dan potongan SDK
  ada, karena itu yang diketik pembaca. Semua snippet diverifikasi terhadap permukaan `@pradra/sdk`
  yang sebenarnya (`tool`, `runWorker`, `mountTools`, `sessions.create`, `predictStream`,
  `knowledge.ingest/search`), bukan dikarang.
- **`docs/36` tidak disalin.** Isinya referensi engineering; `73`–`76` ditulis ulang untuk pembaca
  produk — tabel "Pradra punya apa vs Anda punya apa", "kapan pilih worker vs webhook", dan bagian
  "kalau Anda menulis klien sendiri" yang memuat pelajaran P-209 (buffer sampai baris kosong;
  hang up dengan membatalkan reader, bukan keluar dari loop).

**Verifikasi.** `pnpm build:seo` hijau: **44 rute prerender (+4)**, keempat halaman baru ada di
`sitemap.xml` dan `llms.txt` dengan deskripsi terekstrak, dan `dist/docs/73-developer-platform/index.html`
benar-benar memuat prosanya (bukan shell SPA) dengan `<title>` per halaman. Semua tautan silang
`NN-slug.md` diperiksa menunjuk file yang ada. `pnpm tsc -b`, `pnpm build`, `pnpm eslint src`
(5 warning, semuanya pre-existing), `pnpm vitest run` hijau: **415 test (+2), 79 file** — dua
asersi manifest baru: band Automation terbaca berurutan `70→76`, dan keempat halaman baru punya
judul prosa di grup yang benar.

**Belum dilakukan.** Tidak dibuka di browser (mermaid di `63` tidak berubah bentuknya, tapi tetap
belum pernah dikonfirmasi render — catatan lama P-114/P-115). Submit ulang sitemap ke Search
Console tetap tugas operator, seperti di P-118.
