# P-115 — Business Process & Platform Guide (content)

- Milestone: FE / Docs
- Status: Done
- Dependencies: P-114 (portal untuk merender), docs/02, 03, 05–17, 27 (sumber konsep)
- Doc Ref: docs/02-product-vision.md, docs/03-core-concepts.md, docs/05-ai-solution.md, docs/27-ui-ux-guidelines.md
- Started: 2026-07-11
- Finished: 2026-07-11

## Goal
Dokumentasi **proses bisnis** Pradra Studio yang profesional dan berorientasi
tugas — bukan referensi teknis per-modul, tapi narasi "bagaimana platform ini
dipakai untuk menyelesaikan masalah bisnis". Ditulis sebagai konten yang dirender
portal **P-114**, supaya pengguna (business owner, data scientist, ML engineer,
operator) bisa membacanya sebagai panduan berjalan, bukan spec.

Dokumen konsep `01–30` sudah menjelaskan *apa* tiap entitas. Yang belum ada:
perjalanan **end-to-end** yang menautkan semuanya menjadi satu proses bisnis, dan
panduan per-peran yang memetakan tiap langkah ke layar UI nyata.

## Scope
In:
- **Business Overview** — masalah bisnis yang dipecahkan, filosofi "Business
  First", kapan pakai AI Solution vs tidak (ringkas dari docs/01–02, ditulis
  untuk pembaca non-teknis)
- **AI Solution Lifecycle (end-to-end)** — satu walkthrough berjalan:
  Solution → Capability → Dataset → Feature Set → Training → Evaluation →
  Model Registry → Deployment → Prediction → Monitoring → Retraining. Tiap tahap:
  apa tujuannya bisnis-nya, siapa aktornya, gerbang/keputusan (mis. acceptance
  criteria, promotion gate), dan **tautan ke layar UI + doc konsep** terkait
- **Diagram alur** (mermaid) untuk lifecycle & alur data (training/prediction/
  retraining) — konsisten dengan §4 arsitektur
- **Panduan per peran (persona)**: Business Owner, Data Scientist, ML Engineer,
  Operator — "apa yang Anda lakukan di sini", tugas khas, layar yang dipakai
- **Governance & Trust** — versioning ("Everything Versioned"), approval/
  promotion gate, RBAC & workspace isolation, audit — kenapa ada dan kapan
  kena, ditulis untuk pengambil keputusan
- **Quickstart / Tutorial**: "Bangun AI Solution pertama Anda" langkah demi
  langkah yang bisa diikuti pengguna baru di UI (register → workspace → solution
  → capability → upload dataset → feature set → train → evaluate → deploy →
  predict), tiap langkah menautkan layar
- **Glossary** — istilah domain (Solution, Capability, Feature Set, Acceptance
  Criteria, Drift, dst.) dengan definisi satu-dua kalimat
- Ditaruh di `docs/guides/` (mis. `docs/guides/01-business-overview.md`, dst.)
  dan didaftarkan di manifest portal P-114
Out:
- Referensi API/SDK (itu P-114 / P-087)
- Menulis ulang doc konsep `05–17` (tautkan, jangan duplikasi)
- Video, screenshot beranotasi otomatis, i18n
- Materi penjualan/harga

## Tasks
- [x] `docs/guides/01-business-overview.md`
- [x] `docs/guides/02-solution-lifecycle.md` (+ diagram mermaid end-to-end)
- [x] `docs/guides/03-personas.md` (Business Owner / Data Scientist / ML Engineer / Operator)
- [x] `docs/guides/04-governance-trust.md` (versioning, gates, RBAC, audit)
- [x] `docs/guides/05-quickstart.md` (tutorial bangun solution pertama, tautan layar)
- [x] `docs/guides/06-glossary.md`
- [x] daftarkan grup "Guides" di manifest/urutan sidebar portal (P-114)
- [x] review lintas-tautan: tiap tahap lifecycle menautkan doc konsep + route UI yang benar

## Acceptance Criteria
- [x] walkthrough lifecycle terbit, tiap tahap menjelaskan tujuan bisnis + aktor +
      gerbang, dan menautkan layar UI serta doc konsep yang benar (tautan tak mati)
- [x] ada panduan untuk minimal empat peran inti
- [x] quickstart bisa diikuti pengguna baru dari nol sampai satu prediksi, hanya
      dengan mengikuti langkah + tautan
- [x] glossary memuat istilah domain inti dengan definisi ringkas
- [x] diagram lifecycle & alur data ter-render sebagai mermaid di portal (komponen
      Mermaid; render SVG akhir perlu dibuktikan di browser — sama seperti P-114)
- [x] tak ada duplikasi isi doc konsep `05–17` — semuanya ditautkan

## Notes

### Kenapa terpisah dari P-114
P-114 = mesin baca (portal, render, search, API ref). P-115 = tulisan proses
bisnis. Memisah agar portal bisa rilis lebih dulu (merender doc konsep yang sudah
ada) sementara konten naratif ditulis/di-review berlapis. Keduanya bertemu di
manifest portal.

### Tautan ke layar, bukan sekadar konsep
Nilai utama dokumen ini adalah **memetakan proses ke UI**. Tiap tahap lifecycle
harus menautkan route nyata (mis. Deployment → `/deployments`, Monitoring →
`/monitoring`, Connectors → `/connectors`). Route bisa berubah — saat menulis,
verifikasi terhadap `web/src/App.tsx`, dan jaga tautan saat route dirombak.

### Selaras kosakata
Pakai istilah domain persis seperti CLAUDE.md §3 dan docs/03 (Solution,
Capability, Feature Set, Experiment, Model Registry, dst.). Dokumen ini dibaca
pengguna — inkonsistensi istilah antara panduan, UI, dan doc konsep akan
membingungkan. Glossary jadi sumber kebenaran istilah untuk copy UI juga.

### Nada tulisan
Profesional, ringkas, berorientasi tugas. Pembaca campur teknis dan non-teknis —
Business Overview & Personas untuk non-teknis; Lifecycle & Quickstart boleh
menyebut entitas teknis tapi selalu jelaskan "kenapa" bisnisnya lebih dulu
(prinsip "Business First").

## Status Log

**2026-07-11 — Selesai.** Enam guide ditulis di `docs/guides/` dan didaftarkan ke
portal P-114.

Konten:
- `01-business-overview.md` — apa itu Pradra Studio, "Business First", kapan
  pakai/tidak pakai AI, tujuh tipe capability. Untuk pembaca non-teknis.
- `02-solution-lifecycle.md` — walkthrough end-to-end 11 tahap (Solution →
  Retraining); tiap tahap: tujuan bisnis, aktor, gerbang, tautan layar UI + doc
  konsep. Diagram mermaid `flowchart` untuk loop lifecycle.
- `03-personas.md` — Business Owner / Data Scientist / ML Engineer / Operator:
  yang dimiliki, tugas khas, layar. Diagram mermaid `sequenceDiagram` untuk
  hand-off antar-peran.
- `04-governance-trust.md` — Everything Versioned, acceptance/promotion gate, RBAC
  & workspace isolation, audit & reversibility. Untuk pengambil keputusan.
- `05-quickstart.md` — tutorial 10 langkah dari akun kosong → satu prediksi,
  contoh `curl` body `{"inputs":{…}}`, tiap langkah menautkan layar.
- `06-glossary.md` — ~22 istilah domain, definisi ringkas, tiap istilah menautkan
  doc konsepnya.

Integrasi portal (perubahan kecil di P-114):
- **Grouping** — guide di-sync dengan prefix `guide-` (`scripts/sync-docs.mjs`),
  jadi manifest membucketnya ke grup "Guides" sendiri, tak tercampur ke grup doc
  konsep berdasar prefix numerik 01.. (dan tak bisa membayangi doc konsep bernomor
  sama). `manifest.ts` mendeteksi prefix itu; grup "Guides" sudah ada di
  `GROUP_ORDER`.
- Tautan lintas-dok: guide→konsep pakai `NN-*.md`, guide→guide pakai
  `guide-NN-*.md` (DocLink me-resolve basename lewat `getDoc`). Route UI ditulis
  sebagai path ber-code (`/deployments`, dst.) diverifikasi ada di
  `web/src/App.tsx` — tak dibuat link penuh agar tak memicu full-reload SPA.

Verifikasi: `pnpm docs:sync` (37 file, 6 guide), audit skrip memastikan semua
tautan `.md` resolve ke file konten (0 mati), 219 test hijau (+1 test grouping
guides), `pnpm build` + `pnpm lint` bersih (0 error). Render SVG mermaid akhir
belum dibuktikan di browser (sama seperti P-114).
