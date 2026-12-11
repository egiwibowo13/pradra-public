# P-208 — FE: visibilitas selector & grounding

- Milestone: M17 (Developer Platform)
- Status: DONE
- Dependencies: P-206 (routing, `max_tools_per_turn`, app-context descriptor), P-161 (agent config UI)
- Doc Ref: docs/36-developer-platform.md § 7c, docs/27-ui-ux-guidelines.md
- Started: 2026-07-31
- Finished: 2026-07-31

## Goal

Membuat dua keputusan otomatis P-206 bisa dijelaskan dari console: **tool mana yang ditawarkan ke
model dan kenapa**, dan **layar produk mana yang ter-grounding**. Keduanya sekarang berjalan tanpa
satu pun jejak yang bisa dilihat manusia.

## Masalah yang diperbaiki

Setelah P-206, sebuah agent dengan 40 tool hanya menerima 5 manifest per run. Ketika pemilik produk
bertanya *"kenapa agent tidak memakai `refund_order`?"*, hari ini tidak ada jawaban di console:
metadata routing tidak ditampilkan, anggaran tidak bisa dilihat maupun diubah, dan descriptor
app-context tidak terlihat sama sekali meski SDK mendaftarkannya tiap deploy. Skornya deterministik
— jadi ia **bisa** dijelaskan; yang hilang cuma permukaannya.

## Scope

In:
- `AgentToolsPage`: kolom + editor metadata routing (`keywords`, `patterns`, `priority`,
  `fallback`) pada form tool console-managed; **read-only** untuk tool `managed_by = 'sdk'`.
- `ConfigTab` agent: field `max_tools_per_turn` (0 = default platform).
- Halaman/section **read-only** daftar app-context descriptor: context type, scope, pinned tools,
  prefetch tool + mapping argumen, field digest, plafon karakter.
- Panel "tool yang ditawarkan" pada halaman trace run (`/agent-runs/{id}`) bila datanya tersedia
  tanpa perubahan backend — lihat Out.

Out:
- **Endpoint baru apapun.** Bila daftar tool-yang-ditawarkan-per-run tidak bisa dibaca dari data
  yang sudah ada, panel itu **dicoret dari plan ini**, bukan ditambah kolom di `agent_runs`.
  Menambah kolom untuk sebuah panel adalah keputusan backend tersendiri.
- Mengedit descriptor dari console. Descriptor didaftarkan SDK tiap deploy; sebuah edit console
  akan tertimpa handshake berikutnya, persis seperti fence D2 pada tool.
- Simulator/"jelaskan skor untuk kalimat ini" — menarik, tapi butuh endpoint scoring baru (lihat
  Notes).

Tidak boleh tersentuh: `SelectTools` dan `Ground` di Go (plan ini murni FE), dan seluruh perilaku
yang sudah dikunci P-206.

## Endpoint yang dipakai (semua sudah ada)

| Aksi | Endpoint |
| --- | --- |
| Tool CRUD (termasuk `routing`) | `GET/POST/PUT /api/v1/organizations/{id}/agent-tools` |
| Agent config | `GET/PUT /api/v1/capabilities/{id}/agent-config` |
| Descriptor list | `GET /api/v1/organizations/{id}/app-contexts` |
| Descriptor delete | `DELETE /api/v1/organizations/{id}/app-contexts/{contextType}` |

## Desain UI

**Editor routing** — di dalam form tool, satu blok terpisah:

```
Routing (opsional — menentukan kapan tool ini DITAWARKAN ke model)
  Keywords  [refund] [money back] +        chip input
  Patterns  [\bord-\d+\b] +                 chip input, monospace
  Priority  [0]                             pemecah seri
  ( ) Tawarkan sebagai fallback saat tidak ada yang cocok
```

Teks bantu yang harus ada, karena tanpanya editor ini menyesatkan:

- **"Tool yang tidak ditawarkan tetap bisa dipanggil."** Routing memutuskan apa yang
  *diiklankan*, bukan apa yang boleh jalan. Tanpa kalimat ini seorang operator akan mengira
  mengosongkan keywords = mencabut izin.
- **Toleransi typo/awalan hanya untuk kata ≥4 huruf** — supaya tidak ada yang melaporkan
  "singkatan saya tidak pernah cocok" sebagai bug.
- **Pattern divalidasi server**; regex tak valid ditolak 422 dan pesannya tampil di chip yang salah.

**`max_tools_per_turn`** di `ConfigTab`, dengan helper text eksplisit: *0 = default platform (5).
Tool pencarian dokumen selalu ditambahkan di luar anggaran; app context bisa memesan hingga 2 slot.*
Angka 0 **bukan** "tidak ada tool" — itu justru salah baca yang paling mahal di sini.

**Daftar descriptor** (read-only, sebagai tab di `/agent-tools` atau halaman `/app-contexts`):

| Context type | Scope | Pinned | Prefetch | Digest |
| --- | --- | --- | --- | --- |
| `order_detail` | entity | `refund_order` | `get_order(order_id ← $context_id)` | Status, ETA (≤800 char) |

Setiap baris menyertakan catatan: **prefetch berjalan lewat `Dispatch()` yang sama** dengan
panggilan model, jadi RBAC, skema arg, dan tenant scope berlaku identik — dan tool prefetch wajib
`read_only`. Delete tersedia (endpointnya ada) di balik `ConfirmDialog` dengan peringatan bahwa
deploy SDK berikutnya akan mendaftarkannya kembali.

## Tasks

- [x] `features/agenttool/agenttool.ts`: tipe `routing` pada tool + fungsi descriptor
      (list, delete).
- [x] Komponen chip-input reusable (keywords/patterns) — dicek dulu: **tidak ada**, jadi dibuat
      `components/ui/ChipInput.tsx`.
- [x] Blok routing di form tool + kolom ringkas di tabel (mis. `3 kw · p5 · fallback`).
- [x] Read-only routing untuk `managed_by = 'sdk'`, dengan badge dan penjelasan satu kalimat.
- [x] `ConfigTab`: `max_tools_per_turn` + helper text.
- [x] Tab descriptor read-only (di `/agent-tools`) + delete berkonfirmasi.
- [x] Evaluasi kelayakan panel "tool yang ditawarkan" pada trace run **tanpa endpoint baru** →
      **tidak layak, dicoret dari scope**; alasan di Status Log.
- [x] Test vitest: routing tersimpan apa adanya; regex invalid menampilkan pesan server;
      `max_tools_per_turn=0` dirender sebagai "default platform", bukan "0 tool"; tool SDK tidak
      bisa diedit; descriptor tampil lengkap dengan mapping argumennya.
- [x] `pnpm tsc -b`, `vite build`, `eslint`, `vitest` hijau.

## Acceptance Criteria

- [x] Pertanyaan "kenapa tool X tidak ditawarkan?" bisa dijawab dari console: metadata routing tool
      terlihat, anggaran terlihat, dan halaman menyatakan bahwa tidak ditawarkan ≠ tidak diizinkan.
- [x] Anggaran per capability bisa diubah dari console dan `0` terbaca sebagai default platform.
- [x] Descriptor yang didaftarkan SDK terlihat seluruhnya — termasuk mapping argumen prefetch, yang
      adalah satu-satunya tempat `$context_id` milik klien bertemu argumen tool.
- [x] Tool yang dikelola worker tidak bisa diedit dari console (fence D2 terlihat, bukan hanya
      berlaku diam-diam) — dan tetap bisa **dibaca** read-only, karena routing-nya justru yang
      dicari orang saat bertanya "kenapa tool saya tidak ditawarkan".
- [x] Tidak ada endpoint baru yang ditambahkan oleh plan ini. *(Satu field ditambahkan ke schema
      `AgentToolUpsert` yang sudah ada — lihat Status Log: itu menutup celah dokumentasi, bukan
      permukaan baru.)*

## Notes

**Kenapa tidak ada simulator skor.** "Tempel kalimat, lihat tool mana yang menang" adalah fitur yang
benar-benar berguna, dan `SelectTools` sudah fungsi murni sehingga endpoint-nya sepele. Tapi itu
**endpoint baru**, artinya keputusan backend: permukaan baru, RBAC baru, kontrak OpenAPI baru. Plan
FE bukan tempat memutuskannya. Bila terbukti dibutuhkan setelah plan ini dipakai, ia jadi plan
sendiri — dan `Selection.Scores` sudah dirancang membawa alasan per tool untuk itu.

**Kenapa descriptor read-only.** Sama seperti tool SDK: sumber kebenarannya ada di kode produk,
dan handshake berikutnya menang. UI yang mengizinkan edit akan tampak bekerja lalu diam-diam
kehilangan perubahannya pada deploy berikutnya — kegagalan yang paling sulit dipercaya oleh
orang yang mengalaminya.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-31 | TODO | Plan dibuat bersama P-207/P-209 setelah audit FE M17. |
| 2026-07-31 | DONE | FE + satu perbaikan spec OpenAPI. Nol perubahan Go; `SelectTools` dan `Ground` tidak tersentuh. |

**Panel "tool yang ditawarkan" — DICORET, dan kenapa.** Seleksi memang dihitung sekali per run,
tapi hasilnya **tidak pernah disimpan**: `executor.go:236` hanya menulisnya ke log level *Debug*
(`selected`, `scores`), dan tidak ada kolom di `agent_runs` maupun record di `agent_steps` yang
membawanya (dicek pada migrasi `0042` dan `0054`). Jadi panel itu mustahil tanpa perubahan
backend — persis kondisi yang plan ini sebut di Out. Yang **tidak** dilakukan: menghitung ulang
seleksi di FE dengan menyalin `SelectTools`. Itu akan menjawab pertanyaan "kenapa tool X tidak
ditawarkan" dengan tebakan yang tampak otoritatif, dari salinan heuristik yang pasti melenceng
dari Go pada perubahan pertama — lebih buruk daripada tidak ada panel. Yang **juga tidak**
dilakukan: menampilkan tool yang benar-benar *dipanggil* (ada di trace) sebagai "ditawarkan" —
dipanggil ≠ ditawarkan, dan menyamakannya adalah salah baca yang dibayar orang lain.

**Celah spec yang ditutup (bukan endpoint baru).** `toolRequest` di `agenttool/http.go` **sudah**
menerima `routing` sejak P-206, tapi schema `AgentToolUpsert` di `openapi/aiforge.yaml` tidak
mencantumkannya — sehingga tipe TS hasil generate tidak punya field itu dan form tidak akan pernah
bisa mengirimnya. Satu properti `routing: $ref AgentToolRouting` ditambahkan ke schema yang sudah
ada (pola sama seperti P-149 yang menambahkan `input_tokens`/`cost_usd` ke `PredictionHistoryEvent`):
mendokumentasikan perilaku yang sudah jalan, bukan menambah permukaan. `make openapi-lint` bersih,
`pnpm api:gen` di-regenerate.

**Keputusan yang menahan beban.**

- **Read-only diturunkan dari tool-nya, bukan dari flag.** `readOnly = !!tool && isManagedBySdk(tool)`
  di dalam dialog, lalu seluruh badan form dibungkus **satu `<fieldset disabled>` native** —
  bukan `disabled` per kontrol. Artinya kontrol yang ditambahkan nanti otomatis ikut read-only,
  bukan editable sampai ada yang ingat. Tombol Save hilang sama sekali (bukan disabled), dan
  Cancel menjadi Close.
- **Tool `sdk` sekarang bisa DIBUKA (View), bukan cuma ditolak.** P-207 men-disable tombol Edit-nya;
  itu menutup fence tapi juga menutup satu-satunya cara membaca routing tool yang paling sering
  ditanyakan (tool SDK-lah yang punya routing dari manifest). Jadi labelnya jadi "View" dan
  dialognya read-only — fence tetap terlihat, isinya terbaca.
- **`routing` dikirim di SETIAP simpan, termasuk create.** Upsert mengganti baris; mengirim body
  tanpa `routing` akan menghapus routing yang ada. Ini sekaligus mencabut *workaround* P-207 yang
  meng-echo `tool.routing` balik — sekarang form yang memilikinya.
- **Error regex mendarat di chip yang salah.** Server melaporkan per indeks
  (`routing.patterns[1]: invalid regular expression: …`); `errorMessage()` membuang `details[]`,
  jadi ditambahkan `FieldError` + `fieldError()` di `api/client.ts` (aditif — `.message` tetap sama,
  pemanggil lain tidak berubah) dan `routingChipErrors()` memetakannya ke indeks. Error tingkat-list
  tanpa indeks (`routing.patterns`) sengaja **tidak** cocok, supaya jatuh ke pesan form dan tidak
  hilang tertelan.
- **`0` pada tool budget dirender sebagai "platform default (5 tools) — bukan 'no tools'".**
  Setiap agent yang dibuat sebelum P-206 menyimpan 0; membacanya sebagai plafon berarti console
  memberi tahu operator bahwa semua agent-nya bisu. Nilainya juga tetap **dikirim** saat 0
  (tidak di-strip seperti field "blank = uncapped" di sebelahnya), karena 0 adalah nilai yang
  memang tersimpan.
- **Descriptor read-only + tetap boleh Remove.** Handshake SDK menang tiap deploy, jadi editor
  console akan tampak bekerja lalu diam-diam kehilangan perubahan. Remove tetap ada (endpoint-nya
  ada, mematikan grounding satu layar adalah kebutuhan nyata) dengan konfirmasi yang menyebut
  terang-terangan bahwa deploy berikutnya mendaftarkannya kembali.
- **ChipInput commit juga saat blur**, bukan hanya Enter/koma: operator yang mengetik keyword lalu
  langsung klik Save bermaksud menyimpannya, dan membuangnya diam-diam adalah pembacaan terburuk
  dari gestur itu.

**Temuan kecil.** `Switch` di blok routing awalnya tidak punya accessible name sama sekali
(ketahuan dari test, bukan dari review) — diberi `aria-label`. `SecretPicker` sudah dapat
`triggerId` di P-207 dengan alasan yang sama.

**Verifikasi.** `make openapi-lint` bersih; `pnpm api:gen` regenerate; `pnpm tsc -b`, `pnpm build`,
`pnpm eslint src` (5 warning, semuanya pre-existing `react-refresh`, nol dari perubahan ini),
`pnpm vitest run` hijau: **394 test (+12), 77 file**. Test baru: kolom routing + kalimat
"ditawarkan ≠ diizinkan"; routing tersimpan apa adanya; regex invalid mendarat di chip kedua
(dan menyebut isinya); tool `sdk` terbuka read-only tanpa tombol Save dan **tanpa satu pun request
terkirim**; descriptor tampil utuh termasuk `get_order(order_id ← $context_id)`; registry kosong
tampil netral; `max_tools_per_turn` 0 vs 8 dan tersimpan sebagai angka; plus unit test untuk
`routingSummary`/`routingChipErrors`/`prefetchArgsSummary`.

**Belum dilakukan.** Tidak dijalankan di browser terhadap backend hidup (postur sama dengan
P-141–207). Simulator skor tetap Out (butuh endpoint baru — lihat Notes).
