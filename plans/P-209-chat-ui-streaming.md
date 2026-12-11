# P-209 — FE: chat UI (session + streaming SSE)

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-204 (session), P-205 (streaming SSE), P-141 (generative), P-161 (agent runtime)
- Doc Ref: docs/36-developer-platform.md § 7b, docs/27-ui-ux-guidelines.md, web/DESIGN.md
- Started: 2026-07-31
- Finished: 2026-07-31

## Goal

Memberi permukaan untuk dua kemampuan yang sudah jadi tapi tidak pernah terlihat: percakapan
(P-204) dan jawaban bertahap (P-205). Ini juga cara paling murah untuk **membuktikan** keduanya —
tiga kriteria penerimaan P-204/P-205 yang masih terbuka adalah perilaku model, dan sebuah chat
adalah alat uji yang paling langsung untuk itu.

## Scope

In:
- Halaman `/chat` (dan `/chat/:sessionId`): daftar session di kiri, transcript + composer di kanan.
- Membuat session terhadap capability **generative** atau **agent** (dua-duanya, karena keduanya
  didukung `session.Create`).
- Kirim turn lewat **endpoint streaming**, konsumsi SSE, render delta sebagai efek mengetik.
- Render event non-teks: `state` (retrieving / calling_tool / generating), `tool_call`,
  `tool_result`, `approval_required`, `done` (usage + biaya), `error`.
- Run agent yang parkir: tampilkan panggilan tool + argumennya, tautkan ke `/agent-runs/{id}` dan
  ke antrian approval yang sudah ada.
- Riwayat: muat transcript dari `GET /sessions/{id}/messages` saat membuka session lama.

Out:
- Chat untuk pengguna akhir produk (ini console operator; produk memakai SDK).
- Mengirim `principal` dari browser. Session console dibuat tanpa `principal`; blob D6 adalah
  identitas end-user **produk**, disuplai server produk, dan browser operator bukan itu.
- Mengedit `principal`/`external_ref` sesudah pembuatan (secara struktur memang tidak bisa).
- Upload lampiran, voice, markdown editor kaya.

Tidak boleh tersentuh: kontrak SSE dan endpoint non-streaming (plan ini murni konsumen).

## Keputusan desain yang mengikat

**1. Turn dikirim ke endpoint STREAM, bukan ke `POST /sessions/{id}/messages`.**

```
generative → POST /api/v1/predict/{capability}/stream   { inputs, session_id }
agent      → POST /api/v1/agents/{capability}/runs/stream { goal, session_id }
```

Transcript ditulis oleh **jalur serving**, bukan oleh endpoint session, jadi turn tetap tercatat
tepat sekali lewat jalur mana pun (P-204). `POST /sessions/{id}/messages` adalah jalur non-streaming
yang setara; memakainya di chat berarti membuang seluruh efek yang dibangun P-205.

**2. `EventSource` TIDAK bisa dipakai.** Ia tidak bisa mengirim header `Authorization` maupun body
POST, sementara auth kita adalah Bearer di header (§6.8, token di Zustand + `sessionStorage`).
Jadi: `fetch` + `response.body.getReader()` + parser frame kecil di
`features/chat/sse.ts`. Frame bisa terpotong di tengah chunk — buffer sampai `\n\n`, jangan parse
per chunk, atau delta terakhir hilang.

**3. Yang ditampilkan = yang datang.** Jangan pernah menyusun ulang jawaban dari sumber lain
setelah stream selesai. Platform menjamin *"yang disimpan = yang dikirim"*; kalau UI menimpa teks
hasil delta dengan `done.outputs`, jaminan itu jadi tidak bisa diuji dari sini. `done.outputs`
dipakai untuk metadata (usage, biaya, status), bukan untuk mengganti teks.

**4. `content_filtered` bukan error.** Bila `done.content_filtered = true`, tampilkan jawaban apa
adanya (sudah termasuk teks pengganti tetap) plus badge netral "sebagian ditahan filter konten".
Merah akan membuat perilaku yang benar terlihat seperti kegagalan.

**5. Run agent yang parkir menutup stream dengan rapi.** Itu bukan putus koneksi: setelah
`approval_required` datang, stream selesai secara normal. UI menampilkan kartu approval, bukan
spinner yang menggantung — dan menjelaskan bahwa run tetap hidup di sisi server.

**6. Klien putus tidak membatalkan run agent.** Kalau tab ditutup di tengah run, run tetap selesai
dan tercatat; jawabannya diambil dari `GET /agent-runs/{id}`. Saat membuka kembali session, UI
memuat transcript — bukan mencoba menyambung stream yang sudah tidak ada.

## Desain UI

```
┌ Sessions ────────┬ Transcript ─────────────────────────────┐
│ + New            │  user: Where is order 12345?            │
│ ● Order 12345 …  │  ▸ retrieving                            │
│   Refund policy… │  ▸ tool_call get_order → ok (120ms)      │
│   (archived)     │  assistant: It shipped on… ▌             │
│                  ├──────────────────────────────────────────┤
│                  │ [ tulis pesan…                    ] Kirim │
└──────────────────┴──────────────────────────────────────────┘
```

- Baris peristiwa (`state`/`tool_call`/`tool_result`) tampil sebagai jejak tipis, dapat dilipat —
  informatif saat debugging, tidak mendominasi percakapan.
- **`tool_result` tidak membawa payload** (keputusan P-205: hasil tool bisa besar dan bisa memuat
  data yang tidak boleh sampai ke pengguna akhir produk). UI menampilkan nama + durasi + ok/gagal,
  dan **jangan** menambahkan tombol "lihat hasil" — datanya memang tidak dikirim.
- Footer `done`: token in/out + `cost_usd`, halus. Session archived: composer nonaktif dengan
  alasannya, bukan hilang tanpa penjelasan.
- Composer: Enter kirim, Shift+Enter baris baru, tombol Stop saat streaming (abort → `break` pada
  reader, yang menutup koneksi; untuk generative itu benar-benar menghentikan generasi).

## Tasks

- [x] `features/chat/sse.ts`: parser SSE dari `ReadableStream` (buffer sampai `\n\n`, abaikan
      komentar keep-alive, event tak dikenal diteruskan apa adanya — bukan dibuang).
- [x] `features/chat/chat.ts`: session CRUD + list messages + `sendTurn()` yang memilih
      endpoint berdasarkan tipe capability.
- [x] `pages/chat/ChatPage.tsx` (+ `Turn.tsx`, `EventTrail.tsx`); daftar session, transcript dan
      composer jadi bagian dari `ChatPage`/`Conversation` — bukan file terpisah, karena ketiganya
      berbagi satu state machine streaming dan memisahnya hanya memindahkan prop.
- [x] Kartu `approval_required` → tautan ke `/agent-runs/{id}` dan `/agent-approvals`.
- [x] Nav: `Chat` di grup Generative AI; route `/chat` dan `/chat/:sessionId`.
- [x] Muat transcript saat membuka session; render `tool_digest` (bila ada) sebagai jejak, bukan
      sebagai prosa asisten.
- [x] Test vitest dengan `ReadableStream` palsu: delta terpotong antar chunk tetap utuh; komentar
      keep-alive tidak muncul sebagai teks; `error` RATE_LIMITED tampil sebagai pesan tanpa teks
      jawaban; `content_filtered` netral bukan merah; `approval_required` menutup stream dengan
      kartu; abort menghentikan pembacaan.
- [x] `pnpm tsc -b`, `vite build`, `eslint`, `vitest` hijau.

## Acceptance Criteria

- [x] Sebuah pertanyaan ke capability generative muncul bertahap, dan `done` membawa token + biaya.
      *(Mekanisme ter-test end-to-end lewat `ReadableStream` palsu; belum dijalankan terhadap
      provider LLM sungguhan.)*
- [ ] Turn kedua di session yang sama mengacu ke turn pertama (memori P-204 terbukti dari UI).
      **Perilaku model — butuh provider hidup.** Yang terbukti: kedua turn membawa `session_id`
      yang sama ke jalur serving, yang adalah seluruh kewajiban klien.
- [x] Run agent memperlihatkan `tool_call`/`tool_result` saat berjalan, lalu jawabannya.
- [x] Run yang parkir menampilkan kartu approval dan stream tertutup rapi — tanpa spinner
      menggantung.
- [x] Menutup tab di tengah run agent tidak membatalkannya: membuka kembali session menampilkan
      hasilnya dari transcript. *(Sisi klien: unmount hang up, transcript dimuat saat membuka
      session. Bahwa run-nya benar-benar selesai adalah perilaku server yang sudah dites di P-205.)*
- [x] Budget habis → pesan `RATE_LIMITED` dan **nol** teks jawaban.
- [ ] Teks di transcript setelah reload identik dengan gabungan delta yang tampil saat live.
      **Sengaja tidak dicentang: ini kriteria yang hanya bisa dibuktikan dengan provider hidup.**
      Yang dibangun adalah kondisi yang membuatnya *bisa* diuji — UI tidak pernah menulis ulang
      teks dari `done.outputs`, dan transcript tidak di-refetch setelah turn (dites), sehingga
      perbedaan antara keduanya akan terlihat saat reload, bukan tertutupi.

## Notes

**Kenapa ini juga alat uji.** P-204 dan P-205 menyisakan kriteria yang hanya bisa dibuktikan dengan
provider LLM sungguhan: apakah ringkasan menjaga jawaban tetap konsisten, apakah pertanyaan lanjutan
tentang data hasil tool terjawab, apakah model tidak pernah menggemakan `<retrieved-data>`. Ketiganya
adalah percakapan — dan setelah plan ini, mengujinya berarti mengetik, bukan menyusun `curl`.

**Kenapa `/chat` di grup Generative AI, bukan Automation.** Pengguna memulai dari "saya mau bicara
dengan capability", bukan dari "saya mau menjalankan agent". Agent kebetulan salah satu tipe
capability yang bisa diajak bicara.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-31 | TODO | Plan dibuat. Potongan FE M17 terbesar; P-204/P-205 sengaja menaruh UI di Out. |
| 2026-07-31 | DONE | Murni konsumen: nol perubahan Go, nol perubahan OpenAPI, kontrak SSE tidak tersentuh. |

**Apa yang dibangun.** `features/chat/sse.ts` (parser frame + `readSSE`), `features/chat/chat.ts`
(session CRUD, transcript, pemilihan capability, `sendTurn`), `pages/chat/{ChatPage,Turn,EventTrail}.tsx`,
nav `Chat` di grup Generative AI, route `/chat` dan `/chat/:sessionId`.

**Penemuan yang mengubah desain: `AbortController` saja tidak cukup untuk tombol Stop.**
Rancangan awal (dan kalimat di plan) mengandalkan abort → `break` pada reader. Test membuktikan itu
tidak berhenti: ketika loop sedang menunggu di `await reader.read()`, ia **tidak akan pernah**
mengevaluasi kondisi break sampai server mengirim sesuatu — dan sebuah stream yang idle tidak
mengirim apa-apa. Satu-satunya hal yang membangunkan read yang sudah menggantung adalah
`reader.cancel()`. Jadi `sendTurn` mengembalikan `SSEHandle { events, hangUp }` dan Stop memanggil
`hangUp()` (plus tetap `abort()` untuk merobohkan request-nya di layer yang menghormati signal).
Ini bukan detail test-only: pada stream sungguhan yang sedang berpikir lama, versi pertama akan
menampilkan tombol Stop yang tidak melakukan apa pun. Unmount (pindah percakapan / keluar halaman)
memakai jalur hang-up yang sama — stream yang tidak dibaca siapa pun adalah teks yang masih dibayar.

**Keputusan yang menahan beban.**

- **Transcript TIDAK di-refetch setelah turn** (dan itu dites, dengan menghitung request-nya).
  Membaca ulang akan mengganti hasil gabungan delta dengan teks tersimpan, sehingga selisih antara
  keduanya — justru hal yang halaman ini ada untuk membuktikan ("yang disimpan = yang dikirim") —
  jadi tidak mungkin terlihat. `done` hanya dibaca untuk metadata: usage, biaya, `content_filtered`,
  `run_id`.
- **Turn dikirim ke endpoint STREAM, bukan `POST /sessions/{id}/messages`** (dites lewat body yang
  benar-benar terkirim). Jalur serving yang menulis transcript, jadi turn tetap tercatat tepat
  sekali — memakai kembaran non-streaming hanya membuang seluruh P-205.
- **`EventSource` tidak dipakai sama sekali** (tidak bisa mengirim header `Authorization` maupun
  body POST). `authFetch` di `api/client.ts` di-export supaya stream memakai jalur auth + refresh
  single-flight yang **sama persis** dengan request lain; stream dengan logika refresh sendiri
  adalah bug sesi yang menunggu terjadi.
- **`principal` tidak pernah dikirim dari browser**, dan dialog "New conversation" mengatakannya
  terang-terangan alih-alih diam. Blob D6 adalah identitas end-user **produk**, disuplai server
  produk; mengarangnya di console berarti memasang identitas palsu pada setiap tool dispatch
  percakapan itu.
- **`content_filtered` netral, bukan merah** — jawaban yang ditahan filter adalah kontrol keamanan
  yang bekerja; merah membuat perilaku benar terlihat seperti kegagalan.
- **`tool_result` dirender sebagai nama + ok/gagal + durasi, dan tidak ada tombol "lihat hasil"**
  (dites dengan menegaskan tombol itu tidak ada). Payload-nya memang tidak ada di kabel: hasil tool
  bisa besar dan bisa memuat data yang tidak boleh sampai ke end-user produk.
- **Arti "Stop" berbeda per jalur, jadi kalimatnya juga berbeda.** `LiveTurn.kind` dibawa khusus
  untuk ini: generative → "hanging up ends the generation"; agent → run tetap jalan di server dan
  jawabannya diambil dari trace. Satu kalimat untuk keduanya pasti salah di salah satu arah.
- **Event yang tidak dikenal ditampilkan berdasarkan nama, bukan dibuang** (dites): event bersifat
  aditif dalam satu versi stream, dan menelannya membuat platform yang lebih baru terlihat rusak.
- **Kegagalan sebelum stream terbuka ≠ event `error`.** Non-2xx dilempar sebagai error request
  biasa (dites dengan 422), karena kegagalan bentuk-request memang dijawab sebagai HTTP normal
  sebelum baris status 200.
- **Field kontrak dipilih dengan aturan yang dinyatakan, bukan ditebak diam-diam.** Kotak chat
  adalah satu string; capability dengan >1 field wajib tidak bisa diisi olehnya. UI menulis
  "Sent as `<field>`" dan menyebutkan field wajib yang tidak terisi, jadi 422 dari server bukan
  kabar pertama. Tombol Send ditahan sampai capability-nya ter-resolve.

**Batasan yang diambil sadar.** Tidak ada endpoint daftar agent-capability se-workspace, dan plan
ini murni konsumen — jadi daftarnya dirakit dari `generative-capabilities` (flat) digabung
capability per-solution yang bertipe `agent`. Itu N+1 request terhadap jumlah solution, di-cache
TanStack Query. Menambah endpoint adalah keputusan backend, bukan keputusan plan FE.

**Verifikasi.** `pnpm tsc -b`, `pnpm build`, `pnpm eslint src` (5 warning, semuanya pre-existing
`react-refresh`; nol dari perubahan ini), `pnpm vitest run` hijau: **413 test (+19), 79 file.**
Test baru: 7 untuk parser (frame terpotong antar chunk, karakter multi-byte terbelah, komentar
keep-alive tidak pernah jadi teks, event tak dikenal diteruskan, frame terakhir tanpa baris kosong
penutup, frame rusak dilewati tanpa membuang sisa stream, `break` membatalkan reader) dan 12 untuk
halaman (stream + usage/biaya + body yang benar-benar terkirim; `RATE_LIMITED` tanpa satu pun teks
jawaban; `content_filtered` netral; `approval_required` menutup stream dengan kartu berisi argumen
persis dan tanpa spinner; tool result tanpa payload; Stop benar-benar membatalkan reader; turn kedua
membawa `session_id` yang sama; transcript tersimpan + `tool_digest` sebagai jejak; session archived
menolak turn dengan alasan; 422 sebelum stream terbuka; transcript tidak dibaca ulang).

**Belum dilakukan.** Tidak dijalankan di browser maupun terhadap provider LLM sungguhan — jadi dua
kriteria yang murni perilaku model (memori lintas turn, dan teks tersimpan == gabungan delta)
sengaja dibiarkan tidak tercentang. Yang selesai adalah alat ujinya: ketiga kriteria terbuka
P-204/P-205 sekarang diuji dengan mengetik, bukan dengan menyusun `curl`.
