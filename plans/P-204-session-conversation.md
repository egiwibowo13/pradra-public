# P-204 — Modul session: percakapan, riwayat, rolling summary, tool-result digest

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-200, P-141 (generative capability + prompt), P-143 (RAG), P-161 (agent runtime), P-145 (budget)
- Doc Ref: docs/36-developer-platform.md
- Started: 2026-07-30
- Finished: 2026-07-30

## Goal

Memberi Pradra primitif **percakapan**. Hari ini `POST /predict/{capability}` dan agent run
keduanya amnesia total — tiap panggilan berdiri sendiri. Tanpa ini, produk berbentuk chat tidak
bisa dibangun di atas Pradra.

## Scope

In:
- Modul baru `internal/modules/session`: `sessions` + `session_messages`.
- Session terikat ke satu capability (generative atau agent), scoped org/workspace, milik satu user
  atau satu subjek eksternal (`external_ref` untuk end-user produk yang bukan user Pradra).
- **`principal` (D6) melekat di session**, bukan dikirim ulang tiap giliran: session dibuat dengan
  `principal`, dan setiap run/dispatch yang lahir darinya mewarisinya. Klien **tidak boleh** bisa
  mengubah `principal` sebuah session yang sudah ada — kalau bisa, satu percakapan bisa
  diarahkan ulang ke data pelanggan lain di tengah jalan.
- Replay riwayat dengan **dua batas sekaligus**: jumlah pesan dan jumlah karakter.
- Rolling summary: pesan yang keluar dari jendela replay diringkas, ringkasan disisipkan ke prompt.
- Tool-result digest: ringkasan terpotong dari output tool tiap giliran, di-replay dalam pagar tag
  `<retrieved-data>` supaya pertanyaan lanjutan ("yang ketiga tadi") bisa dijawab.
- Retensi: job terjadwal yang mengosongkan digest, menghapus session tidak aktif, memurnikan
  session terhapus — semua jendela via env.
- Endpoint: create/list/get session, kirim pesan, list pesan, hapus.
- SDK TS: `pradra.sessions.*`.

Out:
- Streaming (P-205) — plan ini tetap request/response.
- Ekspor PDF transkrip.
- Judul otomatis session (bisa menyusul; awalnya judul dari pesan pertama terpotong).
- Page/app context (P-206).
- UI chat di `web/` (FE plan terpisah; API dulu).

Tidak boleh tersentuh (D5): `POST /predict/{capability}` tanpa `session_id` harus berperilaku
**persis** seperti sekarang — stateless, envelope sama, tidak ada kolom baru yang wajib.

## Desain

### Batas konteks

| Konstanta | Default | Alasan |
| --- | --- | --- |
| `MaxContextMessages` | 40 | plafon replay |
| `MaxContextChars` | 60 000 | batas biaya token saat giliran membawa digest besar |
| `MinContextMessages` | 2 | giliran terbaru **selalu** di-replay berapapun anggarannya |
| `SummaryKeepRecent` | 20 | jangan pernah meringkas yang masih di-replay verbatim |
| `SummaryMinNewMessages` | 6 | regenerasi ringkasan hanya saat cukup banyak yang menua |

Dua batas dipakai bersamaan karena satu batas saja gagal di dua arah berlawanan: batas jumlah
pesan saja meledak biayanya saat pesan membawa digest tool besar; batas karakter saja bisa
memotong sampai nol pada percakapan panjang.

### Rolling summary

Ringkasan ~250 kata disimpan di `sessions.context_summary` dengan watermark
`context_summary_upto_id`. Dibuat **best-effort** lewat panggilan model biasa — **kegagalannya
tidak boleh menggagalkan giliran**; giliran lanjut tanpa ringkasan.

### Tool-result digest

Tiap giliran asisten menyimpan digest JSON terpotong dari output tool-nya (plafon total + plafon
per-tool). Saat di-replay, digest ditempel ke pesan asisten itu **di dalam tag**, bukan sebagai
prosa. Kalau ditulis sebagai prosa, model meniru bentuknya dan mulai memuntahkan JSON mentah ke
jawaban user.

### Penempatan blok prompt

Ringkasan riwayat dan blok kontekstual ditempel **paling belakang**, setelah prefiks instruksi
statis yang panjang, supaya prefiks tetap identik byte-per-byte antar giliran dan tetap memenuhi
syarat prompt caching sisi provider.

## Tasks

- [x] Migration `0053`: `sessions` (capability_id, org_id, workspace_id, user_id nullable,
      external_ref, title, context_summary, context_summary_upto_id, status, timestamps, deleted_at)
      + `session_messages` (session_id, role, content, tool_digest jsonb, tokens, cost_usd,
      created_at) + index `(session_id, created_at)`.
- [x] `session` module: model/repository/service/http.
- [x] `BuildContext()` — replay dengan dua batas + sisipan ringkasan + digest bertag.
- [x] Integrasi generative: `predict` menerima `session_id` opsional → riwayat masuk prompt;
      tanpa `session_id`, jalur lama **tidak berubah sama sekali**.
- [x] Integrasi agent: `agents.run` menerima `session_id` opsional → goal dilihat dalam konteks
      percakapan; trace tetap per-run (session tidak menggantikan `agent_runs`).
- [x] Regenerasi ringkasan asinkron (pola drain-goroutine §6.6, non-blocking, gagal = warning).
- [x] Retensi terjadwal, batched (pola P-063 prediction history retention), jendela via env.
- [x] Biaya token session ikut ter-meter ke budget P-145 (tidak ada jalur biaya yang lolos).
- [x] OpenAPI tag `Sessions` + `pnpm api:gen` + SDK TS `sessions.*`.
- [x] Test: dua batas (pesan vs karakter, mana yang mengikat), `MinContextMessages` menang atas
      anggaran, ringkasan gagal → giliran tetap sukses, digest tidak bocor ke jawaban, retensi
      batched, session lintas-tenant menjawab not-found.

## Acceptance Criteria

- [x] `POST /predict/{capability}` **tanpa** `session_id` menghasilkan respons byte-identik dengan
      sebelum plan ini (uji regresi eksplisit).
- [x] Percakapan 3 giliran: giliran ke-3 bisa merujuk hal yang disebut di giliran ke-1.
- [ ] Percakapan melewati jendela replay → jawaban masih konsisten lewat ringkasan.
      *Mekanismenya terbukti (ringkasan disisipkan, watermark maju, blok summary-only tetap
      terkirim); "jawaban masih konsisten" adalah perilaku model dan belum diuji terhadap
      provider hidup.*
- [ ] Pertanyaan lanjutan tentang data yang hanya ada di hasil tool giliran sebelumnya (tidak
      diulang di teks jawaban) terjawab benar.
      *Digest terbukti tersimpan, terpotong deterministik, dan sampai ke prompt dalam pagar tag;
      "terjawab benar" belum diuji terhadap provider hidup.*
- [ ] Model tidak pernah menampilkan isi `<retrieved-data>` mentah ke user.
      *Pagar tag + instruksi larangan ada di header blok (code-owned, tidak bisa diedit
      per-capability) dan diuji; kepatuhan model belum diuji terhadap provider hidup.*
- [x] Layanan ringkasan mati → chat tetap jalan, hanya kehilangan memori jauh.
- [x] Session milik org lain menjawab `404`, bukan `403` (konvensi tidak-membocorkan-baris).
- [x] `principal` sebuah session tidak bisa diubah setelah dibuat (uji negatif eksplisit), dan
      diwariskan utuh ke setiap run + dispatch tool yang lahir dari session itu.
- [x] `go test ./...` hijau; migration up/down/up bersih.

## Notes

**Session bukan pengganti `agent_runs`.** Satu session bisa berisi banyak run. Trace per-run
(P-161) tetap sumber kebenaran audit; session hanya lapisan percakapan di atasnya.

**`external_ref` penting untuk produk pihak lain.** End-user aplikasi e-commerce bukan user
Pradra dan tidak boleh jadi user Pradra. Session harus bisa dimiliki oleh identitas milik produk
(`external_ref`), sementara batas tenant tetap dari API token produk itu. Tanpa ini, produk
terpaksa berbagi satu session untuk semua pelanggannya — bocor lintas end-user.

**Retensi bukan opsional.** Riwayat chat adalah data yang paling cepat tumbuh dan paling sering
berisi PII. Jendela retensi ada sejak hari pertama, bukan ditambal belakangan.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | TODO | Plan dibuat. Fase 2 — wajib untuk produk berbentuk chat, tidak dibutuhkan untuk produk agent/otomasi. |
| 2026-07-30 | DONE | Dibangun. Detail di bawah. |

### Apa yang dibangun

**Migration `0053`** — `sessions` (capability/org/workspace-scoped, `user_id` **atau**
`external_ref`, `principal` jsonb, `context_summary` + `context_summary_upto_id`, `status`,
`last_message_at`/`message_count` didenormalisasi untuk sweep retensi & listing) +
`session_messages` (`seq` monotonik + `UNIQUE(session_id, seq)`, `role`, `content`,
`tool_digest` jsonb, token/cost per giliran, `run_id`) + satu kolom `agent_runs.session_id`
(`ON DELETE SET NULL`). Verified up/down/up pada Postgres bersih (semua 53 migrasi dari nol).

`context_summary_upto_id` **sengaja bukan FK**: retensi bisa memurnikan baris watermark, dan
id menggantung terdegradasi anggun (ringkasan dibangun ulang) — sama hasilnya dengan
`ON DELETE SET NULL` tapi tanpa mesin tambahannya.

`seq` ada **selain** index `(session_id, created_at)` yang diminta plan: dua pesan satu giliran
masuk dalam satu transaksi dan bisa berbagi timestamp, dan urutan replay yang salah tidak bisa
dibedakan dari model berhalusinasi siapa mengatakan apa.

**Modul `session`** — `model.go` / `context.go` / `repository.go` / `service.go` / `summary.go` /
`retention.go` / `http.go`.

`BuildContext()` adalah fungsi murni (mudah diuji, tanpa DB): plafon pesan dulu (murah), lalu
anggaran karakter berjalan **dari yang terbaru** supaya giliran terakhir yang selamat, dengan
`MinContextMessages` **selalu menang** atas anggaran. `Context.BoundBy` melaporkan batas mana yang
mengikat (`messages`/`chars`/`floor`) supaya kejutan biaya bisa ditelusuri, bukan ditebak.

**Digest** dibangun dari slice terurut (`[]ToolResult`), bukan map: urutan iterasi map di Go acak,
dan digest yang memotong tool berbeda setiap giliran adalah memori yang berubah bentuk tanpa alasan
yang bisa dijelaskan. Plafon per-tool dan plafon total, dan **ukuran diukur pada entry final** —
preview truncation adalah string JSON, jadi escaping membuatnya lebih besar dari byte yang
dipreview; menganggarkan pada angka yang salah adalah cara digest "ber-plafon" melewati plafonnya.
Tool yang dipanggil dua kali disimpan sebagai `nama` dan `nama#2` — "yang ketiga tadi" harus tetap
resolve.

`StripTags()` dijalankan pada **apa yang direkam**, bukan hanya saat replay: tanpa itu pemanggil
bisa menyelundupkan blok `<retrieved-data>` palsu ke transkrip dan giliran berikutnya membacanya
sebagai data terpercaya.

### Keputusan yang berbeda dari sketsa plan

**`RecordTurn` sinkron, bukan pola drain-goroutine §6.6.** Plan menyebut §6.6 untuk retensi dan
ringkasan; transkrip **tidak** boleh ikut. Transkrip adalah *state percakapan*, bukan telemetri —
giliran yang mendarat di buffer adalah giliran yang tidak terlihat oleh request berikutnya, dan
percakapan akan kehilangan memori secara nondeterministik di bawah beban. Hanya regenerasi
ringkasan yang asinkron (drain-goroutine, buffer penuh = warning).

**Kegagalan tulis transkrip tidak menggagalkan giliran yang sudah dilayani** (log error, jawaban
tetap dikembalikan). Inferensi sudah dibayar; 500 di titik ini menagih pemanggil untuk jawaban yang
tidak pernah diterima, lalu ia retry dan bayar lagi. Harganya: satu giliran hilang dari memori.

**`session_id` masuk lewat metode baru `PredictInSession`, bukan mengubah tanda tangan `Predict`.**
`Predict` mendelegasikan dengan session nil, jadi setiap pemanggil pra-P-204 (agenttool, workflow,
batch, retraining) byte-identik tanpa disentuh — D5 dijaga secara struktural, bukan dengan disiplin.

**History ditambahkan SETELAH content filter input**, bukan sebelum. Teks yang di-replay sudah
difilter saat pertama kali dilayani (dan giliran yang di-withhold tersimpan sebagai pesan
withheld-nya, bukan teks yang ditandai), jadi memfilter ulang hanya bisa **mem-brick satu sesi
penuh** karena satu hit historis, tanpa menambah keamanan. Giliran saat ini tetap difilter.

**Blok percakapan ditempel di awal USER prompt** (= setelah system prompt statis yang panjang),
sesuai §"Penempatan blok prompt": prefiks tetap identik byte-per-byte antar giliran sehingga tetap
memenuhi syarat prompt caching sisi provider. Diuji eksplisit untuk agent (blok mendahului `GOAL`,
dan tidak pernah masuk system prompt — ia data, bukan instruksi).

**Cooldown kegagalan ringkasan (5 menit/sesi)** — tidak ada di plan, tapi tanpa itu kegagalan
*tidak* memajukan watermark sehingga **setiap giliran** mencoba lagi: satu outage provider berubah
menjadi satu panggilan model gagal tambahan per giliran di seluruh percakapan hidup, tepat saat
provider paling tidak mampu menanggungnya. Map cooldown dipangkas di atas 4096 entri supaya throttle
tidak jadi kebocorannya sendiri.

**`POST /sessions/{id}/messages` mendelegasikan ke `Responder`** (di-wire di `main.go` atas
`prediction.Service` + `agent.Service` menurut tipe capability). Jalur layanan **itu** yang merekam
giliran, jadi giliran tercatat **tepat sekali** baik pemanggil masuk lewat endpoint ini atau lewat
`/predict` langsung. Capability generative → 200 sinkron; capability agent → **202 + `run_id`**,
asinkronitas yang sama yang sudah dimiliki `POST /capabilities/{id}/agent-runs` — bukan yang baru.

### `principal` (D6) immutable

Dijaga **secara struktural, bukan dengan pemeriksaan runtime** yang bisa terlupa di endpoint
berikutnya: `principal` hanya ada di `CreateInput`; `UpdateInput` tidak punya field untuk
membawanya, dan `Repository.Update`'s SQL hanya menyebut `title` dan `status`. Di HTTP, `principal`
pada `PATCH` **ditolak 422**, bukan diabaikan — mengabaikannya diam-diam membuat pemanggil percaya
percakapan sudah di-rescope padahal tidak.

Pewarisan: run agent yang lahir dari sesi mengambil `principal` sesi dan **menolak** `principal`
per-run (422). Kalau diterima, satu request di tengah percakapan bisa mengarahkan ulang agent — dan
setiap tool handler yang dipanggilnya — ke data pelanggan lain, tanpa jejak di transkrip. Diuji
positif (diwariskan ke setiap dispatch) dan negatif (ditolak), plus tetap tidak pernah sampai ke
model (assertion terhadap payload prompt sungguhan, meneruskan pola `principal_test.go` P-201).

### Biaya

Tidak ada jalur biaya yang lolos. Giliran generative lewat jalur `/predict` yang sudah di-gate dan
di-meter P-145 (tak berubah). **Panggilan ringkasan** memakai model pinned capability itu sendiri,
jadi ia `Record` ke budget yang sama; `Check`-nya bersifat *advisory* — budget habis **melewatkan**
ringkasan, tidak menggagalkan percakapan, karena gilirannya sendiri sudah di-gate dan menghabiskan
sisa dolar untuk ringkasan bukan untuk jawaban adalah trade yang salah. Token/cost per giliran juga
tersimpan di `session_messages` sehingga biaya satu sesi bisa diaudit dari transkripnya sendiri.

### Verifikasi

- `go build` / `go vet` / `gofmt` / `go test ./...` hijau repo-wide.
- Uji unit baru: `session/context_test.go` (10) — dua batas & mana yang mengikat, floor menang atas
  anggaran (+ dilaporkan sebagai `floor`), summary difence, digest di dalam tag bukan prosa,
  truncation per-tool & total, urutan panggilan + tool berulang, fence palsu di-strip;
  `session/service_test.go` (16) — principal immutable (negatif), reserved key & oversize,
  cross-capability & cross-tenant → **404 bukan 403**, replay 3 giliran, ringkasan gagal → giliran
  tetap sukses & chat tetap jalan, ringkasan sukses → biaya ter-meter, budget habis → dilewati,
  floor `SummaryMinNewMessages`, retensi **batched** (1250 baris / batch 500 → 3 pass ber-LIMIT) +
  batch cap + window nol dilewati; `prediction/session_test.go` (6) — **uji regresi D5 eksplisit**
  (tanpa `session_id`: tidak ada lookup sesi, tidak ada tambahan prompt, tidak ada tulis transkrip),
  history diteruskan verbatim, giliran terekam dengan spend-nya, gagal muat history → giliran gagal,
  gagal tulis transkrip → jawaban tetap; `agent/session_test.go` (7) — run tanpa sesi tak berubah,
  pewarisan principal ke setiap dispatch, penolakan principal per-run, replay masuk USER prompt &
  mendahului goal, run gagal tidak merekam giliran.
- DB integration `session/repository_test.go` (7, skip tanpa `AIFORGE_DB_DSN`) dijalankan pada
  Postgres nyata: round-trip `principal` jsonb (dan NULL untuk yang tanpa principal), `Update` tidak
  bisa menyentuh principal, `seq` kontigu + spend di paruh assistant + digest selamat jsonb,
  **8 giliran konkuren tidak bentrok `seq`** (ini yang dibuktikan oleh `FOR UPDATE`), watermark
  subselect (termasuk watermark menggantung → replay sisanya, dan cap menyimpan ujung terbaru),
  statement retensi ber-LIMIT betulan + transkrip selamat dari sweep digest, dan **agent run
  mempertahankan trace-nya setelah sesi dimurnikan** (`session_id` jadi NULL, `status` utuh).
- Migration `0053` up → down → up bersih pada database bersih (53 migrasi dari nol, tanpa
  mengandaikan extension apa pun — §5).
- `make openapi-lint` (redocly) clean; `pnpm api:gen` diregenerasi (+462 baris).
- SDK TS: `pradra.sessions.{create,send,messages,get,list,update,delete}`, `predict(…, {sessionId})`,
  `agents.run(…, {sessionId})`. `npm run typecheck` + `npm test` hijau (33, +10 baru), termasuk
  assertion bahwa `predict` **tanpa** `sessionId` mengirim body pra-P-204 persis (tidak ada kunci
  `session_id`) dan bahwa `update` tidak punya jalan mengirim `principal`.

### Terbuka (sengaja)

- **Belum diuji terhadap provider LLM hidup**, jadi tiga AC yang berupa *perilaku model* tetap tidak
  dicentang (lihat catatannya di Acceptance Criteria). Yang terbukti adalah mekanismenya: apa yang
  masuk ke prompt, dalam urutan apa, dalam pagar apa.
- **UI chat di `web/` tidak dibangun** — plan menaruhnya di Out ("API dulu"). Tipe TS sudah
  diregenerasi, jadi FE plan terpisah tidak perlu menyentuh kontrak.
- Streaming (P-205), judul otomatis dari model, ekspor transkrip, dan page/app context (P-206) tetap
  di luar scope.
- Counter/cooldown ringkasan bersifat per-proses (sama seperti counter budget P-145): multi-replica
  akan mengulang sebagian panggilan ringkasan, tidak salah, hanya kurang hemat.
