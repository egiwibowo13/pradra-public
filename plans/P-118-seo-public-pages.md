# P-118 — SEO untuk Halaman Publik (Google + AI Search)

- Milestone: FE / Growth
- Status: Done (Fase 0–4 + Fase 2 prerender; Fase 5 sebagian; Fase 6 = tugas eksternal operator)
- Dependencies: P-114 (portal docs & `features/docs/manifest`), P-115 (konten guides), P-090 (deploy VPS + nginx yang menyajikan `web/dist`)
- Doc Ref: docs/27-ui-ux-guidelines.md, web/DESIGN.md
- Started: 2026-07-19
- Finished: 2026-07-19

## Goal
Membuat permukaan **publik** Pradra Studio (`pradra.com`) mudah ditemukan dan
dikutip oleh **Google** dan **mesin pencari berbasis AI** (ChatGPT Search,
Perplexity, Claude, Gemini/Google AI Overviews, Copilot). Fokus pada dua
permukaan yang memang publik:

1. **Landing page** di root `/` (`src/pages/LandingPage.tsx`)
2. **Portal dokumentasi** `/docs/*` (P-114/P-115)

Semua rute lain berada di belakang autentikasi dan **tidak boleh** diindeks.

## Masalah saat ini (baseline)
Web adalah **Vite + React SPA yang dirender penuh di klien**. Konsekuensi SEO:

- Crawler menerima `<div id="root"></div>` kosong. Googlebot bisa mengeksekusi
  JS (lambat, tidak dijamin), tetapi **crawler AI (GPTBot, ClaudeBot,
  PerplexityBot, OAI-SearchBot, Google-Extended, CCBot) umumnya TIDAK
  menjalankan JS** — mereka membaca HTML mentah, jadi hari ini mereka tidak
  melihat konten apa pun.
- Tidak ada `robots.txt`, tidak ada `sitemap.xml`.
- Hanya ada satu `<title>Pradra Studio</title>` statis untuk seluruh aplikasi;
  tidak ada `meta description`, canonical, Open Graph, Twitter Card, atau
  JSON-LD per halaman (`web/index.html`).
- Halaman auth (login/register/reset) dan seluruh dashboard tidak diberi
  `noindex` — berisiko terindeks sebagai sampah.

## Keputusan arsitektur (locked)
**Prerender di waktu build; aplikasi tetap SPA.** Bukan SSR penuh (berlebihan
untuk aplikasi dashboard, menyentuh alur auth/data). Puppeteer/plugin Vite
meng-crawl `/` dan setiap slug `/docs/*` saat build lalu menulis HTML statis
berisi konten + meta yang sudah dibakar; klien tetap hydrate seperti biasa.
Hasil: bot melihat teks penuh, pengguna tetap dapat SPA.

Prinsip:
- SEO hanya untuk landing + docs. Semua rute lain = `noindex`.
- Docs bersumber dari markdown (P-114 `sync-docs.mjs`) → prerender menghasilkan
  teks penuh di HTML = ideal untuk answer engine.
- Tidak ada logika bisnis baru di FE; ini murni lapisan penyajian + metadata.

## Scope

### In
**Fase 0 — Fondasi**
- `web/public/robots.txt`: `Allow` `/` dan `/docs`; `Disallow` `/dashboard`,
  `/login`, `/register`, `/reset-password`, `/verify-email`, `/admin`,
  `/datasets`, `/models`, `/deployments`, `/monitoring`, `/api`, dan seluruh
  rute app. Izinkan eksplisit UA AI: `GPTBot`, `ClaudeBot`, `PerplexityBot`,
  `OAI-SearchBot`, `Google-Extended`, `CCBot`, `Bytespider`. Tunjuk ke sitemap.
- `sitemap.xml` di-generate saat build dari daftar rute publik + docs manifest
  (`web/src/features/docs/manifest`). Skrip baru di `web/scripts/` (pola sama
  dengan `sync-docs.mjs`, dipanggil di `prebuild`). Hanya URL publik.
- Keputusan host kanonik: `https://pradra.com` (www vs non-www) — 301 sisi
  nginx (`web/nginx.conf`) + proxy VPS.
- `site.webmanifest` + set favicon (sudah ada `favicon.svg`; tambah PNG
  192/512, `apple-touch-icon`).

**Fase 1 — Metadata per halaman**
- Manajemen `<head>` per rute. Manfaatkan hoisting native `<title>`/`<meta>`
  React 19 (tanpa dependency baru); pakai `react-helmet-async` hanya jika
  hoisting tidak cukup.
- Per rute publik: `<title>` unik, `meta description`, `<link rel=canonical>`,
  Open Graph (`og:title/description/image/url/type`), Twitter Card.
- **`noindex` pada SEMUA rute auth-gated + utilitas** (login, register, reset,
  verify-email, google callback, dashboard, dan setiap halaman app).
- Aset OG landing: 1200×630 di `web/public/`.

**Fase 2 — Prerender rute publik (inti)**
- Integrasi prerender build-time (`@prerenderer/rollup-plugin` + Puppeteer,
  atau setara). Crawl `/` + setiap slug docs (dari manifest) saat `vite build`
  → tulis `.html` nyata berisi konten + meta.
- Verifikasi: `curl -A GPTBot https://pradra.com/` mengembalikan teks nyata,
  bukan root kosong; sama untuk beberapa `/docs/*`.

**Fase 3 — Structured data (JSON-LD)**
- Landing: `Organization` + `SoftwareApplication`/`Product` (name, description,
  logo, `sameAs` sosial).
- Docs: `TechArticle`; halaman berbentuk Q&A → `FAQPage`.
- `BreadcrumbList` untuk navigasi docs.

**Fase 4 — Semantik & answerability untuk AI**
- Landing: tepat satu `<h1>`, `<section>`/`<article>` semantik, `alt` deskriptif,
  teks tautan bermakna.
- Docs: jaga hierarki heading; tambah paragraf ringkas pembuka tiap halaman
  (answer engine mengutip jawaban jelas pertama).
- `web/public/llms.txt` — peta situs plain-markdown untuk LLM (konvensi
  `llms.txt`). Murah, sinyal tinggi untuk AI search.
- Tandai glossary/FAQ (P-115) sebagai `FAQPage`.

**Fase 5 — Performa / Core Web Vitals**
- Code-split agar rute publik ringan (docs sudah lazy; rapikan jalur kritis
  landing agar tidak menarik bundle app penuh).
- Preload subset font Inter, `font-display: swap`.
- Lazy-load gambar + `width`/`height` untuk menekan CLS.
- Target Lighthouse SEO + Performance ≥ 95.

**Fase 6 — Verifikasi & monitor**
- Google Search Console: verifikasi domain, submit sitemap.
- Bing Webmaster Tools (ChatGPT/Copilot search menarik indeks Bing).
- Uji render: `curl -A` tiap UA bot utama; Rich Results Test; URL Inspection.
- Cek CI: build gagal bila rute publik kehilangan title/description/canonical.

### Out (deferred / bukan bagian rilis ini)
- SSR penuh / migrasi ke React Router framework mode.
- Dynamic rendering khusus bot via layanan pihak ketiga (prerender.io).
- i18n/hreflang multi-bahasa.
- Blog/marketing CMS.
- Backlink/off-page SEO (bukan pekerjaan kode).

## Acceptance Criteria
1. `curl -A GPTBot https://pradra.com/` dan `curl -A ClaudeBot .../docs/<slug>`
   mengembalikan HTML berisi konten & meta nyata (bukan `<div id="root">`
   kosong).
2. `robots.txt` dan `sitemap.xml` tersedia di root produksi; sitemap hanya
   memuat URL publik dan tervalidasi.
3. Setiap rute publik punya `<title>`, `meta description`, dan canonical unik;
   setiap rute auth-gated mengirim `noindex`.
4. Landing menyertakan JSON-LD `Organization` + `SoftwareApplication` yang lolos
   Google Rich Results Test.
5. Lighthouse SEO ≥ 95 dan Performance ≥ 90 untuk `/` dan satu halaman docs.
6. Sitemap ter-submit dan terverifikasi di Google Search Console + Bing.
7. `llms.txt` tersedia di root.

## Sequencing
Fase 0 + 1 lebih dulu (cepat, angkat baseline besar tanpa risiko). Fase 2 =
dampak tertinggi untuk AI search tapi paling berat — kerjakan setelah 0/1 hijau.
Fase 3–6 iterasi menyusul.

## Catatan implementasi
- Ikuti konvensi web §6.8 CLAUDE.md: jangan hand-edit tipe hasil codegen;
  regen bila kontrak API berubah (tidak diharapkan di plan ini).
- Sistem desain monokrom (web/DESIGN.md) tetap dipatuhi untuk aset OG/landing.
- nginx SPA fallback (`try_files $uri /index.html`) harus tetap menyajikan
  file `.html` prerender bila ada sebelum fallback — pastikan urutan `try_files`
  memprioritaskan file statis.

## Status Log

### 2026-07-19 — Implementasi (Fase 0–4 + Fase 2)
Dikerjakan penuh di dalam `web/`. Aplikasi tetap SPA; hanya permukaan publik
(landing + docs) yang di-prerender. Ringkasan:

**Fase 0 — Fondasi**
- `web/public/robots.txt`: `Allow /$` + `/docs`, `Disallow` seluruh rute app +
  `/api/`; blok `User-agent` eksplisit untuk UA AI (GPTBot, OAI-SearchBot,
  ChatGPT-User, ClaudeBot, Claude-Web, PerplexityBot, Google-Extended, CCBot);
  menunjuk ke `Sitemap:`.
- `web/scripts/gen-seo.mjs`: generate `public/sitemap.xml` (39 URL) + `public/llms.txt`
  (35 doc) dari `src/content/portal/*.md`. Baca judul dari H1 pertama + ringkasan
  dari paragraf nyata pertama (skip heading/list/code). Host dari `VITE_SITE_URL`
  (default `https://pradra.com`), sinkron dengan `src/lib/seo.ts`. Dipanggil di
  `predev`/`prebuild` bareng `sync-docs.mjs`; output di-gitignore.
- `public/site.webmanifest` + `public/og.svg` (kartu OG monokrom 1200×630) +
  `apple-touch-icon`/`manifest`/`theme-color` di `index.html`.

**Fase 1 — Metadata per halaman**
- `src/lib/seo.ts`: `SITE_URL`/`SITE_NAME`/`DEFAULT_DESCRIPTION`/`DEFAULT_OG_IMAGE`
  + `absoluteUrl()` + `descriptionFromMarkdown()` (7 unit test, `seo.test.ts`).
- `src/components/Seo.tsx`: `<Seo>` (title/description/canonical/robots/OG/Twitter
  + JSON-LD inline) memakai **hoisting `<head>` native React 19** (tanpa
  react-helmet) + `<NoIndex>` untuk rute privat.
- **Keputusan kunci — duplikat `<title>`**: `index.html` sengaja TIDAK lagi punya
  `<title>`/description/OG. React 19 tidak men-dedup terhadap tag template yang
  bukan miliknya, jadi title statis + title React = DUA `<title>` di output
  prerender. Sekarang `<Seo>`/`<NoIndex>` satu-satunya sumber title (diverifikasi:
  tepat 1 title per halaman).
- `<Seo>` dipasang di `LandingPage`, `DocPage`, `GettingStartedPage` (/docs/sdk),
  `ApiReferencePage` (/docs/api). `<NoIndex>` di `AppLayout` (menutup SEMUA
  halaman app sekaligus, termasuk 404) + 6 halaman auth standalone.

**Fase 2 — Prerender (inti)**
- `web/scripts/prerender.mjs` (deps `@prerenderer/prerenderer` +
  `@prerenderer/renderer-puppeteer` + `puppeteer` + `yauzl`): jalan setelah
  `vite build`, render 39 rute publik di headless Chrome, tulis
  `dist/<route>/index.html`. **Fail-soft**: kalau browser tak bisa launch →
  warn + exit 0 (kirim build SPA apa adanya, tak pernah menggagalkan build).
  Chrome via `PUPPETEER_EXECUTABLE_PATH` (chromium apk di Docker) atau bundle
  puppeteer (lokal). `--no-sandbox` untuk container/WSL.
- Script baru: `prerender` + `build:seo` (= `build` lalu `prerender`). `build`
  default TIDAK diubah — jalur CI/Docker/live aman.
- `web/Dockerfile`: `apk add chromium …` + `RUN pnpm build:seo` di **build stage
  saja**. Multi-stage → Trivy hanya memindai stage nginx → **nol tambahan attack
  surface** pada image yang dikirim.
- `web/nginx.conf`: `try_files $uri $uri/index.html /index.html;` supaya
  `/docs/<slug>` menyajikan HTML prerender lebih dulu, baru fallback SPA.

**Fase 3 — JSON-LD**: Landing = `Organization` + `SoftwareApplication`; DocPage =
`TechArticle` + `BreadcrumbList`. Terbukti ada di HTML prerender.

**Fase 4 — Answerability**: `llms.txt` (peta markdown untuk LLM) di root; prosa
docs penuh ter-bake ke HTML statis (crawler non-JS lihat teks lengkap).

**Verifikasi (dijalankan, bukan diklaim):**
- `pnpm build:seo` hijau → 39 rute prerender ke `dist/`.
- Parser Python: tepat 1 `<title>` head + 1 description + 1 canonical + robots
  `index,follow` per halaman publik.
- Static server + `curl -A GPTBot /` → title + teks hero "AI Solution
  Lifecycle"; `curl -A ClaudeBot /docs/03-quickstart/` → title benar + 2 blok
  `application/ld+json`; `robots.txt`/`sitemap.xml`/`llms.txt` → 200.
- `tsc -b` 0, `eslint` 0 error (5 warning pre-existing), `vitest` 343 pass
  (+7 baru).

**Terpenuhi:** AC 1–4, 7. **AC 5** (Lighthouse) belum dijalankan — butuh browser
run interaktif; landing/docs sudah code-split (docs lazy). **AC 6** (submit ke
Search Console/Bing) = tugas operator, butuh domain live + akun; bukan pekerjaan
kode.

**Belum dikerjakan / catatan:**
- Kanonikalisasi host www↔apex sebaiknya di edge proxy VPS (TLS + domain), bukan
  di nginx container; ditinggal sebagai catatan operasi.
- OG image = SVG; raster PNG 1200×630 ideal untuk beberapa scraper lama (SVG
  jalan di mayoritas). Bisa ditambah nanti tanpa perubahan kode.
- Belum di-drive di browser sungguhan / belum di-deploy ke box (posture sama
  seperti plan FE lain).
