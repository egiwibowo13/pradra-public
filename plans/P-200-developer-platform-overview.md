# P-200 — Developer Platform: Pradra sebagai AI backend untuk produk lain (umbrella)

- Milestone: M17 (Developer Platform)
- Status: DONE (umbrella: keputusan D1–D6 terkunci, docs/36 ditulis, review non-duplication selesai, M17 terdaftar. Tidak ada kode — implementasi milik P-201..206)
- Dependencies: P-140 (model adapter), P-141 (generative capability + prompt), P-142 (generative eval gate), P-143 (knowledge/RAG), P-145 (budget), P-160 (agent tool registry), P-161 (agent runtime), P-162 (agent eval), P-013 (API token), P-087 (SDK existing)
- Doc Ref: docs/36-developer-platform.md (baru), referensi konsep: `docs/ai-in-user-project/ai-architecture-concept.md`
- Started: 2026-07-28
- Finished: 2026-07-28

## Goal

Membuat produk pihak lain (contoh utama: aplikasi TypeScript) bisa memakai Pradra sebagai
**AI backend** — tool yang memanggil logika bisnis mereka sendiri, RAG atas dokumen mereka,
agent, dan chat — **tanpa mengurangi atau mengubah** satupun perilaku Pradra yang sekarang.
Umbrella ini mengunci keputusan dan memecah kerja jadi P-201..P-206.

## Masalah yang ditutup

`agenttool` hari ini hanya bisa mengeksekusi 4 hal (`internal/modules/agenttool/dispatch.go`):
`native.predict`, `native.dataset_stats`, `connector.sync`, dan `plugin` (belum diwire, selalu
error). **Tidak ada satupun jalur untuk memanggil kode bisnis milik developer** — DB order
mereka, service internal mereka, API mereka. Selama itu belum ada, "AI terhubung ke bisnis"
tidak mungkin, dan semua fitur lain (chat, RAG, page context) hanya bisa bicara tentang data
yang sudah diunggah ke Pradra.

## Keputusan yang dikunci

### D1 — Transport eksekusi: **worker dulu**, webhook menyusul

Backing baru `external` dengan dua transport di bawah **satu** definisi tool:

| Transport | Arah koneksi | Kapan dipakai | Fase |
| --- | --- | --- | --- |
| `worker` | proses developer → Pradra (long-poll/keluar) | laptop dev, VPC privat, self-host P-197 di belakang NAT | **P-201 (fase 1)** |
| `webhook` | Pradra → endpoint developer | service publik yang sudah punya ingress | P-206 (fase 3) |

Worker didahulukan karena tanpa inbound reachability ia jalan **di mana saja** — termasuk kasus
yang webhook tidak bisa layani sama sekali. Definisi tool dirancang netral-transport sejak awal,
jadi menambah webhook nanti tidak mengubah kode developer.

`local loop` (SDK menjalankan agentic loop sendiri) **ditolak**: gerbang side-effect
(`dispatch.go:157`), approval parking, budget guard P-145, trace wajib `agent_steps`, dan
golden-set gate P-142/P-162 semuanya terlewati — Pradra turun jadi library dan kehilangan
justru bagian yang jadi nilai jualnya.

### D2 — Pendaftaran tool: **auto-register dari SDK**, dengan 4 pagar

Worker mengirim manifest tool-nya saat connect; Pradra meng-upsert definisi. Tanpa langkah CLI.
Empat pagar wajib, karena tanpa ini auto-register adalah privilege escalation:

1. **Auto-register menulis DEFINISI, tidak pernah GRANT.** `agent_tools` di-upsert; baris
   `agent_tool_grants` tetap hanya bisa dibuat manusia lewat UI/API. Worker baru tidak bisa
   menambah kemampuan agent yang sudah jalan.
2. **Pelemahan `side_effect` ditolak (409).** `consequential` → `reversible_write`/`read_only`
   ditolak; penguatan boleh. Kalau tidak, developer bisa melepas gerbang approval dengan
   mengubah satu string.
3. **Penghapusan `permission` ditolak (409).** Syarat RBAC tidak boleh hilang diam-diam.
4. **Tool yang hilang dari manifest → `disabled`, bukan dihapus.** Grant bertahan, dispatch
   menolak (`dispatch.go:132`), dan rollback deploy mengembalikannya. Reversibel.

Semua tool auto-register ditandai `managed_by = 'sdk'`; field yang dikelola SDK jadi read-only
di UI supaya tidak ada perubahan yang tertimpa diam-diam saat worker connect berikutnya.

### D3 — Bentuk produk: **agent + chat**, dirilis bertahap

Fase 1 (P-201..P-203) cukup untuk produk berbentuk agent/otomasi dan **berdiri sendiri**.
Fase 2 (P-204..P-205) menambah percakapan + streaming, yang wajib untuk produk berbentuk chat.

### D4 — Bahasa acuan: **TypeScript**

Use case yang diminta berbahasa TypeScript, dan target user-nya backend app developer (persis
kasus rujukan Rain: NestJS). Python + Go port menyusul setelah kontrak wire terbukti.

### D6 — Batas tenant = API key produk; identitas end-user dibawa `principal`

Satu produk = **satu org Pradra**, dibatasi oleh API token produk. Pelanggan produk (Toko A,
Toko B) **tidak** menjadi org/workspace Pradra — Pradra tidak tahu mereka ada. Tidak ada API
provisioning tenant, tidak ada perubahan quota P-190, tidak ada delegated auth.

Konsekuensinya: satu capability agent melayani semua pelanggan produk, jadi isolasi antar-pelanggan
adalah tanggung jawab **kode developer**. Agar itu mungkin dilakukan dengan benar, dibutuhkan satu
mekanisme yang wajib ada sejak P-201:

- Pemanggil (server produk) mengirim `principal` — blob buram, mis. `{tenant_id, user_id}` — saat
  memulai run/prediksi.
- `principal` disimpan di `agent_runs` (dan `sessions` di P-204) dan **diteruskan ke setiap
  dispatch tool** sebagai `ctx.principal`.
- `principal` **tidak pernah** masuk prompt dan **tidak pernah** menjadi argumen tool. Model tidak
  bisa membacanya, apalagi mengubahnya.
- Pradra tidak mengartikan isinya — tidak divalidasi, tidak dipakai untuk otorisasi Pradra sendiri.
- Muncul di trace untuk audit.

Ini prinsip yang sudah berlaku di `agenttool.Dispatch` untuk `OrgID`/`WorkspaceID`: **scope datang
dari context, tidak pernah dari input model.** D6 memperluasnya ke identitas yang dimiliki produk.

**Bahaya kalau ini tidak ada:** handler `getOrderStatus(order_id)` hanya menerima argumen dari
model. Model bisa menebak id milik pelanggan lain dan handler akan melayaninya. Tidak ada apapun di
sisi Pradra yang bisa mencegahnya, karena Pradra tidak mengenal pelanggan produk. Dokumentasi SDK
harus menyatakan aturannya sekali dan tegas: *setiap handler men-scope dengan `ctx.principal`,
tidak pernah dengan argumen model saja.*

Kalau kelak dibutuhkan isolasi struktural per-pelanggan (adapter/knowledge/budget terpisah per
Toko), itu plan tersendiri — bukan perluasan diam-diam dari P-201..206.

### D5 — Additive mutlak

Tidak ada perilaku existing yang berubah. Yang tidak boleh tersentuh:

`predict` klasik ML (P-060/061/062) · gate acceptance criteria P-051 · golden-set gate P-142 ·
budget P-145 · agent loop `executor.go` + trace `agent_steps` · knowledge/RAG P-143 ·
RBAC/audit/org/workspace · seluruh FE existing · backing `native`/`connector` yang sudah ada.

Empat langkah kebijakan `Dispatch()` (allowlist → validasi schema → RBAC → side-effect gate)
**tidak disentuh**; yang bertambah hanya satu `case` di `execute()`.

## Peta fase

| Fase | Plan | Isi | Bisa dirilis sendiri |
| --- | --- | --- | --- |
| 1 | **P-201** | Backing `external` + protokol worker + auto-register (backend) | — |
| 1 | **P-202** | SDK TypeScript: `tool()`, worker runtime, klien predict/agent | ya, bersama P-201 |
| 1 | **P-203** | Knowledge code-first: source dari file/folder + retrieval hybrid | ya |
| 2 | **P-204** | Modul `session` (percakapan, riwayat, rolling summary, tool-result digest) | ya |
| 2 | **P-205** | Serving path streaming (SSE) untuk generative/agent | ya |
| 3 | **P-206** | Transport `webhook` + tool selection budget + app-context grounding | ya |

Urutan wajib: P-201 → P-202. P-203 bebas paralel. P-204 → P-205. P-206 setelah P-202.

## Scope

In:
- Keputusan D1–D6 di atas sebagai acuan tunggal untuk P-201..P-206.
- Doc baru `docs/36-developer-platform.md` (arsitektur embed, batas tanggung jawab
  produk-vs-platform, matriks transport, aturan auto-register).
- Baris M17 di `PLAN.md` + pendaftaran P-201..P-206.

Out:
- Implementasi apapun (milik plan turunan).
- SDK Python/Go (setelah P-202 stabil).
- **Provisioning tenant per-pelanggan-produk** (org/workspace otomatis, delegated auth, quota
  bertingkat) — dikeluarkan oleh D6, bukan ditunda tanpa alasan. Plan tersendiri bila dibutuhkan.
- **ai-insight / SDK workflow** — fondasinya sudah ada (`workflow` P-121 punya `StartScheduler`,
  trigger `schedule`/`api`/`event`), tapi wrapper SDK-nya plan terpisah setelah ai-assistant jalan.
- Marketplace tool lintas-org (P-170/171).
- Menjalankan kode developer **di dalam** infrastruktur Pradra (itu ranah plugin runtime P-122,
  bukan plan ini — di sini kode developer selalu jalan di proses developer).

## Tasks

- [x] Tulis `docs/36-developer-platform.md` (arsitektur + keputusan D1–D6 + diagram alur worker)
      + daftarkan di `docs/README.md` (tree + section).
- [x] Daftarkan milestone M17 + P-201..P-206 di `PLAN.md` (dashboard + master table).
- [x] Update `CLAUDE.md` §2 tabel status dengan baris M17.
- [x] Review non-duplication vs P-122 (plugin runtime), P-085 (connector), P-160 (tool registry)
      — pastikan `external` bukan pengulangan salah satunya. **Hasil: bukan duplikasi** (rincian di
      Notes → "Hasil review non-duplication").

## Acceptance Criteria

- [ ] Seorang agent yang membaca P-200 bisa menjawab tanpa menebak: di mana kode developer jalan,
      siapa yang memanggil siapa, dan apa yang terjadi kalau worker mati.
- [ ] Setiap plan P-201..P-206 punya dependency yang eksplisit dan tidak melingkar.
- [ ] Daftar "tidak boleh tersentuh" (D5) tercantum di setiap plan turunan sebagai batas scope.

## Notes

### Hasil review non-duplication (task 4)

Modul `plugin` (P-122) ternyata **jauh lebih jadi** dari yang tercatat: registry CRUD + lifecycle +
grants + certify + digest-pin, `PodPlan` k8s yang sudah dikeraskan (`runner_k8s.go`: image
digest-pinned, non-root, read-only FS, tanpa SA token, egress ditolak kecuali connector), seam
`Runner`/`JobLauncher`, dan 4 dispatch (`RunAlgorithmTrain`, `RunMetrics`, `RunConnectorFetch`,
`RunTransformPinned`) sudah diwire live. Yang belum: `JobLauncher` masih nil/stub
(`LocalStubRunner` menolak semua op selain smoke) — itu isi P-124 (Deferred).

Kesimpulan: **`external` bukan duplikasi**, sumbu pembedanya adalah **di mana kode berjalan dan
siapa yang mengoperasikannya**.

| | `plugin` (P-122/124) | `external` (P-201) | `connector` (P-085) |
| --- | --- | --- | --- |
| Artefak | image container yang di-upload | proses yang developer jalankan | kredensial + config |
| Berjalan di | cluster Pradra, pod terisolasi | infrastruktur developer | dalam modul connector |
| Pradra memegang kode developer? | ya | **tidak** | — |
| Model keamanan | sandbox (untrusted code) | kanal terautentikasi (Pradra tidak mengeksekusi apapun yang untrusted) | kredensial disegel |
| Granularitas | invokasi batch | satu panggilan fungsi per tool call | sinkronisasi data massal |
| Butuh Kubernetes | **ya** | tidak | tidak |

Dua konsekuensi praktis yang menguatkan keputusan D1:

1. **Jalur plugin tidak tersedia di topologi deploy yang sebenarnya.** Produksi berjalan di satu
   VPS + Docker Compose (P-090). `JobLauncher` yang nyata
   butuh cluster. Worker tidak butuh cluster sama sekali.
2. **Tidak ada yang mau meng-upload service order-nya ke platform orang lain.** Untuk "produk lain
   memakai Pradra", pembalikan arah itu justru intinya.

`agenttool.BackingPlugin` **dibiarkan apa adanya** (tetap menolak "not yet available" sampai P-124
menumbuhkan tool op). `backing` sudah enum, jadi `plugin` dan `external` tidak saling meniadakan.
`connector` juga tidak tumpang tindih: ia menarik data massal ke Dataset, bukan memanggil fungsi
per tool call. `agenttool` (P-160) memang induknya — `external` adalah backing baru **di dalam**
registry itu, sesuai desain.

**Temuan sampingan:** `CLAUDE.md` §2 tidak pernah mencatat P-122 sebagai DONE (baris M9–M15 hanya
menyebut P-120, P-121, P-140+). Sama kelasnya dengan M16 yang absen dari dashboard `PLAN.md`.
Rekonsiliasi keduanya di luar scope plan ini, tapi dicatat di sini supaya tidak hilang.

**Yang sengaja TIDAK ditiru dari arsitektur rujukan (Rain).** Provider fallback
(`resolveProviderCandidates`): Pradra sengaja mem-*pin* model identifier persis per
`(capability, capability_version)` sebagai anchor lineage (P-140). Fallback diam-diam ke provider
lain akan menghancurkan properti itu — sebuah run tidak lagi bisa dibuktikan memakai model yang
dievaluasi. Retry di dalam satu adapter boleh; rerouting antar-provider tidak.

**Latency worker.** Long-poll menambah satu round-trip dibanding webhook. Untuk loop agent yang
tiap turn sudah menunggu model beberapa detik, ini tidak signifikan; untuk tool di jalur
prediksi real-time, ini perlu diukur (P-201 acceptance).

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-28 | DONE | Umbrella selesai. `docs/36-developer-platform.md` ditulis (ownership split, D1–D6, diagram alur worker, aturan lease/retry, matriks pembeda vs plugin/connector, peta plan) + didaftarkan di `docs/README.md` (tree + section 36). Review non-duplication selesai dengan satu temuan yang **menguatkan** D1, bukan mengubahnya: modul `plugin` (P-122) jauh lebih jadi dari yang tercatat (registry + `PodPlan` k8s terkeraskan + seam `Runner`/`JobLauncher` + 4 dispatch live) tapi `JobLauncher`-nya masih stub dan yang nyata **butuh Kubernetes** — sementara produksi (P-090) dan self-host (P-197) dua-duanya Docker Compose. Jadi jalur plugin tidak tersedia di topologi deploy sebenarnya, dan worker tidak butuh cluster. `external` vs `plugin` vs `connector` dibedakan pada sumbu "di mana kode berjalan & siapa mengoperasikannya"; `agenttool.BackingPlugin` dibiarkan apa adanya. Temuan sampingan (di luar scope, dicatat agar tidak hilang): `CLAUDE.md` §2 tidak pernah mencatat P-122 DONE, sejajar dengan M16 yang absen dari dashboard `PLAN.md`. Nol kode ditulis — implementasi milik P-201..206. |
| 2026-07-28 | TODO | **Revisi setelah user memberi use case konkret** (produk membuat ai-assistant berbentuk chat + ai-insight; setup model & API key lewat SDK; upload dokumen ke RAG lewat SDK; register tool lewat SDK; gabung tool ML + AI). Verifikasi kode menemukan tiga hal sudah ada dan tidak perlu dibangun: (a) `POST /organizations/{id}/model-adapters` (P-140) lengkap dengan penyegelan API key — setup model dari SDK cukup wrapper; (b) `knowledge/http.go:268` **sudah menerima multipart file** — `.txt`/`.md` sudah jalan, yang kurang hanya ekstraksi format biner + simpan file asli + nomor halaman (scope P-203 dipersempit sesuai temuan ini, dan klaim "inline text only" di CLAUDE.md dikoreksi); (c) `workflow.StartScheduler` (P-121) sudah ada → ai-insight punya fondasi, wrapper SDK-nya plan terpisah. Ditambahkan **D6**: batas tenant = API key produk (satu produk = satu org, TIDAK ada provisioning tenant per-pelanggan), dengan `principal` passthrough wajib supaya isolasi antar-pelanggan produk bisa dilakukan dengan benar — tanpa itu model bisa menebak id milik pelanggan lain dan handler melayaninya. Default yang dipakai tanpa keberatan user: format dokumen fase 1 = txt/md + PDF text-layer (OCR di luar); ai-insight = plan terpisah setelah ai-assistant. |
| 2026-07-28 | TODO | Plan dibuat setelah diskusi arsitektur berbasis `docs/ai-in-user-project/ai-architecture-concept.md`. Keputusan D1 (worker dulu), D2 (auto-register + 4 pagar), D3 (agent+chat bertahap), D4 (TypeScript) diambil user secara eksplisit; D5 (additive) turunan dari batasan user "tanpa mengurangi Pradra yang sekarang". |
