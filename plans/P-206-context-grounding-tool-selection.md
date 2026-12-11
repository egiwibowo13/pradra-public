# P-206 — Transport webhook + tool selection budget + app-context grounding

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-201, P-202, P-204
- Doc Ref: docs/36-developer-platform.md
- Started: 2026-07-31
- Finished: 2026-07-31

## Goal

Tiga penyempurnaan yang baru terasa setelah produk pertama berjalan: transport kedua untuk service
publik, pembatasan tool yang dikirim ke model saat registry membesar, dan pembumian asisten pada
apa yang sedang dilihat user di layar produk.

## Scope

In:
1. **Transport `webhook`** — `backing_ref: {"transport":"webhook","url":...}`, penandatanganan HMAC,
   toleransi jam, proteksi replay, timeout, retry hanya untuk `read_only` (aturan P-201).
   SDK: `mountTools(app, ...)` untuk Express/Fastify/Nest/Next.
2. **Tool selection budget** — model menerima maksimal N manifest tool per giliran, bukan seluruh
   grant.
3. **App context** — produk mengirim "user sedang melihat record apa"; Pradra mem-prefetch
   ringkasannya lewat tool yang sudah di-grant dan menempelkannya ke prompt.

Out:
- Router berbasis model untuk pemilihan tool (lihat Notes).
- Descriptor context bawaan per-domain (produk mendefinisikannya sendiri lewat SDK).
- UI untuk mengelola context descriptor.

Tidak boleh tersentuh (D5): empat langkah kebijakan `Dispatch()`, gerbang approval, semua yang
disebut di P-200 D5.

## 1. Transport webhook

Sama definisi tool, beda cara sampai. Dipilih produk yang service-nya sudah punya ingress publik
dan tidak mau menjalankan worker.

- Request bertanda tangan HMAC atas `(timestamp, job_id, body)`; timestamp di luar toleransi ditolak.
- `job_id` menjadi kunci idempotensi bagi developer, sama seperti jalur worker.
- Timeout tegas; kegagalan → `OutcomeFailed` (observasi, bukan crash) — identik P-201.
- **URL divalidasi saat simpan**: wajib `https`, dan host loopback/link-local/rentang privat ditolak.
  Tanpa itu, `backing_ref.url` adalah SSRF: siapapun yang boleh membuat tool bisa memaksa Pradra
  menembak endpoint internalnya sendiri.

## 2. Tool selection budget

Manifest tool adalah token pada **setiap** iterasi loop. Pada ~50 tool ini mahal sekaligus
menurunkan akurasi routing model.

```
anggaran N (default 5) = [tool yang dipin oleh app-context (≤2)]
                       + [tool ber-skor tertinggi]
                       + [tool pencarian dokumen, selalu ditambahkan]
```

Penilaian deterministik dari pesan user terkini (bobot lebih besar) dicampur beberapa pesan
sebelumnya: kecocokan pola regex > kata kunci persis > kata kunci dengan toleransi typo > awalan
kata. Toleransi typo/awalan hanya untuk kata ≥4 huruf, supaya singkatan pendek tetap eksak.
Seri diputus oleh `priority`, lalu urutan pendaftaran. Bila tidak ada yang mencetak skor,
tool bertanda `fallback` yang ditawarkan.

Tool pencarian dokumen (P-203) selalu ditambahkan di luar anggaran, karena retrieval hanya terjadi
kalau model memang memanggilnya — tidak ada ruginya menawarkan.

Metadata routing (`keywords`, `patterns`, `priority`, `fallback`) ditambahkan ke `agent_tools`
sebagai kolom opsional dan dideklarasikan developer di `tool()`.

## 3. App context

Analog "page context" pada arsitektur rujukan, tapi netral-platform: produk boleh web, mobile,
atau apapun.

```
produk mengirim { contextType, contextId?, filters? } bersama pesan
        ↓
descriptor terdaftar (didaftarkan lewat SDK, divalidasi saat worker connect)
   scope       : entity (satu record) | list (banyak baris)
   pinnedTools : ≤2 slot terjamin di anggaran selector
   prefetch    : { tool, buildArgs, buildDigest }
        ↓
prefetch dijalankan lewat AiToolRunner/Dispatch YANG SAMA
   → scoping tenant, RBAC, dan audit berlaku identik seperti panggilan model
        ↓
digest (proyeksi terkurasi, berplafon) ditempel PALING BELAKANG di prompt
   dipagari tag <current-context> — data, bukan instruksi
```

Aturan yang mengikat:

- **Digest adalah proyeksi terkurasi, bukan potongan mentah.** Potongan mentah bisa terpotong di
  tengah record dan membiarkan kolom audit mendesak keluar data yang penting.
- **Id di dalam digest itu tujuan, bukan kelalaian** — pinned tool butuh id untuk dipanggil, dan
  user tidak bisa membaca primary key dari layar. Prompt secara eksplisit melarang menuliskannya
  kembali ke jawaban.
- **Label dari klien tidak pernah masuk prompt.** Apapun yang bisa ditulis klien adalah teks bebas
  yang disuntikkan ke system prompt. Model menamai record dari digest hasil tool.
- **Filter disanitasi untuk bentuk & ukuran saja, tidak pernah untuk otorisasi.** Nilainya sampai
  ke DB hanya sebagai argumen tool, dan argumen tool sudah diotorisasi di `Dispatch()`.
- **Jangan pernah mem-pin tool yang sama dengan tool prefetch** — datanya sudah ada di prompt,
  slotnya terbuang. Divalidasi saat pendaftaran, gagal keras.
- **`contextType` tak dikenal → chat lanjut tanpa grounding**, dicatat sebagai log, bukan error.
  Versi produk dan versi Pradra tidak dirilis bersamaan.
- Digest **mengalahkan** data tool yang di-replay dari riwayat (yang itu snapshot lama), tapi
  tetap *ringkasan*: bila tidak memuat jawabannya, model harus memanggil tool, bukan menjawab
  "tidak tersedia".

## Tasks

- [x] Webhook: `backing_ref` transport `webhook`, validasi URL (https + tolak privat/loopback),
      HMAC + toleransi jam + anti-replay, timeout, aturan retry.
- [x] SDK `mountTools()` + verifikasi tanda tangan + contoh Express/Nest/Next.
- [x] Migration `0054`: kolom routing di `agent_tools`; tabel `app_context_descriptors`.
- [x] Selector deterministik + logging skor di level debug (harus bisa di-debug).
- [x] Registrasi descriptor lewat handshake worker + validasi (nama tool ada, ≤2 pin, pin ≠ prefetch).
- [x] Prefetch lewat `Dispatch` yang sama + proyeksi digest + plafon karakter.
- [x] Blok prompt bertag, ditempel paling belakang (jaga prefiks cacheable).
- [x] Sanitasi filter (batas jumlah kunci, pola kunci, panjang nilai, ukuran array; yang cacat
      dibuang, bukan menggagalkan giliran).
- [x] Test: URL privat ditolak, replay ditolak, skor selector (typo/awalan/pola), pin ≤2, pin ==
      prefetch gagal saat daftar, `contextType` tak dikenal → tetap jalan, filter cacat dibuang,
      id palsu di filter tetap ditolak otorisasi tool.

## Acceptance Criteria

- [x] Produk dengan service publik bisa memilih webhook tanpa mengubah satu baris pun definisi
      tool-nya (hanya konfigurasi).
- [x] `backing_ref.url` ke `http://169.254.169.254/...` atau host privat ditolak saat simpan.
- [x] Dengan 50 tool ter-grant, model menerima ≤ N manifest, dan pertanyaan yang jelas tetap
      memilih tool yang benar (uji regresi berbasis kasus).
- [x] Pertanyaan deiktik ("kenapa lama?") di halaman satu record terjawab tanpa bertanya balik dan
      tanpa round-trip tool tambahan — **mekanismenya** terbukti (digest sampai ke prompt sebelum
      giliran pertama, tanpa panggilan tool tambahan); *jawaban modelnya* belum diuji terhadap
      provider LLM sungguhan.
- [ ] Model tidak pernah menuliskan id internal dari digest ke jawaban — **perilaku model**, belum
      diverifikasi tanpa provider. Yang ada: instruksinya ada di dalam blok, diuji.
- [x] Prefetch gagal (record terhapus / akses dicabut) → giliran tetap jalan tanpa grounding.
- [x] Prefiks system prompt tetap identik byte-per-byte antar giliran (uji eksplisit — ini yang
      menjaga prompt caching tetap efektif).

## Notes

**Kenapa selector berbasis kata kunci, bukan model router.** Deterministik, gratis, dan bisa
di-debug. Router berbasis model menambah satu panggilan LLM per giliran, menambah biaya dan
latency, dan menjadikan kegagalan routing tidak bisa direproduksi. Kalau kelak dibutuhkan, ia bisa
ditambahkan sebagai strategi kedua di belakang antarmuka yang sama.

**Kenapa prefetch, bukan biarkan model memanggil sendiri.** Pertanyaan pertama di halaman sebuah
record hampir selalu tentang record itu — round-trip-nya pasti terbuang. Dan pada pertanyaan yang
kabur, model justru tidak akan memilih tool yang benar.

**Verifikasi yang tidak boleh dilewat.** Tool yang dipakai untuk prefetch **wajib** dibaca ulang
query-nya untuk memastikan ia benar-benar men-scope tenant. Prefetch mengirim id dari klien ke
database lewat jalur itu; tool yang lupa scoping berubah dari bug jadi kebocoran lintas-tenant.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | TODO | Plan dibuat. Fase 3 — kualitas & skala, bukan prasyarat produk pertama. |
| 2026-07-31 | DONE | Dibangun. Detail di bawah. |

### Apa yang dibangun

Migration `0054`: empat kolom `routing_*` di `agent_tools`, `max_tools_per_turn` di
`agent_configs`, `app_context` (jsonb) di `agent_runs`, dan tabel
`app_context_descriptors`.

**1. Transport webhook** — `agenttool/webhook.go`. Definisi tool tidak berubah sama sekali;
yang berubah hanya `backing_ref` (`{transport:"webhook", url, secret_id, timeout_seconds?}`),
dan `execute()` mendapat satu cabang. Empat gerbang `Dispatch()` tidak tersentuh — dibuktikan
oleh test: tool `consequential` berbasis webhook tetap parkir dan **nol byte** meninggalkan
proses.

**2. Tool selection budget** — `agenttool/selector.go`, fungsi murni `SelectTools`.

**3. App context** — `agenttool/appcontext.go` + `appcontext_repository.go`, plus hook di
`agent/executor.go`.

### Keputusan yang diambil saat implementasi

1. **URL divalidasi DUA kali, dan dialer memeriksa alamat hasil resolusi.** Validasi saat
   simpan saja kalah oleh DNS rebinding: host yang lolos bisa diarahkan ke `169.254.169.254`
   sedetik kemudian, dan hanya pemeriksaan saat connect yang melihatnya. `NewWebhookClient`
   karena itu punya `DialContext` yang menolak setiap IP non-publik, plus penolakan redirect
   (302 ke alamat privat akan melewati semua pemeriksaan di atasnya). Validasi juga diulang
   di dispatch, karena baris yang diedit langsung di database tidak pernah lewat `Validate()`.
2. **Secret penanda tangan WAJIB, disimpan di secret store (P-148), bukan di `backing_ref`.**
   Webhook tanpa tanda tangan adalah pintu terbuka ke kode bisnis developer, jadi ia bukan
   konfigurasi yang boleh tersimpan sama sekali. Karena di-*resolve* saat panggil, rotasi
   berlaku tanpa mendaftar ulang satu tool pun. Referensi lintas-org dijawab **not-found**,
   bukan forbidden (konvensi P-148).
3. **Yang ditandatangani adalah `timestamp.call_id.body`, bukan body saja.** Tanda tangan atas
   body saja bisa diputar ulang selamanya dengan header timestamp baru. Timestamp membatasi
   jendela; `call_id` adalah kunci idempotensi yang sama dengan `job_id` jalur worker — retry
   `read_only` memakai id yang **sama**.
4. **Handler yang melapor error TIDAK di-retry**; hanya kegagalan transport dan 5xx/429/408.
   Sebuah 4xx adalah endpoint yang berkata tidak, dan mengirim ulang hanya akan ditolak lagi —
   sementara untuk tool tulis ia bisa berarti efek samping kedua.
5. **Selector dipanggil SEKALI per run, bukan per giliran.** Inputnya (goal, percakapan, layar)
   tidak berubah dalam satu run, jadi pass per giliran hanya menambah biaya untuk jawaban yang
   sama; lebih penting, katalog yang berubah di tengah run membuat rencana model sebelumnya
   menunjuk tool yang sudah hilang. Ini juga yang menjaga prefiks system prompt **identik
   byte-per-byte** antar giliran (kriteria penerimaan terakhir), diuji eksplisit.
6. **Nama tool dicocokkan sebagai TOKEN utuh, bukan substring.** Ini bug nyata yang ditangkap
   test, bukan review: dengan `strings.Contains`, tool bernama `po` cocok dengan "please **po**st
   this note" — dan sebuah tool bernama pendek lalu memenangkan setiap seleksi apa pun
   pertanyaannya.
7. **Toleransi typo/awalan hanya untuk kata ≥4 huruf, satu edit saja.** Pada dua edit hampir
   semua kata empat huruf menjadi tetangga satu sama lain dan skor berhenti bermakna.
8. **Tanpa pola output → hold nol.** Sama seperti redaktor P-205: capability tanpa metadata
   tidak boleh membayar apa pun untuk pemeriksaan yang tidak pernah berjalan.
9. **Prefetch tool WAJIB `read_only`, divalidasi saat daftar.** Prefetch berjalan tanpa diminta
   pada setiap giliran yang ter-grounding: tool tulis akan menimbulkan efek samping yang tidak
   diminta siapa pun, dan tool `consequential` akan memarkir run untuk approval sebelum user
   selesai mengetik kalimatnya.
10. **Mapping argumen prefetch bersifat DEKLARATIF** (`{"order_id":"$context_id"}`), bukan
    closure seperti sketsa plan. Prefetch berjalan di sisi server; closure di proses developer
    tidak bisa dipanggil dari sana, jadi mapping harus berupa data. Placeholder yang tidak
    ter-resolve **dihilangkan**, bukan diteruskan sebagai literal `"$context_id"` — skema arg
    akan menolaknya, dan arg wajib yang hilang menghasilkan `invalid_args` yang bersih.
11. **Sanitasi filter berurutan (kunci diurutkan) sebelum dipotong pada batas jumlah.** Iterasi
    map Go acak; tanpa pengurutan, layar yang sama akan menyimpan subset filter berbeda tiap
    giliran tanpa alasan yang terlihat.
12. **Digest ditempel paling belakang di prompt USER, tidak pernah di system prompt.** Ia data,
    bukan instruksi — dan system prompt harus tetap byte-identik agar prompt caching berlaku.
13. **`prefixedToolCols` sekarang DITURUNKAN dari `toolCols`.** Ia dulunya salinan tangan, dan
    kolom pertama yang ditambahkan setelahnya langsung menghasilkan scan mismatch pada query
    JOIN — ditangkap hanya oleh test database sungguhan, bukan oleh compiler.
14. **SDK memakai Web Crypto, bukan `node:crypto`.** SDK ini tanpa dependensi dan berjalan di
    mana pun `fetch` ada (Node 18+, Deno, Bun, Workers, browser); memakai builtin Node akan
    membuat transport webhook Node-only tanpa alasan. Perbandingan tanda tangan constant-time
    ditulis manual karena `timingSafeEqual` ikut hilang bersamanya.
15. **`mountTools` membaca RAW body dan sengaja TIDAK memakai `express.json()`.** Parser JSON
    memberi objek, dan men-serialisasi ulang objek itu mengubah byte yang ditandatangani — cara
    paling umum integrasi webhook gagal tanpa petunjuk apa pun.
16. **Replay dijawab 409, bukan sukses ter-cache.** SDK tidak menyimpan hasil sebelumnya;
    menjawab "ok" untuk panggilan yang tidak pernah dijalankan adalah kebohongan yang dicatat
    platform sebagai observasi.

### Verifikasi

- `go build` / `go vet` / `gofmt` bersih; `go test ./internal/... -p 1` hijau **terhadap
  Postgres sungguhan** (instance efemeral `pgvector/pgvector:pg16` di :5435 — bukan database
  dev, sehingga `migrate down` tidak pernah menyentuhnya).
- Migration `0054` diverifikasi **up → down → up** (54 → 53 → 54) di database bersih; kolom
  `routing_*`, `app_context_descriptors`, dan indeks unik parsialnya dikonfirmasi lewat `\d+`.
- Test baru: penolakan URL (metadata cloud, loopback, privat, link-local, IPv4-mapped, non-https,
  kredensial di URL), tanda tangan + principal sampai ke handler, retry hanya `read_only` dengan
  call id sama, 4xx tidak di-retry, error handler = observasi, `consequential` tetap parkir tanpa
  request; selector (50 tool tetap memilih yang benar, tangga skor pola/eksak/typo/awalan,
  singkatan pendek tetap eksak, urutan total & deterministik, fallback, document-search di luar
  anggaran, pin ≤2, pin tak dikenal diabaikan, pesan terkini mengalahkan riwayat); app context
  (pin == prefetch ditolak, >2 pin ditolak, prefetch non-read_only ditolak, tool tak dikenal
  ditolak, digest terkurasi + berpagar + menyebut fallback ke tool, `contextType` tak dikenal
  tetap jalan, prefetch ditolak Dispatch tetap jalan, arg divalidasi Dispatch, sanitasi
  deterministik, potong pada batas rune); loop agent (hanya tool terpilih sampai ke model,
  **system prompt identik antar giliran**, digest paling belakang di user prompt & tidak pernah
  di system prompt, run tanpa app context tidak berubah sama sekali, pin bertahan melawan
  anggaran, tool yang tidak ditawarkan tetap bisa dipanggil); dan satu test integrasi DB
  (routing + descriptor round-trip, upsert idempoten pada indeks unik parsial, soft-delete lalu
  daftar ulang).
- `redocly lint` bersih (`AgentToolRouting`, `AppContext*` schema + 2 path baru; `make
  openapi-lint` butuh Docker di dalam make yang tidak tersedia di distro WSL ini);
  `pnpm api:gen` diregenerasi.
- SDK: `tsc --noEmit` bersih, `node --test` **50/50** hijau (11 test webhook baru), `tsup`
  esm+cjs+dts hijau.

### Terbuka (sengaja)

- Belum dijalankan terhadap provider LLM sungguhan, jadi dua kriteria yang **perilaku model**
  (jawaban deiktik tanpa bertanya balik; model tidak menuliskan id internal) hanya terbukti pada
  mekanismenya: apa yang sampai ke prompt, dalam urutan apa, di dalam pagar apa.
- Belum ada UI untuk mengelola descriptor (memang Out di plan); endpoint org-scoped tersedia.
- Webhook belum diuji terhadap endpoint developer sungguhan lewat jaringan — semua test offline
  memakai `httpDoer` mock. Yang belum terbukti secara live: pemeriksaan alamat di dialer.
- Router berbasis model tetap Out (lihat Notes); selector deterministik ada di balik satu fungsi
  sehingga strategi kedua bisa ditambahkan tanpa mengubah pemanggil.
