# P-018 — Onboarding Templates & Guided First-Run (sample solutions + datasets + getting-started guide)

- Milestone: M1 (Auth/onboarding extension) + FE
- Status: DONE (control plane + FE) — E2E tour vs live Python runtime pending
- Dependencies: P-109 (self-serve registration), P-190 (subscription quota — HARUS dikoordinasikan, lihat D2), P-030/031/032 (dataset ingest/validate/version), P-020/021 (solution/capability), P-033/034 (feature set), P-088 (transform expressions — dipakai di template), P-115 (docs/guides — link tujuan tour). P-016 (Google login) opsional: seeder dipanggil di titik yang sama untuk sign-up sosial.
- Doc Ref: docs/03-core-concepts.md, docs/05-ai-solution.md, docs/08-dataset-management.md, docs/27-ui-ux-guidelines.md, docs/guides/ (quickstart)
- Started: —
- Finished: —

## Goal

User baru yang selesai register **tidak mendarat di platform kosong**: workspace
default langsung berisi **3 sample AI Solution + 3 sample Dataset** yang
realistis (bukan data acak, 500–1000 baris), plus **panduan getting-started**
di first login yang menuntun user dari explore solution → capability → dataset
→ feature set → training → evaluation → registry → deployment. Sample = bahan
belajar sekaligus demo nilai platform ("Business First": user melihat solusi
bisnis jadi, bukan halaman CRUD kosong).

## Konteks bisnis

- **Aktivasi funnel**: register (P-109/P-016) sudah one-click; tapi platform
  kosong = drop-off di menit pertama. Sample + guide = "aha moment" (model
  terlatih pertama) tercapai tanpa user harus punya data sendiri dulu.
- **Belajar dengan alur nyata**: tour memakai jalur produk sungguhan (training
  → acceptance gate → registry → deploy), bukan simulasi. User belajar konsep
  hierarki (Solution → Capability → Dataset/FeatureSet → Model → Deployment)
  dengan vocabulary docs/03 persis.
- **Batas**: sample bukan "demo mode" terpisah — mereka resource biasa di
  workspace user (bisa diedit/dihapus), hanya ditandai `is_sample` dan tidak
  memakan quota plan.

## Keputusan terkunci

**D1 — Seeding lewat service layer, bukan SQL.** Modul baru
`internal/modules/onboarding` men-seed via port structural-typing (pola
P-148/P-190: onboarding tidak meng-import modul lain, deklarasi interface kecil
sendiri, `main.go` yang menyambungkan): `SolutionCreator`, `CapabilityCreator`,
`DatasetIngestor`, `FeatureSetCreator`. Dataset memakai **`dataset.Ingest`**
(`service.go:123` — create+validate+version satu panggilan, jalur yang sama
dengan connector P-085) sehingga stats/validation/lineage asli, bukan row palsu.

**D2 — Sample TIDAK memakan quota plan (kritis).** Plan `regular` (seed 0037)
= `max_solutions:1`. Tanpa penanganan, 3 sample solution membuat user regular
tidak bisa membuat solution sendiri sama sekali (403 di solution pertamanya).
Maka: migration menambah `is_sample boolean NOT NULL DEFAULT false` pada
`ai_solutions` dan `datasets`; `ai_solution` `repo.CountByOrg`
(`repository.go:104`) dikecualikan `WHERE is_sample = false`. Capability sample
tinggal di solution sample → `CountBySolution` (per-solution) tidak menyentuh
solution milik user → tidak perlu perubahan. Dataset tidak punya seeded limit
(P-190) → flag dipakai untuk badge FE saja. Seeder membuat resource lewat
service dengan input `IsSample: true` (field baru di `CreateInput`/`IngestInput`,
default false — jalur HTTP publik TIDAK boleh bisa men-set true; hanya seeder).

**D3 — Async pasca-register, idempotent, best-effort.** `user.Register` (dan
`CompleteGoogle` P-016) memanggil port baru `OnboardingSeeder.Seed(workspaceID,
userID)` via **goroutine setelah commit** (ingest 3 CSV + materialize = terlalu
lambat untuk request register; pola async connector/P-143). Gagal seed = log
warning, registrasi TIDAK terpengaruh. Idempotent: `Seed` cek dulu "sudah ada
solution `is_sample` di workspace ini?" → skip. FE dashboard mem-poll list
biasa — sample muncul beberapa detik setelah mendarat (tidak butuh mekanisme
notifikasi baru).

**D4 — Data sample: deterministik, berkorelasi realistis, committed.**
Generator Python `scripts/generate-sample-data.py` (seeded RNG, stdlib+numpy
saja, dijalankan manual saat build plan — output CSV di-commit) menulis
`assets/sample-data/*.csv`, di-embed ke binary via `go:embed` (3 file ±100–250KB
total; image `scratch` tidak bisa mount file). Data HARUS punya sinyal nyata
(korelasi fitur→target + noise + sedikit missing value untuk demo validation
stats) supaya LightGBM default menghasilkan model yang **lolos acceptance
criteria sample** — tour gagal kalau gate menolak modelnya sendiri. Direktori
`samlpe-data/` (typo, berisi draft `customer_churn_data.csv` 100 baris) diganti:
schema-nya dipertahankan sebagai dataset #1, di-regenerate 800 baris, lalu
direktori lama dihapus.

**D5 — Tiga template = tiga tipe capability berbeda** (menunjukkan lebar
platform, sesuai contoh "Asset Intelligence" di docs):

| # | Solution | Dataset (baris) | Capability (tipe) | Target |
|---|---|---|---|---|
| 1 | **Customer Intelligence** — kurangi churn pelanggan subscription | `customer_churn.csv` (800) | Churn Prediction (`classification`) | `churn_label` 0/1, ±25% positif |
| 2 | **Asset Intelligence** — cegah downtime mesin | `machine_sensor_readings.csv` (1000) | Failure Prediction 30d (`classification`) | `failure_within_30d` 0/1, ±18% positif |
| 3 | **Retail Intelligence** — rencanakan stok mingguan | `weekly_retail_demand.csv` (750) | Weekly Demand Estimate (`regression`) | `units_sold` numerik |

Skema kolom (kunci; generator boleh menambah kolom pendukung, jangan mengurangi):
1. `customer_id, tenure_months, monthly_charges, total_charges, last_login_date, signup_timestamp, total_transactions, average_order_value, churn_label` — churn prob = logistic(tenure↓, charges↑, recency last_login↑, transactions↓); `total_charges ≈ tenure×monthly+noise`; ±3% `average_order_value` kosong.
2. `machine_id, machine_type, operating_hours, temperature_c, vibration_mm_s, pressure_bar, load_percent, last_maintenance_date, failure_within_30d` — failure prob naik dgn vibration/temperature/jam-sejak-maintenance/load; `machine_type` kategorikal 3 nilai.
3. `store_id, product_category, week_start_date, base_price, discount_percent, promo_flag, holiday_flag, avg_temperature_c, units_sold` — demand = base kategori × elastisitas harga × uplift promo/holiday × musiman(minggu) + noise.

Kolom tanggal disengaja: feature set sample memakai **transform P-088**
(`days_since(last_login_date)`, `days_since(last_maintenance_date)`) — sekalian
mengajarkan fitur turunan, dan kontraknya lolos gate P-089 karena kolom sumber
dideklarasikan di `input_schema` (required).

**D6 — Kedalaman seed: siap-latih, belum dilatih.** Per solution: solution
(status draft, `business_domain` terisi, description business-first) + 1
capability (kontrak input/output lengkap sesuai kolom dataset + `acceptance_criteria`
preset, mis. churn `accuracy >= 0.75`, regression metric utama P-050 — agent
WAJIB cek nama metric persis di `evaluation`/P-050 sebelum menulis kriteria) +
dataset ingested (validated, v1) + feature set defined **dan version v1
ter-materialize** (training tinggal satu klik). **Training sengaja TIDAK
di-pre-run**: butuh Python runtime hidup, dan menjalankan training pertama
adalah momen belajar inti tour. Tidak ada model/deployment sample.

**D7 — Panduan FE = Getting Started checklist, tanpa dependency tour lib
baru.** Bukan react-joyride (dep baru, spotlight rapuh). Dua komponen:
1. **`WelcomeDialog`** — muncul sekali di first login (state server-side, bukan
   localStorage — konsisten lintas device): sapaan + ringkas 3 sample + CTA
   "Start the tour" / "Skip".
2. **`GettingStartedCard`** di `DashboardPage` — checklist 8 langkah persist
   sampai selesai/dismiss; tiap langkah: judul, 1 kalimat, link route + link
   `/docs` guide terkait (quickstart P-115). Selesai-otomatis bila bisa dicek
   murah dari query existing (lihat tabel), selain itu tandai-saat-dikunjungi.

| Langkah | Route | Deteksi selesai |
|---|---|---|
| 1. Kenali sample solution | detail Customer Intelligence | visited (FE mark) |
| 2. Pahami kontrak capability + acceptance criteria | tab capability | visited |
| 3. Lihat dataset + validation stats | detail dataset churn | visited |
| 4. Lihat feature set + fitur turunan `days_since` | detail feature set | visited |
| 5. Jalankan training (LightGBM default) | halaman training | ada experiment di workspace (count>0) |
| 6. Baca experiment & evaluation report | detail experiment | ada evaluation succeeded |
| 7. Publish model lewat registry (gate) | registry | ada model Published |
| 8. Deploy + coba prediksi | deployment | ada deployment Running / prediction pertama |

**D8 — State onboarding di server.** Migration menambah
`users.onboarding_state jsonb NOT NULL DEFAULT '{}'`
(`{"welcome_dismissed":bool,"tour_dismissed":bool,"steps":{"1":true,...}}`).
Endpoint: `GET /me/onboarding`, `PUT /me/onboarding` (merge, Bearer; modul
`user`). Kecil, bukan tabel baru.

**D9 — Sample terlihat jelas & bisa dibuang.** FE badge "Sample" (chip gray,
DESIGN.md monochrome) di baris list solutions/datasets (field `is_sample` ikut
di response + OpenAPI). Delete memakai jalur delete biasa — tidak ada proteksi
khusus; user boleh membersihkan. Tidak ada endpoint re-seed di P-018 (nice-to-
have menyusul: tombol "Restore samples").

## Data model — migration `0045_onboarding_templates`

Nomor setelah 0044 (P-016); geser bila urutan mendarat beda.

```sql
ALTER TABLE ai_solutions ADD COLUMN is_sample boolean NOT NULL DEFAULT false;
ALTER TABLE datasets     ADD COLUMN is_sample boolean NOT NULL DEFAULT false;
ALTER TABLE users        ADD COLUMN onboarding_state jsonb NOT NULL DEFAULT '{}';
-- down: DROP ketiga kolom.
```

## Peta file (create ✚ / edit ✎)

| File | Isi |
|---|---|
| ✚ `scripts/generate-sample-data.py` | generator deterministik (seed tetap, mis. 42); `python3 scripts/generate-sample-data.py` menulis ulang 3 CSV; komentar berisi spesifikasi korelasi D5 |
| ✚ `assets/sample-data/{customer_churn,machine_sensor_readings,weekly_retail_demand}.csv` | hasil generator, di-commit |
| ✚ `internal/modules/onboarding/{seeder.go, templates.go, seeder_test.go}` | `templates.go`: definisi 3 template (nama, deskripsi, kontrak, acceptance criteria, feature set + transform) + `go:embed` CSV. `seeder.go`: port interfaces + `Seed(ctx, workspaceID, userID)` idempotent, urutan per solution: solution → capability → ingest dataset → feature set → materialize version; error di tengah = log + lanjut template berikutnya (jangan setengah-berhenti semua) |
| ✎ `internal/modules/user/{service.go, model.go, repository.go, http.go}` | `SetOnboardingSeeder(port)`; `Register` (dan `CompleteGoogle` P-016) → `go seeder.Seed(...)` setelah sukses; `GetOnboarding`/`UpdateOnboarding` (+ handler `/me/onboarding`, mount di `MountProtectedRoutes`) |
| ✎ `internal/modules/ai_solution/{model.go, service.go, repository.go}` | `CreateInput.IsSample`; `CountByOrg` exclude sample; `is_sample` di JSON |
| ✎ `internal/modules/dataset/{model.go, service.go, repository.go}` | `IngestInput.IsSample`; `is_sample` di JSON |
| ✎ `cmd/aiforge/main.go` | construct `onboarding.NewSeeder(...)` + wiring port (adapter kecil pola `orgSelfServeProvisioner`) |
| ✎ `openapi/aiforge.yaml` | `is_sample` di `Solution`/`Dataset`; path `/me/onboarding` GET/PUT + schema `OnboardingState`; `pnpm api:gen` |
| ✚ `web/src/features/onboarding/onboarding.ts` (+test) | get/put state, tipe langkah, aturan deteksi selesai |
| ✚ `web/src/components/onboarding/{WelcomeDialog,GettingStartedCard}.tsx` (+tests) | D7; reuse Radix Dialog + komponen shared; progress bar % langkah |
| ✎ `web/src/pages/DashboardPage.tsx` | render keduanya (query state + resource counts) |
| ✎ list pages solutions/datasets | chip "Sample" bila `is_sample` |
| ✎ `docs/LOCAL_DEV.md` | catatan: seeding butuh MinIO hidup; cara regenerate CSV |

Tidak ada env var baru — seeding selalu aktif (toggle tidak perlu: idempotent,
best-effort; kalau kelak perlu, feature flag P-120 tersedia).

## Tasks

- [x] Generator + 3 CSV committed (2026-07-18; `samlpe-data/` lama belum dihapus — lakukan saat eksekusi).
- [x] **Validasi model lokal** — dilakukan dgn sklearn `HistGradientBoosting` (venv training-runtime; LightGBM tak terpasang — proxy setara). Hasil holdout 25%: churn AUC 0.834 / acc 0.790 (pos 23.6%), failure AUC 0.849 / acc 0.828 (pos 21.1%), demand R² 0.960 / MAE 16.4. Kriteria template dikunci dgn margin: churn `accuracy >= 0.72`, failure `accuracy >= 0.75`, demand `r2 >= 0.85` (nama metric final tetap WAJIB dicek ke P-050 saat eksekusi). Ulangi sekali dgn LightGBM asli saat E2E.
- [x] Migration **0044** (bukan 0045 — P-016 belum mendarat) up/down + verifikasi up/down/up di Postgres live (`aiforge-postgres` :5433).
- [x] `is_sample` di solution/dataset + exclude quota + test (HTTP publik tidak bisa set `is_sample` — `TestHTTPCreateRejectsIsSample`; DB `TestRepoSampleExcludedFromQuota`: sample tidak dihitung `CountByOrg`, `HasSample` melihatnya).
- [x] Modul `onboarding`: templates + seeder + unit test (fake ports: urutan panggilan, idempotensi, partial failure lanjut; kontrak/kriteria valid terhadap `ai_capability.ValidateInputTypes` + feature set valid terhadap `feature_engineering.ValidateFeatures`/`ValidateTransformColumns` memakai header CSV embed).
- [x] Hook register (password) + test (seeder dipanggil sekali, register tetap sukses saat seeder error). Sosial (`CompleteGoogle`) **ditunda** — P-016 belum di master; tambahkan `go seeder.Seed(...)` yang sama saat P-016 mendarat.
- [x] `/me/onboarding` GET/PUT + test (default `{}`, PUT deep-merge `steps`, butuh Bearer).
- [x] OpenAPI + `pnpm api:gen` + `make openapi-lint` (clean; Docker tersedia).
- [x] FE: onboarding.ts, WelcomeDialog, GettingStartedCard (8 langkah D7), chip Sample (solutions+datasets), vitest (7 test baru).
- [ ] E2E lokal (stack compose penuh): register user baru → sample muncul → jalankan tour langkah 1–8 sungguhan sampai deployment + prediksi. **Belum** — butuh Python training runtime hidup; seeder/kontrak/feature set sudah terbukti materializable lewat validator asli + DB live.
- [x] `go build/vet/test` (repo-wide hijau) + web `tsc -b`/build/eslint/vitest (319 test) hijau.

## Test plan

- Unit seeder: 3 solution + 3 dataset + 3 capability + 3 feature set dibuat dgn `IsSample=true`; `Seed` kedua kali = no-op; error ingest dataset #2 → template #3 tetap dibuat; nama/kontrak konsisten kolom CSV (test membaca CSV embed dan mencocokkan header vs `input_schema`).
- Quota: org dgn 3 sample + plan regular (`max_solutions:1`) → user masih bisa create 1 solution sendiri; solution ke-2 → 403.
- HTTP: `POST /ai-solutions` body dgn `is_sample:true` → diabaikan/422 (`DisallowUnknownFields` existing akan menolak — pastikan field TIDAK ada di request schema, hanya di response).
- `/me/onboarding`: default `{}`; PUT merge; butuh Bearer.
- FE: WelcomeDialog muncul hanya saat `welcome_dismissed` false; checklist menandai langkah otomatis dari count query; dismiss persist.
- Integrasi DB: migration; `CountByOrg` exclude; ingest sample end-to-end (skip tanpa `AIFORGE_DB_DSN`/storage).

## Acceptance criteria

- [ ] Register baru → ≤ ~10 detik kemudian dashboard menampilkan 3 sample solution + 3 sample dataset (badge "Sample"), tanpa memakan quota plan.
- [ ] Dataset sample berstatus validated + punya version v1 + stats profil terisi; 500–1000 baris data berkorelasi realistis (bukan uniform random).
- [ ] Feature set tiap template punya version ter-materialize, termasuk fitur turunan `days_since(...)`.
- [ ] First login → WelcomeDialog; dashboard → Getting Started checklist 8 langkah dgn link route + docs; progress persist lintas sesi/device.
- [ ] Menjalankan tour end-to-end pada template churn menghasilkan model yang **lolos acceptance gate** dan bisa dideploy + melayani prediksi (dibuktikan E2E lokal).
- [ ] Seeder gagal (mis. MinIO mati) → register tetap sukses, hanya log warning; retry register user lain tidak dobel-seed.
- [ ] User bisa menghapus sample; tidak muncul lagi (tidak ada re-seed otomatis).

## Out of scope

Re-seed/restore samples endpoint; template marketplace (P-170); sample untuk
tipe generative/agent (butuh provider LLM — tidak bisa jalan offline); tour
spotlight/overlay interaktif ala joyride; lokalisasi konten template (Inggris
dulu, konsisten dgn UI); pre-trained sample model.

## Catatan eksekusi untuk agent

1. **Baca dulu**: `internal/modules/dataset/service.go` (`Ingest`),
   `internal/modules/ai_capability/contract.go` (vocabulary `FieldType` — kontrak
   template harus valid), `internal/modules/feature_engineering/{model,expr}.go`
   (shape definisi + grammar transform), `evaluation`/P-050 (nama metric persis
   untuk acceptance criteria), `cmd/aiforge/main.go:200-260` (wiring),
   `web/src/pages/DashboardPage.tsx`.
2. Urutan angka penting: kriteria acceptance memakai nama metric yang benar-benar
   ditulis evaluation report — salah nama = gate tidak pernah lolos = tour macet
   di langkah 7. Verifikasi dengan test yang menjalankan validator kriteria.
3. `reference_time` P-088: materialisasi memakai `created_at` dataset version
   (frozen) — nilai `days_since` di training vs serving memang beda by design;
   jangan "membetulkan".
4. Seeder di goroutine: pakai context detached dgn timeout (mis. 2 menit), bukan
   context request (sudah selesai saat register return) — pola `knowledge.Ingest`.
5. `is_sample` hanya di response schema OpenAPI, JANGAN di request schema.
6. Konten copy (deskripsi solution, langkah tour) tulis business-first, hindari
   jargon ML mentah — cocokkan tone `docs/guides/`.
7. Ikuti §6.3 routing, `domerr`, `pnpm api:gen` sebelum kode FE.

## Status Log

| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-18 | REWORK (control plane + FE) | Flow diubah dari "auto-seed 3 sample diam-diam saat register" → **picker interaktif**: first login menawarkan 3 template, user pilih **satu**, sistem seed **hanya itu** sinkron (dialog progress), lalu checklist deep-link ke resource yang baru dibuat + highlight langkah berikutnya. Backend: `onboarding.Template.Key` + `TemplateByKey`; `Seeder.SeedTemplate(ws,uid,key)→SeedResult{Solution,Capability,Dataset,FeatureSet ID}` (drop `Seed` all-3 + `HasSample` idempotency global). `user`: hapus auto-seed di `Register`, port `OnboardingSeeder{KnownTemplate,SeedTemplate}` (+ `SeededTemplate` DTO), `ChooseTemplate(user,ws,key)` idempotent (guard via `state.template`, seed gagal → tak persist, 422 untuk key tak dikenal), handler `POST /me/onboarding/template`. `main.go`: adapter `onboardingSeederAdapter` translate `SeedResult`→`user.SeededTemplate`. Quota tetap aman (`is_sample=true`, `CountByOrg` exclude) — picker 1 solution malah lebih ringan. OpenAPI: path `POST /me/onboarding/template` + `ChooseTemplateRequest`(enum 3 key) + `OnboardingTemplateRef` di `OnboardingState`; `pnpm api:gen` (Docker lint N/A di distro ini — YAML `yaml.safe_load` OK + `openapi-typescript` clean). FE: `onboarding.ts` (catalog `ONBOARDING_TEMPLATES`, `chooseTemplate`, `chosenTemplate`, `buildSteps(tpl)` deep-link, `nextStep`, `progress(steps,…)` signature baru), `WelcomeDialog`→picker 3 kartu + progress sinkron + Skip, `GettingStartedCard`→deep-link + "Do this next" + CTA "Choose a template" saat di-skip. Verifikasi: `go build/vet/test` repo-wide hijau; web `tsc -b`/build/eslint (hanya 5 warning pre-existing)/vitest **333** hijau (onboarding 12 test). Belum: E2E tour vs Python runtime (sama seperti baseline); `CompleteGoogle` sosial (P-016 belum di master). |
| 2026-07-18 | DONE (control plane + FE) | Diimplementasikan di branch `feat/P-018-onboarding-templates` dari `origin/master`. Migration **0044** (P-016 belum mendarat → geser dari 0045; verifikasi up/down/up di Postgres live). `is_sample` mengalir di `ai_solution`+`dataset` (model/repo/service), `CountByOrg` mengecualikan sample, `HasSample` untuk idempotensi. Modul `onboarding` (`assets/embed.go` `go:embed` 3 CSV; `templates.go` 3 template classification×2+regression dgn kontrak+kriteria `accuracy>=0.72/0.75`,`r2>=0.85` — nama metric diverifikasi vs `evaluator.py`; `seeder.go` port structural-typing + Seed idempotent best-effort partial-continue). Transform pakai bentuk 2-argumen asli `days_since(reference_time, col)` (bukan 1-arg di draft plan). `user`: port `OnboardingSeeder`, `go seeder.Seed` detached 2m pasca-register, `/me/onboarding` GET/PUT deep-merge `steps`. `main.go` 4 adapter. OpenAPI `is_sample`+`/me/onboarding`+`OnboardingState`, `make openapi-lint` clean, `pnpm api:gen`. FE: `features/onboarding/onboarding.ts` (+7 vitest), `WelcomeDialog`, `GettingStartedCard` (8 langkah, auto 5/7/8 dari count, manual visited-mark), chip `Sample` di solutions+datasets, render di DashboardPage. Go build/vet/test repo-wide hijau; web tsc/build/eslint/vitest (319) hijau; DB integration (`is_sample` round-trip, quota-exclude) hijau di :5433. Belum: E2E tour vs Python runtime; hook `CompleteGoogle` sosial (P-016 belum di master). `samlpe-data/` lama sengaja TIDAK dihapus (dihapus manual oleh user). |
| 2026-07-18 | TODO (planned) | Plan dibuat. Keputusan kunci: seeding via service ports (D1), sample exempt quota `regular` `max_solutions:1` (D2), async idempotent pasca-register (D3), data deterministik berkorelasi + `go:embed` (D4), 3 template classification×2+regression (D5), siap-latih tanpa pre-run training (D6), checklist 8 langkah tanpa tour lib (D7), state di `users.onboarding_state` (D8). Draft CSV lama `samlpe-data/` (100 baris) dijadikan basis skema dataset #1. |
