# P-203 — Knowledge code-first: sumber dari file + retrieval hybrid + tool pencarian

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-200, P-143 (knowledge/RAG pgvector), P-140 (embedding adapter), P-160 (tool registry), P-081 (upload multipart + presigned pattern)
- Doc Ref: docs/36-developer-platform.md, docs/future/05
- Started: 2026-07-29
- Finished: 2026-07-29

## Goal

Membuat RAG Pradra bisa dipakai produk lain untuk dokumen mereka sendiri: sumber dari **file**
(bukan hanya teks inline), retrieval yang tidak kehilangan istilah persis, dan pencarian yang
bisa dipanggil **agent sebagai tool** — bukan hanya di-bind ke satu generative capability.

## Masalah yang ditutup

**Koreksi terhadap catatan lama.** `CLAUDE.md` menyebut sumber knowledge "inline text only".
Pembacaan kode menunjukkan lebih maju dari itu: `knowledge/http.go:268` (`readIngestContent`) **sudah
menerima `multipart/form-data` part `file`** di `POST /knowledge-sources/{id}/ingest`. Jadi `.txt`
dan `.md` **sudah jalan hari ini**. Yang belum ada adalah ekstraksi format biner, penyimpanan file
asli, dan nomor halaman — bytes-nya sekarang langsung di-`string(b)`, sehingga PDF masuk sebagai
byte sampah lalu di-embed sebagai sampah.

Sisa masalah modul `knowledge` (P-143): retrieval hanya **exact KNN cosine**, dan hasilnya hanya
bisa dipakai lewat `capability_retrieval_configs` (satu source di-pin ke satu generative
capability). Akibatnya:

1. PDF/DOCX masuk sebagai teks rusak tanpa peringatan apapun.
2. Pencarian nomor part, kode error, judul bab persis sering tenggelam — embedding bagus untuk
   parafrase, buruk untuk token langka.
3. Satu chunk terbaik dikembalikan tanpa tetangganya, jadi prosedur 5 langkah sering keluar
   langkah 4 saja tanpa 1–3.
4. Agent tidak bisa memutuskan sendiri kapan mencari dokumen.

## Scope

In:
- **Deteksi & ekstraksi format** pada jalur multipart yang sudah ada: `.md`/`.txt`/`.csv` (hari ini
  sudah benar, tinggal dieksplisitkan) + `.pdf` text-layer. Tipe tak dikenal ditolak 422, **bukan**
  diperlakukan sebagai teks.
- Simpan file asli ke object storage (key dibuat server-side) supaya bisa di-reingest ulang tanpa
  meminta developer mengunggah lagi, dan supaya `page_number` punya sumber.
- Gerbang kualitas PDF: rata-rata < 120 karakter/halaman ⇒ tandai `flagged` dengan alasan
  "text layer kosong, butuh OCR" — **jangan** meng-embed hasil ekstraksi sampah.
- Retrieval hybrid: pass vektor + pass leksikal, digabung (vektor menang saat tabrakan).
- Neighbour expansion: ±N chunk di sekitar seed, digabung per-dokumen, skor tetangga = skor seed
  terdekat dikurangi peluruhan per langkah.
- Urutan hasil: dokumen ber-skor terbaik dulu, chunk **dalam** dokumen tetap urut baca.
- Prefiks sitasi `[Judul Dokumen - Halaman N]` per chunk + `url` untuk link markdown.
- Tool bawaan `native.knowledge_search` di `agenttool` (per-source, `source_id` di `backing_ref`).
- Scan injeksi pada konten yang di-retrieve: chunk terjaring **di-drop**, jumlahnya diaudit, model
  diberitahu ada yang ditahan.
- SDK: `pradra.knowledge.upsert()` / `ingest()` / `search()`.

Out:
- OCR (halaman gambar). Gerbang kualitas menandai, tidak memperbaiki. → plan lanjutan.
- Deteksi layout/kolom/tabel, reading-order reconstruction (pipeline berat Rain). → plan lanjutan.
- Reranker model.
- ANN index (exact KNN dulu, sesuai keputusan P-143).
- `source_filter` sebagai argumen tool — **sengaja ditolak** (lihat Notes).

Tidak boleh tersentuh (D5): `knowledge.Retrieve` sebagai `generative.Retriever` untuk capability
yang sudah bind (perilaku lama harus identik bila fitur baru tidak dipakai), pinning
`(source_id, source_version)`, aturan PII `flagged` tidak bisa di-retrieve, batas tenant struktural
di `Bind`.

## Desain retrieval

```
        seed vektor                              seed leksikal
1 - (Embedding <=> query_vec)          jumlah term cocok / total term
        └──────────── merge (vektor menang saat id sama) ────────────┘
                                │
              perluas tetangga: ±contextWindow chunk, digabung per dokumen
                                │
              ambil tetangga dengan FILTER TENANT YANG SAMA PERSIS
              (tetangga tidak pernah boleh memperlebar akses)
                                │
              potong di maxContextChunks, lalu urutkan:
                • dokumen ber-skor terbaik dulu
                • di dalam dokumen, urut ChunkIndex (urut baca)
```

Mode `comprehensive` (dipilih model saat user minta "semua langkah") menukar
`contextWindow`/`maxContextChunks` ke pasangan nilai yang lebih lebar.

Pass leksikal fase ini: pencarian term sederhana atas `content` (Postgres `ILIKE`/`websearch_to_tsquery`
— diputuskan saat implementasi berdasar ukuran korpus). `pg_trgm` **tidak boleh diasumsikan ada**
(CLAUDE.md §5: Postgres produksi tidak punya); kalau dipakai, migration harus
`CREATE EXTENSION IF NOT EXISTS` secara eksplisit.

## Tasks

- [x] Migration `0052`: kolom sumber file di `knowledge_sources` (`storage_key`, `mime`, `bytes`,
      `page_count`), index pendukung pass leksikal, kolom `chunk.page_number` bila belum ada.
- [x] Perluas `readIngestContent` yang **sudah ada**: deteksi tipe dari nama file + sniff isi,
      simpan byte asli ke object storage (key **server-side** di bawah prefiks workspace — aturan
      P-081, key dari caller ditolak 422), lalu ekstraksi. Tipe tak dikenal → 422.
- [x] Ekstraktor teks: `.md`/`.txt`/`.csv` langsung; `.pdf` text-layer + gerbang kualitas 120 char/hal.
- [x] Naikkan/klarifikasi `maxIngestBytes` untuk file biner (nilai sekarang dipilih untuk teks inline).
- [x] Retrieval hybrid + merge + neighbour expansion + urutan per-dokumen.
- [x] Prefiks sitasi + `url` per chunk.
- [x] `native.knowledge_search` di `agenttool` (`backing_ref: {kind, source_id, source_version?}`)
      + `DocumentSearcher` interface + adapter di `cmd/aiforge`.
- [x] Scan injeksi konten retrieved + audit jumlah yang di-drop + catatan ke model.
- [x] Config `rag.*`: `searchLimit`, `contextWindow`, `maxContextChunks`, `comprehensiveWindow`,
      `comprehensiveMaxChunks` (dokumentasikan di `docs/LOCAL_DEV.md`).
- [x] SDK TS: `knowledge.upsert/ingest/search`.
- [x] OpenAPI + `pnpm api:gen`; FE `/knowledge` dapat upload file + tampilan `flagged` beralasan.
- [x] Test: merge vektor/leksikal, tetangga tidak melebarkan tenant, urutan per-dokumen, gerbang
      PDF kosong, chunk terinjeksi di-drop, tool `knowledge_search` menolak source lintas-workspace.

## Acceptance Criteria

- [x] Unggah `.txt`/`.md` yang hari ini sudah jalan menghasilkan chunk **identik** setelah plan ini
      (uji regresi — jalur ini sudah dipakai, tidak boleh berubah diam-diam).
- [x] File `.docx`/biner tak dikenal ditolak `422` dengan pesan jelas, **bukan** di-embed sebagai teks.
- [x] PDF SOP diunggah → status `ready` → pencarian mengembalikan chunk dengan
      `[Judul - Halaman N]` dan `url`. **Didorong live** lewat server + Postgres + MinIO sungguhan
      (embedding lewat stub `/embed`, karena kredensial provider tidak ada): 3 chunk, 3 halaman,
      `storage_key` server-side, sitasi `[pump-sop.pdf - Page 2]`, dan URL presigned mengunduh PDF
      asli (HTTP 200, 2352 byte, magic `%PDF`).
- [x] PDF hasil scan tanpa text-layer → `flagged` dengan alasan eksplisit, **tidak** ada embedding
      sampah yang tersimpan.
- [x] Query berisi nomor part/kode error persis menemukan chunk yang benar meski peringkat
      vektornya rendah (kasus uji eksplisit membandingkan hasil hybrid vs vektor-saja).
- [x] Prosedur multi-langkah kembali utuh berurutan, bukan potongan langkah tengah.
- [x] Tetangga yang ditarik tidak pernah berasal dari workspace/source/versi lain (uji negatif).
- [ ] Agent bisa memutuskan sendiri memanggil `knowledge_search` dan mengutip halaman di jawabannya.
      Registry-nya **didorong live** (tool tanpa `source_id` ditolak 422; dengan `source_id` +
      `source_version` diterima), dan jalur dispatch + lingkup + sitasi diuji. **Keputusan model
      belum** — butuh provider LLM sungguhan (posture sama seperti P-141–162).
- [x] Capability generative yang sudah bind sebelum plan ini: hasil retrieval-nya **identik**
      bila konfigurasi hybrid dimatikan (default aman).
- [x] `go test ./...` hijau.
- [x] Migration `0052` up/down/up bersih di Postgres asli (pgvector:pg16 ephemeral): 52 up,
      `down 1` → versi 51, up lagi → 52; kolom/index diverifikasi lewat `\d+`. Test integrasi DB
      (`knowledge/repository_test.go`) hijau melawan DB sungguhan, dan `go test ./... -p 1` dengan
      `AIFORGE_DB_DSN` terpasang hijau repo-wide.

## Notes

**Kenapa satu tool per source, bukan satu `rag_search` dengan argumen `source_filter`.** Arsitektur
rujukan memecahnya justru setelah mencoba yang sebaliknya: dengan `source_filter`, model harus
menebak nilai filter yang benar, dan tebakan salah berubah jadi pencarian seluruh korpus yang
dilaporkan sebagai "dokumen mereka". Satu tool = satu source membuat lingkup jadi properti
konfigurasi, bukan properti tebakan model.

**Scope yang tidak boleh melebar tanpa alasan.** Aturan turunan dari rujukan yang layak ditegakkan
di implementasi: nama/lingkup yang tidak me-resolve ke apapun **tidak boleh** melebar jadi
pencarian tanpa lingkup — kembalikan catatan "tidak ada dokumen terkait". Diam lebih baik daripada
menyajikan dokumen orang lain sebagai milik mereka.

**Ambiguitas.** Bila user menyebut dokumen dengan nama, nama cocok ke ≥2 record, dan chunk datang
dari lebih dari satu record → kembalikan `ambiguous: true` + kandidat, **tanpa chunk**. Menggabung
dua manual jadi satu prosedur adalah kegagalan yang tidak terlihat.

**OCR sengaja di luar.** Pipeline OCR+layout adalah plan tersendiri yang besar. Gerbang kualitas di
plan ini memastikan ketiadaannya **terlihat** (`flagged` beralasan) daripada berubah jadi jawaban
percaya diri di atas teks sampah.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | TODO | Plan dibuat. Fase 1, bisa jalan paralel dengan P-201/P-202. |
| 2026-07-29 | DONE | Dibangun penuh kecuali tiga verifikasi live (lihat Acceptance). Detail di bawah. |

### Apa yang dibangun

**Migration `0052`.** `knowledge_sources` +`storage_key`/`original_filename`/`mime`/`bytes`/
`page_count`; `knowledge_chunks` +`page_number`; GIN index `to_tsvector('simple', content)` untuk
pass leksikal; index `(source_id, source_version, ordinal)` untuk range tetangga;
`capability_retrieval_configs` +`hybrid`/`context_window` (**dua-duanya default off** - itulah yang
membuat binding lama mengembalikan chunk yang persis sama). `'simple'`, bukan `'english'`: seluruh
alasan pass leksikal ada adalah token langka (nomor part, kode error), dan stemmer justru
menghancurkannya. Tidak butuh extension - `to_tsvector`/`to_tsquery` inti Postgres (CLAUDE.md §5).

**Ekstraksi (`extract.go`).** `DetectFormat` memutuskan dari **nama + byte**, dan byte menang:
`.docx` (zip `PK`) ditolak, `.txt` yang isinya biner juga ditolak, `.pdf` tanpa header `%PDF-`
ditolak. Penolakan terjadi **sinkron** di `Ingest` sebelum status pindah ke `ingesting`, jadi
pemanggil dapat 422 yang bisa ditindaklanjuti, bukan source yang gagal beberapa menit kemudian.
PDF dibaca lewat `rsc.io/pdf` (pure-Go, tanpa dependensi transitif) di balik `recover()` - pustaka
itu panik pada file rusak, dan itu harus jadi 422, bukan proses mati. Gerbang kualitas: rata-rata
di bawah 120 karakter/halaman menghasilkan `ErrTextLayerEmpty`, source jadi `flagged` **dengan
alasan**, dan tidak ada satu pun embedding sampah tersimpan.

**Satu temuan nyata dari test, bukan dari review:** PDF menulis spasi sebagai *advance*, bukan
glyph - `rsc.io/pdf` tidak pernah mengeluarkan Text untuk spasi. Jadi batas kata hanya bisa
dipulihkan dari jarak posisi glyph, yang nol kalau font tidak mendeklarasikan `/Widths`. Fixture
PDF pertama (tanpa Widths) menghasilkan "Helloworldthisisaline" dan gagal. Ini juga batas nyata
yang diwariskan: PDF lama dengan standard-14 font tanpa `/Widths` akan terekstrak tanpa spasi.

**`flagged` sekarang punya dua arti, dan itu ditangani eksplisit.** PII = keputusan manusia untuk
menerima. PDF tak terbaca = bukan. `Acknowledge` karena itu menambah predikat `AND pii_flagged`:
meng-acknowledge PDF sampah sama dengan menyatakan sampah layak disajikan. FE menampilkan alasan
dan menyembunyikan tombol acknowledge untuk kasus non-PII.

**Retrieval (`retrieval.go`).** Satu inti dipakai tiga permukaan (capability binding, agent tool,
endpoint HTTP) supaya tidak bisa melenceng satu sama lain: pass vektor, lalu pass leksikal (skor =
fraksi term query yang ada, dihitung di Go dari teks, jadi peringkatnya bisa diuji tanpa DB), lalu
merge (**vektor menang** saat tabrakan: dua skor beda skala, dan hanya skor vektor yang sebanding
lintas hasil), lalu lantai `min_score` **hanya untuk seed** (tetangga tidak mengklaim cocok), lalu
ekspansi tetangga, screen injeksi, potong berdasar skor, dan terakhir urutkan: dokumen terbaik
dulu, di dalam dokumen urut baca. Ekspansi memakai triple `(source, version, workspace)` **milik
permintaan itu sendiri**, identik dengan filter pencarian seed - ekspansi konteks tidak boleh jadi
jalan memperlebar akses.

**Screen injeksi.** Pola sempit dan deterministik, menargetkan *tata bahasa perintah ke model*,
bukan kosakata dokumen yang kebetulan membahas prompt - runbook yang menulis "the system prompt is
configured under Settings" harus lolos, atau platformnya tidak berguna untuk korpus yang paling
mungkin dipakai. Chunk terjaring **di-drop dan jumlahnya dilaporkan** ke model/konsumen: drop diam
tidak bisa dibedakan dari "dokumennya memang tidak membahas itu", dan model akan menjawab dari
kekosongan dengan keyakinan yang sama.

**`native.knowledge_search`.** `source_id` ada di `backing_ref`, bukan di argumen - persis
keputusan di Notes. Empat gerbang `Dispatch()` tidak disentuh (D5); hanya `execute()` bertambah
satu case. Test mengunci: argumen `source_id` dari model tidak mengubah lingkup, dan source lintas
workspace jadi observasi `failed` (bukan error, bukan pelanggaran guardrail). Catatan implementasi
untuk siapa pun yang mendaftarkan tool ini: field `mode` **harus** dideklarasikan
`"required": false` - contract field default-nya required, dan mode wajib akan mengubah setiap
panggilan tanpa anotasi jadi pelanggaran invalid-args.

**Sitasi punya dua aturan berbeda, sengaja.** Blok konteks generative hanya menambah prefiks
`[Judul - Halaman N]` untuk source ber-**asal file**; source teks inline dari sebelum P-203 tidak
mendapat prefiks, karena itu akan mengubah output capability yang sudah ter-deploy. Permukaan baru
(HTTP/tool/SDK) selalu menyertakan sitasi. Halaman dicetak hanya kalau lebih dari 0 - "page 0"
adalah locator yang tidak ada.

**SDK.** `upsert()` idempoten (setup code-first jalan tiap deploy; deploy kedua tidak boleh
meninggalkan dua source bernama sama), `ingest()` menerima teks atau file (multipart; header
`Content-Type` sengaja **tidak** diset - runtime yang menambah boundary), `search()` meneruskan
`withheldForInjection`.

**Bug pre-existing yang ketahuan justru saat didorong live, bukan saat review.**
`POST /knowledge-sources` **tidak pernah bisa berhasil** sejak P-143: handler-nya membaca org dari
principal (`principalOrg`), padahal **tidak ada** jalur auth yang mengisinya — JWT access token
maupun API token sama-sama hanya membawa `UserID`. Jadi setiap panggilan menjawab
`400 "no organization in context"`. Tidak pernah ketahuan karena FE `/knowledge` memang belum pernah
dijalankan di browser. Perbaikan mengikuti pola yang sudah ada (`connectorWorkspaceOrgLookup` dari
P-085/P-148): org **dibaca dari workspace**, bukan diminta dari pemanggil — org yang dikirim caller
akan jadi klaim yang harus diverifikasi, bukan fakta yang bisa dibaca. Dikunci dua test regresi.

**Verifikasi.** `go build`/`go vet`/`gofmt` bersih; `go test ./... -p 1` hijau repo-wide **melawan
Postgres sungguhan** (`AIFORGE_DB_DSN` terpasang, jadi semua test integrasi DB tiap modul ikut
jalan — flake `dataset`/`prediction` yang dicatat CLAUDE.md tidak muncul dengan `-p 1`);
`make openapi-lint` bersih; `pnpm api:gen` diregenerasi; web `tsc -b`/`vite build`/`eslint`
(5 warning pre-existing)/`vitest` hijau (365 test, +3); SDK `tsc --noEmit` + `node --test` 24/24
(+5) + `tsup` build.

**Migrasi live.** `pgvector/pgvector:pg16` ephemeral (port 5434, terpisah dari stack dev supaya
`migrate down` tidak pernah menyentuh database kerja): 52 up bersih, `down 1` → 51, up lagi → 52.
`\d+ knowledge_chunks` memastikan `page_number`, `idx_knowledge_chunks_fts` (GIN atas
`to_tsvector('simple', content)`) dan `idx_knowledge_chunks_ordinal` ada.

**Drive end-to-end (server + Postgres + MinIO sungguhan; hanya model embedding yang di-stub —
`/embed` bag-of-words hashed 64-dim, karena tidak ada kredensial provider).** Yang terbukti:

| Yang didorong | Hasil |
| --- | --- |
| `pump-sop.pdf` 3 halaman | `ready`, 3 chunk, `page_count=3`, `storage_key` dibuat server-side di bawah prefiks workspace |
| pencarian "which valve must be closed…" | 3 chunk, sitasi `[pump-sop.pdf - Page 1..3]`, urut baca, tiap hit punya `url` |
| URL sitasi | presigned MinIO mengunduh PDF asli: HTTP 200, 2352 byte, magic `%PDF` |
| **"P1042" vektor-saja** (`hybrid:false`, `context_window:0`) | hanya Halaman 3 (`match=vector`, 0.450) |
| **"P1042" hybrid** | Halaman 2 muncul di atas lewat `match=lexical` skor 1.000 — persis kriteria "token langka yang peringkat vektornya rendah" |
| ekspansi tetangga | Halaman 1 ikut tertarik dengan skor 0.900 = seed 1.000 dikurangi peluruhan satu langkah |
| `scanned.pdf` (tanpa text layer) | `flagged`, **0 chunk, version tetap 0** (tidak ada embedding sampah), `last_error` menjelaskan gerbang kualitas |
| acknowledge pada source itu | ditolak `404` — hanya flag PII yang boleh diterima manusia |
| `handbook.docx` | `422` "unsupported file type .docx", dan source **tetap `draft`** — tidak pernah masuk `ingesting` |
| `policy.txt` | `ready`, `page_count=0`, sitasi `[policy.txt]` **tanpa halaman** — bukan "Page 0" |
| registry `knowledge_search` | tanpa `source_id` ditolak 422; dengan `source_id`+`source_version` diterima |

**Tidak dilakukan (di luar scope, sesuai plan):** OCR, deteksi layout/tabel, reranker, ANN index,
`source_filter` sebagai argumen tool.
