# P-114 — Documentation Portal (web-based docs + SDK/API reference)

- Milestone: FE
- Status: Done
- Dependencies: P-100 (FE skeleton/nav), P-101 (auth shell), openapi/aiforge.yaml (stable); SDK snippet tabs depend on P-087
- Doc Ref: docs/27-ui-ux-guidelines.md, docs/22-api-design.md, docs/28-technology-stack.md
- Started: 2026-07-11
- Finished: 2026-07-11

## Goal
Portal dokumentasi **web-based** yang profesional di dalam aplikasi (`/docs`),
supaya pengguna Pradra Studio bisa membaca panduan, konsep, referensi API, dan
cara pakai SDK tanpa harus buka file `.md` di repo atau menembak `curl` buta.

Ini menutup lubang FE dari **P-087** (SDK): P-087 hanya meng-*generate* dan
mem-*publish* SDK Python/TS/Go dari OpenAPI — tidak ada satu layar pun yang
menyajikan cara memakainya. P-114 menyediakan wadah baca-nya. Konten naratif
proses bisnis ditulis terpisah di **P-115** dan dirender oleh portal ini.

## Scope
In:
- Route `/docs` dan `/docs/:slug` di SPA yang sudah ada (bukan toolchain kedua):
  sidebar berkelompok (mirror `docs/README.md`), pane konten, TOC "On this page"
  dari heading, breadcrumb, deep-link per heading (anchor `#slug`)
- Render markdown dari **satu sumber** `docs/*.md` (canonical) — react-markdown +
  remark-gfm; heading auto-slug + anchor; tabel & code block lebar men-scroll
  dalam containernya sendiri (halaman tak boleh scroll horizontal)
- Syntax highlighting + tombol "Copy" per code block; tema light/dark ikut token
  desain yang ada (Notion/shadcn semantic tokens, bukan slate hardcoded)
- **Mermaid** untuk diagram (dipakai P-115 untuk alur lifecycle)
- Pencarian klien-sisi (mis. MiniSearch/FlexSearch) atas isi seluruh dokumen,
  index dibangun saat build
- **API Reference**: render `openapi/aiforge.yaml` (Redoc/Scalar) sebagai
  halaman di portal
- **SDK & Integrasi**: halaman "Getting Started" dengan contoh pemanggilan.
  Tab per bahasa (Python/TypeScript/Go) bila P-087 sudah rilis; sebelum itu
  tampilkan `curl` + `fetch` sebagai baseline, tab SDK menyusul
- Sinkronisasi konten: langkah build `docs:sync` menyalin `docs/**/*.md` ke area
  yang bisa di-*bundle* Vite (`docs/` ada di luar `web/`), agar image FE tetap
  self-contained
- Entri nav "Documentation" (grup System / atau tautan di Topbar) + tautan di
  footer sidebar
Out:
- CMS/editor dokumen di dalam app (dokumen tetap ditulis sebagai `.md` di repo,
  di-review lewat PR)
- Portal publik tanpa login / halaman marketing (portal ini authed, seperti sisa
  SPA; build publik = future)
- i18n / multi-bahasa
- Komentar, feedback widget, analytics per halaman
- Konten naratif proses bisnis (itu P-115) dan penulisan SDK itu sendiri (P-087)

## Tasks
- [x] `docs:sync` script + wiring di `predev`/`prebuild` (salin `docs/*.md` +
      `docs/guides/*.md` → `src/content/docs/`, spec → `public/openapi/`; skip
      `docs/future/`; keduanya gitignored)
- [x] `src/features/docs/manifest.ts` — glob eager `?raw`, grup by numeric
      prefix, judul dari H1, `getDoc`/`groupedDocs`/`HOME_SLUG`
- [x] `src/features/docs/search.ts` + `search.test.ts` — MiniSearch index, snippet,
      guard query kosong
- [x] `src/features/docs/toc.ts` + `toc.test.ts` — heading H2/H3 via github-slugger
      (match anchor rehype-slug), abaikan `#` di code fence
- [x] `src/components/docs/Markdown.tsx` — react-markdown + remark-gfm + rehype
      slug/autolink/highlight + copy button + mermaid + tabel scroll + rewrite
      link `.md`→route
- [x] `src/components/docs/Mermaid.tsx` — mermaid di-import lazy, gagal → tampil source
- [x] `src/pages/docs/DocsLayout.tsx` — sidebar berkelompok + search box
- [x] `src/pages/docs/DocPage.tsx` — render by slug, TOC "On this page", 404 aman,
      honor `#anchor`
- [x] `src/pages/docs/ApiReferencePage.tsx` — RapiDoc atas `aiforge.yaml`
- [x] `src/pages/docs/GettingStartedPage.tsx` — auth token, curl/fetch, slot tab SDK
- [x] item nav "Documentation" + route di `App.tsx` (docs pages lazy-loaded)
- [x] tests: manifest, search, toc, Markdown (anchor/copy/link/table/mermaid),
      DocPage routing

## Acceptance Criteria
- [x] `/docs` merender seluruh `docs/*.md` dengan sidebar berkelompok; klik item →
      konten muncul; heading punya anchor deep-link yang berfungsi
- [x] pencarian sebuah istilah (mis. "acceptance criteria") mengembalikan
      dokumen yang memuatnya dan menautkannya
- [x] halaman **API Reference** menampilkan endpoint dari `aiforge.yaml` (RapiDoc,
      spec di-serve same-origin dari `/openapi/aiforge.yaml`)
- [x] code block ter-highlight, tombol Copy menyalin isinya
- [x] diagram mermaid pada sebuah dokumen ter-render sebagai gambar (komponen
      Mermaid; render SVG akhir perlu dibuktikan di browser)
- [x] responsif ≥768px dan mode gelap benar (token, bukan warna keras); tak ada
      scroll horizontal pada body meski ada tabel/kode lebar
- [x] "Getting Started" menampilkan minimal satu contoh call yang benar terhadap
      API (Bearer token; body `{"inputs":{…}}` sesuai `PredictRequest`), dan
      menyiapkan slot tab SDK untuk P-087

## Notes

### Kenapa in-SPA, bukan Docusaurus/Starlight
Stack FE sudah Vite+React+Tailwind+Radix (§5). Menambah generator situs statis =
toolchain, build, dan deploy kedua. Portal in-SPA memakai router, tema, dan image
FE yang sama — satu build, satu deploy. Trade-off: kita menulis sedikit shell
docs sendiri (sidebar/TOC/search) alih-alih dapat gratis dari Starlight. Bila
kelak butuh portal publik SEO-friendly, pertimbangkan Starlight sebagai build
terpisah — tapi jangan sekarang, dan jangan fork konten (tetap `docs/*.md`).

### Sumber tunggal konten
Dokumen tetap `docs/*.md` yang sama yang dibaca kontributor/agent. Portal
**merender**-nya, tidak menyalin-manual. `docs/` berada di luar `web/`, jadi
butuh `docs:sync` (atau `server.fs.allow`) — pilih sync agar image produksi
self-contained. Jangan biarkan dua salinan konten hidup berdampingan; itu pasti
divergen.

### API Reference
Render dari `openapi/aiforge.yaml` (228KB, sudah ada). Redoc/Scalar bisa
di-*bundle* atau di-generate saat build jadi HTML statis lalu di-embed. CSP
portal harus mengizinkan aset yang di-inline; hindari CDN eksternal (samakan
dengan aturan self-contained artifact/deploy).

### Ketergantungan ke P-087
Tab kode SDK (Python/TS/Go) baru bermakna setelah SDK rilis & ter-publish.
Sampai itu, halaman SDK menampilkan `curl` + `fetch` yang pasti jalan, dan
menyiapkan struktur tab agar penambahan snippet SDK nanti = tempel konten, bukan
rombak layout. Catat di P-087 bahwa contoh-contohnya menjadi sumber tab ini.

### Bukan business logic
Portal murni penyaji statis: parsing markdown + index cari + render OpenAPI.
Tidak ada state server, tidak ada aturan bisnis di FE (§4). Aman di-cache.

## Status Log

**2026-07-11 — Selesai.** Portal dokumentasi in-SPA di `/docs`, satu build/deploy
bersama sisa FE (bukan Docusaurus/Starlight terpisah).

Yang dibangun:
- **Single-source sync** — `web/scripts/sync-docs.mjs` menyalin `docs/*.md` +
  `docs/guides/*.md` → `src/content/docs/` (flat, skip `README.md` & `docs/future/`)
  dan `openapi/aiforge.yaml` → `public/openapi/aiforge.yaml`. Di-wire ke `predev`/
  `prebuild`; keduanya gitignored jadi tak ada dua salinan konten di git.
- **Manifest** (`features/docs/manifest.ts`) — glob eager `?raw`, grup by prefix
  numerik (Overview 1–4, Solution & Capability 5–7, Data & Features 8–9, ML
  Lifecycle 10–17, Platform Management 18–21, Technical Design 22–26, UX/Stack/
  Roadmap 27–30, + Guides + Reference), judul dari H1, `HOME_SLUG=01-introduction`.
- **Render** (`components/docs/Markdown.tsx`) — react-markdown + remark-gfm +
  rehype-slug/autolink/highlight; `pre`→CodeBlock dengan tombol Copy dan deteksi
  `language-mermaid`; `a`→DocLink me-rewrite `*.md`→`/docs/slug`, http→tab baru,
  `#`→anchor; `table` dibungkus `.docs-table-wrap` (scroll dalam container, body
  tak pernah scroll horizontal). Highlight token adaptif light/`.dark`.
- **Mermaid** (`components/docs/Mermaid.tsx`) — import lazy, `securityLevel:'strict'`,
  gagal render → tampilkan source (tak pernah blank).
- **Search** (`features/docs/search.ts`) — MiniSearch atas judul+isi, snippet,
  guard query kosong.
- **TOC** (`features/docs/toc.ts`) — H2/H3 via github-slugger (match id rehype-slug),
  abaikan `#` di code fence.
- **API Reference** (`pages/docs/ApiReferencePage.tsx`) — RapiDoc (web component,
  aman React 19, self-contained—no CDN) atas `/openapi/aiforge.yaml` same-origin;
  gagal muat → fallback tautan spec mentah.
- **Getting Started** (`pages/docs/GettingStartedPage.tsx`) — tab curl/fetch yang
  pasti jalan (body `{"inputs":{…}}` sesuai `PredictRequest`); slot tab SDK
  Python/Go "menyusul" menunggu P-087.
- **Nav** — item "Documentation" (grup System, ikon BookOpen) + route `/docs`
  lazy-loaded (Suspense) supaya react-markdown/highlight.js/rapidoc/mermaid tak
  masuk bundle awal.

Bug ketemu & fix:
- pnpm store lama (`/app/.pnpm-store`) hilang & `node_modules/.bin` root-owned →
  set store-dir ke `~/.local/share/pnpm/store`, install fresh; vitest sempat
  makan test file dari `node_modules.old/` → dipindah keluar.
- `tsc -b` gagal (RapiDoc tanpa tipe) → `src/types/rapidoc.d.ts` (bare module decl).
- Test copy-button match teks di dalam span highlight → assert lewat
  `.docs-code pre` `textContent`.
- `window.scrollTo` unimplemented di jsdom → di-guard try/catch.
- Bundle awal 1.8MB → lazy docs pages, turun ke 1.44MB.

Status: `tsc` + build lolos, 22 test docs baru hijau (total 218), lint bersih,
dev server verifikasi serve `/docs` dan `/openapi/aiforge.yaml`. **Render SVG
mermaid akhir belum dibuktikan di browser**; tab SDK menunggu P-087 rilis.
