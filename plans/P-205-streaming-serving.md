# P-205 — Streaming serving path (SSE) untuk generative & agent

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-200, P-204 (session), P-141 (generative), P-142 (content filter), P-161 (agent runtime), P-145 (budget)
- Doc Ref: docs/36-developer-platform.md, docs/22-api-design.md
- Started: 2026-07-30
- Finished: 2026-07-30

## Goal

Membuat jawaban keluar bertahap (efek mengetik) dan progres agent terlihat saat berjalan, tanpa
melemahkan satupun gerbang yang hari ini berjalan di jalur non-streaming.

## Scope

In:
- `POST /predict/{capability}/stream` (SSE) untuk capability generative.
- `POST /agents/{capability}/runs/stream` (SSE) untuk agent run.
- Kontrak event SSE yang stabil dan berversi.
- **Redaktor stream**: content filter P-142 diterapkan ke tiap delta lewat buffer, bukan hanya ke
  teks final.
- Persistensi: teks yang tersimpan di history/session **persis** yang dikirim ke klien.
- SDK TS: async iterator (`for await (const ev of pradra.stream(...))`).

Out:
- WebSocket (SSE cukup untuk satu arah; WS menambah masalah proxy/ingress).
- Streaming untuk klasik ML `predict` (tidak masuk akal — satu skor).
- Streaming tool output parsial.
- UI chat di `web/` (FE plan terpisah).

Tidak boleh tersentuh (D5): endpoint non-streaming existing dan seluruh envelope-nya; content
filter P-142; budget check P-145; pin model P-140.

## Kontrak event

| Event | Isi | Kapan |
| --- | --- | --- |
| `state` | `retrieving` \| `calling_tool` \| `generating` | perubahan fase |
| `tool_call` | nama tool yang akan dipanggil | sebelum dispatch |
| `tool_result` | nama, `is_error`, `duration_ms` — **bukan** payload | setelah dispatch |
| `delta` | potongan teks (sudah lewat redaktor) | selama generasi |
| `approval_required` | `run_id`, nama tool, argumen | run parkir |
| `done` | `usage`, `cost_usd`, `run_id`/`message_id` | terminal |
| `error` | `code`, `message`, `request_id` | terminal |

`tool_result` sengaja tidak membawa payload: isinya bisa besar dan bisa mengandung data yang
tidak boleh sampai ke klien end-user produk. Klien cukup tahu tool selesai.

## Keputusan yang mengikat

**Streaming tidak pernah fallback antar-provider.** Delta sudah sampai ke klien; mengulang dari
provider lain akan menggandakan teks. Kegagalan transient di-retry **di dalam** satu adapter, atau
berakhir sebagai event `error`. (Ini juga konsisten dengan pin model P-140 — lihat P-200 Notes.)

**Budget dicek sebelum byte pertama.** `budget.Check` berjalan di awal, sama seperti jalur
non-streaming. Tidak boleh ada kasus "sudah terlanjur mengalir jadi dibiarkan".

**Content filter berjalan pada aliran, bukan hanya di akhir.** Redaktor menahan buffer kecil
(cukup untuk pola terpanjang yang dikonfigurasi) dan **wajib di-flush sebelum event non-`delta`
apapun dikirim** — kalau tidak, potongan yang seharusnya ditahan bisa lolos tepat sebelum `done`.
Bila filter output kena, klien menerima teks pengganti tetap yang sama seperti jalur
non-streaming + `content_filtered: true` di `done`.

**Yang disimpan = yang dikirim.** History/session menyimpan hasil setelah redaksi, bukan teks
mentah dari model. Audit harus mencerminkan apa yang benar-benar dilihat user.

## Tasks

- [x] Helper SSE di `internal/pkg/httpserver` (header, flush, keep-alive comment, deteksi klien
      putus lewat `r.Context().Done()`).
- [x] Streaming di adapter `modeladapter` (`GenerateStream`) — opsional per-adapter; adapter yang
      tidak mendukung mendegradasi jadi satu `delta` besar, bukan error.
- [x] `generative` streaming predictor: retrieval → prompt → stream → redaktor → persist.
- [x] `agent` streaming: emit `state`/`tool_call`/`tool_result`/`approval_required` dari loop yang
      **sudah ada** (`executor.go` hanya menumbuhkan hook emit, bukan logika baru).
- [x] Redaktor stream berbuffer + flush-sebelum-event-non-delta.
- [x] Akumulasi teks lintas iterasi untuk persistensi (yang tersimpan = gabungan semua delta yang
      terkirim, bukan hasil iterasi terakhir).
- [x] Klien putus di tengah: **agent run tetap diselesaikan & dicatat**, generative dibatalkan —
      dipilih per-jalur dan didokumentasikan (lihat Status Log).
- [x] SDK TS async iterator + contoh.
- [x] OpenAPI: dokumentasikan endpoint SSE + skema event; `openapi-lint` bersih.
- [x] Test: redaktor menahan pola yang terpecah antar-delta, flush sebelum `done`, budget habis →
      `error` sebelum delta pertama, adapter tanpa stream → satu delta, teks tersimpan == teks
      terkirim, klien putus.

## Acceptance Criteria

- [x] Jawaban generative keluar bertahap; `done` membawa `usage` + `cost_usd`.
- [x] Pola terlarang yang **terpecah di antara dua delta** tetap tertahan (uji eksplisit — ini
      kegagalan paling mudah lolos).
- [x] Budget habis → event `error` dengan kode `RATE_LIMITED`, **nol** delta terkirim.
- [x] Run agent yang parkir mengirim `approval_required` lalu menutup stream dengan rapi.
- [x] Teks di `session_messages`/prediction history identik dengan gabungan delta yang diterima klien.
- [x] Endpoint non-streaming existing tidak berubah perilakunya (uji regresi).
- [ ] Melewati nginx/ingress konfigurasi VPS (P-090) tanpa buffering yang mematikan efek stream —
      **belum diverifikasi terhadap kotak nyata**. `web/nginx.conf` sudah diberi `proxy_buffering
      off` + `proxy_http_version 1.1` + `Connection ""` + `proxy_read_timeout 600s`, dan backend
      mengirim `X-Accel-Buffering: no` per-response (dipakukan test) — tapi belum dijalankan lewat
      edge proxy VPS sungguhan.

## Notes

**Kenapa SSE, bukan WebSocket.** Satu arah sudah cukup; SSE lewat HTTP biasa, jadi ingress,
auth Bearer, rate limit, dan audit yang sudah ada berlaku tanpa jalur khusus. WS menuntut
penanganan proxy/timeout tersendiri untuk keuntungan yang tidak dibutuhkan di sini.

**Buffering proxy adalah risiko nyata.** `proxy_buffering off` (atau ekuivalennya) di nginx VPS
wajib diverifikasi. Tanpa itu semua kode benar tapi user tetap melihat jawaban muncul sekaligus.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | TODO | Plan dibuat. Fase 2. |
| 2026-07-30 | DONE | Dibangun. Detail di bawah. |

### Apa yang dibangun

**Streaming adalah TRANSPORT, bukan jalur serving kedua.** `prediction.Service`
dipecah jadi `prepare()` (route lookup → validasi kontrak → gerbang budget P-145 →
replay sesi P-204) dan `complete()` (metric → prediction history → spend →
transcript). `PredictInSession` dan `PredictStreamInSession` memanggil **fungsi yang
sama** — jadi tidak ada gerbang yang bisa berlaku di satu transport dan lupa di
transport lain, dan itu dijamin karena hanya ada satu salinannya, bukan karena dua
salinan dijaga tetap sama.

- `internal/pkg/httpserver/sse.go` — writer SSE (header, flush tiap event, keep-alive
  comment 15s, deteksi putus lewat `r.Context().Done()`), plus **kontrak event**
  (nama event + payload) yang dipakai bersama jalur generative dan agent sehingga satu
  parser klien membaca keduanya. Tulisan diserialisasi mutex karena ticker keep-alive
  menulis dari goroutine-nya sendiri; dua frame yang saling menyisip = stream tak
  terparse. `X-Accel-Buffering: no` adalah header yang menanggung beban: nginx
  membuffer response proxy secara default, yang menahan semua delta sampai response
  selesai — kode benar, dan user tetap melihat jawaban muncul sekaligus.
- `modeladapter/stream.go` — `StreamingAdapter` opsional (anthropic + openai), plus
  `GenerateStreaming()` yang **mendegradasi** adapter tanpa stream jadi satu delta
  besar. Self-hosted sengaja TIDAK mengklaim streaming (runtime Python belum punya
  endpoint-nya; mengklaimnya akan mengubah setiap stream self-hosted jadi provider
  error). `stream_options.include_usage` diminta ke OpenAI — tanpa itu panggilan
  streamed melapor 0 token, dan generative yang tak terukur adalah lubang budget.
- `generative/redactor.go` + `predictor_stream.go` — redaktor menahan ekor kecil,
  `Flush()` wajib sebelum event non-`delta`, dan **teks yang dirilis adalah yang
  disimpan**.
- `agent/stream.go` + hook di `executor.go` — emit `state`/`tool_call`/`tool_result`/
  `approval_required`/`delta`. `executor.go` hanya tumbuh titik emit; urutan guardrail,
  logika loop, dan trace tidak berubah.
- Endpoint: `POST /predict/{capability}/stream`, `POST /agents/{capability}/runs/stream`.
- SDK: `pradra.predictStream(...)` dan `pradra.agents.stream(...)` sebagai async
  iterator; `break` menutup koneksi.

### Keputusan yang diambil saat implementasi

1. **Redaktor menahan ekor, DAN memeriksa teks penuh saat flush.** Per-delta ia
   memeriksa jendela `tail(released, hold) + pending` — cukup untuk menangkap pola yang
   sepenuhnya berada di teks yang belum dirilis (kasus pecah antar-delta) maupun yang
   menyeberangi titik rilis sampai satu hold. Saat `Flush()` ia memeriksa **seluruh**
   teks, sama seperti jalur non-streaming, karena sebuah pola bisa cocok pada rentang
   yang lebih panjang dari hold. `hold` diturunkan dari panjang pola terpanjang (×2,
   min 64B, maks 4096B) dan **nol ketika tidak ada pola output** — capability tanpa
   filter tidak boleh membayar latensi satu hold untuk pemeriksaan yang tak pernah
   berjalan, dan untuk jawaban pendek hold itu adalah seluruh response.
2. **Kena filter di tengah stream: prefix yang sudah keluar tetap berdiri, sisanya
   ditahan, pesan pengganti tetap ditambahkan sebagai delta terakhir.** Byte yang sudah
   sampai klien tidak bisa ditarik kembali; yang bisa dijamin adalah **yang disimpan ==
   yang dikirim**, sehingga audit mencerminkan apa yang benar-benar dilihat user. Kena
   di delta pertama menghasilkan stream yang isinya identik dengan response
   non-streaming.
3. **Potongan dirilis hanya pada batas rune.** Memotong di tengah karakter multi-byte
   membuat encoder JSON menggantinya dengan U+FFFD — dan teks rusak itulah yang lalu
   ikut tersimpan sebagai transcript.
4. **Stream yang diputus di tengah tetap mengembalikan usage parsial dari adapter.**
   `GenerateStream` mengembalikan `(hasil-parsial, err)`, bukan hasil kosong: pemanggil
   yang menghentikan stream sendiri (kena filter, klien hilang) tetap sudah
   membelanjakan token itu dan harus membukukannya.
5. **Klien putus — dua perilaku berbeda, sengaja.** Agent run **diselesaikan** (context
   di-`WithoutCancel`): trace adalah state run, run berlubang tidak auditable, dan tool
   `reversible_write` yang sudah jalan tidak bisa dibatalkan dengan menutup socket.
   Jawabannya diambil lewat `GET /agent-runs/{id}`. Generative **dibatalkan**: tidak
   punya trace wajib maupun efek samping, jadi berhenti menghasilkan teks yang tak akan
   dibaca adalah pilihan yang benar. Pencatatan jalur generative memakai
   `context.WithoutCancel` supaya klien yang menutup semilidetik setelah delta terakhir
   tidak menghapus turn dari transcript.
6. **Agent tidak mengalirkan token model.** Setiap giliran model adalah satu objek JSON
   aksi, bukan prosa: mengalirkannya akan membocorkan protokol control-plane ke end user
   produk dan menampilkan argumen tool setengah jadi seolah-olah itu jawaban. Jawaban
   final dikirim sebagai **satu** `delta` sebelum `done`, jadi satu parser klien tetap
   membaca kedua stream.
7. **`tool_result` tanpa payload, `tool_call` tanpa argumen — tapi `approval_required`
   MEMBAWA argumen.** Dua yang pertama bisa memuat data pelanggan produk dan stream ini
   bisa berakhir di browser pelanggan itu. Yang ketiga ditujukan ke approver (principal
   Pradra dengan hak manage) yang harus melihat persis apa yang akan dieksekusi.
8. **Run yang parkir menutup stream.** Approval bisa menunggu sehari; menahan socket
   selama itu bukan stream, itu kebocoran. Klien menerima `step_id` di event lalu
   approve/reject dan membaca hasilnya.
9. **Kegagalan bentuk-request dijawab HTTP biasa, sebelum stream dibuka.** Klien tidak
   boleh harus mem-parse event stream untuk tahu body-nya salah. Setelah status line 200
   terkirim, semua kegagalan jadi event `error` terminal dengan kode yang sama persis
   dengan yang akan dikirim endpoint JSON (budget habis tetap `RATE_LIMITED`).
10. **Klasik ML dan embedding ditolak.** Satu skor tidak datang bertahap, dan vektor
    separuh bukan jawaban yang lebih kecil melainkan jawaban yang salah. Extraction
    dilayani tapi **tanpa delta**: objek JSON separuh terparse bukan jawaban parsial.
11. **Kode domain baru `CodeModelUnavailable`.** Jalur JSON selalu menjawab 503
    MODEL_UNAVAILABLE lewat error sentinel; jalur streaming melaporkan kondisi yang sama
    di dalam sebuah event, yang butuh kode domain agar `describeError` bisa memetakannya.

### Verifikasi

- `go build ./...`, `go vet ./...`, `gofmt` bersih; `go test ./internal/...` hijau.
- Test baru: redaktor (pola terpecah, blok di delta pertama, flush merilis ekor, tanpa
  pola tidak menahan, tidak memotong rune, rentang panjang tertangkap saat flush),
  predictor generative streaming (delta + tersimpan==terkirim, degradasi satu delta,
  input filter tanpa panggil model, pola terpecah, klien hilang menghentikan generasi,
  embedding ditolak), prediction (budget habis → nol delta, kontrak divalidasi,
  transcript == delta, spend dibukukan, predictor non-stream ditolak, dispatch menolak
  klasik ML, **regresi jalur non-streaming**), frame di atas kabel lewat httptest
  (`event: delta` + `event: done` dengan usage/cost; budget habis → `event: error`
  `RATE_LIMITED` tanpa satu pun `event: delta`; body rusak → 400 tanpa stream dibuka),
  agent (urutan event lengkap, parkir mengirim `approval_required` + step id dan call
  belum dieksekusi, klien putus tidak membunuh run, run tanpa penonton tetap sama),
  adapter (SSE anthropic/openai, usage dirakit lintas frame, degradasi, usage parsial
  saat abort, provider error muncul), dan SSE writer (header anti-buffering, tulis
  setelah putus, kode error streamed == kode JSON).
- `redocly lint` bersih (via `npx`; `make openapi-lint` butuh Docker yang tidak
  tersedia di distro WSL ini); `pnpm api:gen` diregenerasi.
- SDK: `tsc --noEmit` bersih, `node --test` 39/39 hijau (6 test streaming baru:
  urutan delta lewat frame yang dipotong di tengah + comment keep-alive, event `error`
  di-*yield* bukan di-*throw*, stream yang tak pernah terbuka melempar `ApiError`,
  progres agent + parkir, event tak dikenal tidak ditelan, `break` menutup koneksi),
  `tsup` esm+cjs+dts hijau.

### Terbuka (sengaja)

- Belum dijalankan terhadap provider LLM sungguhan — semua test streaming offline
  memakai adapter/HTTP mock. Yang terbukti adalah mekanismenya: apa yang keluar, dalam
  urutan apa, ditahan sampai kapan.
- Belum dilewatkan nginx/edge VPS sungguhan (kriteria terakhir belum dicentang).
- Tidak ada UI chat di `web/` (Out di plan). Tipe sudah diregenerasi, jadi rencana FE
  terpisah tidak perlu perubahan kontrak.
- `X-Pradra-Stream-Version` masih "1" tanpa negosiasi versi; klien yang tak mengenali
  sebuah event wajib mengabaikannya (event bersifat aditif dalam satu versi).
