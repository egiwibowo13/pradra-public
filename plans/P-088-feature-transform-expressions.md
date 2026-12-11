# P-088 — Feature Transform Expressions (Derived Features)

- Milestone: M8
- Status: Done
- Dependencies: P-033, P-034, P-062
- Doc Ref: docs/09-feature-engineering.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Feature Set bisa definisikan kolom turunan (derived feature) lewat expression kecil di-whitelist (mis. `customer_age_days = days_since(reference_time, signup_date)`), dihitung identik saat materialize (training) dan saat serving (prediction) — hindari training-serving skew.

## Scope
In:
- field `transform` opsional per entry `feature_sets.features` (entry lama tanpa `transform` tetap jalan, tanpa migrasi)
- expression grammar whitelist-only (bukan Turing-complete, tanpa `eval`): aritmatika dua kolom numerik (`+ - * /`) + fungsi date-diff (`days_since/months_since/years_since`)
- evaluator dipakai materialize job (P-034, sebelum encoding) dan predictor.py (P-062, sebelum `get_dummies`) — definisi sama persis dari config feature set
- `reference_time`: beku ke `dataset_version.created_at` saat materialize, waktu request asli saat serving — disimpan di feature set version config
- preview endpoint (P-033) tampilkan kolom transform terhitung di sample rows
- validasi: source_column tak ada di schema atau fungsi/operator di luar whitelist → 422 `details[]{field,issue}`
Out:
- conditional/boolean expression (mis. `is_business_hours`) — grammar lebih kaya, plan terpisah
- visual expression builder di UI — P-104 cukup text field `transform` polos
- custom function / scripting user-defined — risiko keamanan, tidak pernah masuk scope
- online/streaming feature computation — tetap out per catatan P-034

## Tasks
- [x] desain grammar (aritmatika + date-diff) + parser/AST di `internal/modules/feature_engineering`
- [x] extend validasi schema `feature_sets` terima `transform`, entry lama tetap valid
- [x] evaluator (Go), reusable materialize job + serialized transform program utk predictor Python
- [x] simpan `reference_time` resolved (snapshot materialize-time) di `feature_set_versions`
- [x] update materialize job (P-034): hitung transform column sebelum encoding
- [x] update predictor.py (P-062): apply transform sama sebelum `get_dummies`, pakai request time sebagai `reference_time`
- [x] extend preview endpoint tampilkan transform output
- [x] field `transform` di feature set editor P-104 (`FeatureSetDetailPage`)
- [x] tests: parser (valid/invalid/whitelist-reject), evaluator (aritmatika+date-diff), reference_time materialize vs serving
- [x] integration test: transform → materialize → train → predict fresh input → no training-serving skew

## Acceptance Criteria
- [x] feature set dengan `days_since(reference_time, signup_date)` materialize benar
- [x] deployment yang sama via `/api/v1/predict/{capability}` hitung derived feature konsisten (request time, bukan snapshot training)
- [x] feature set lama tanpa `transform` tetap jalan tanpa breaking migration
- [x] expression invalid/di luar whitelist ditolak 422 saat save, bukan silent-ignored atau dieksekusi
- [x] preview endpoint tampilkan nilai kolom transform di sample rows sebelum commit versi

## Notes
Security: evaluator wajib whitelist-only — tidak pernah eval/shell-out/reflect ke fungsi arbitrary, karena expression ini input user yang sampai ke batch job DAN live prediction path. Reproducibility: `reference_time` beku-saat-materialize vs live-saat-serving adalah risiko korektnes utama — salah di sini bikin model diam-diam belajar semantik feature beda dari yang dia serve.

Non-duplication check: grep semua `P-*.md` utk `09-feature-engineering`/`transform`/`derived feature`/`expression` — cuma P-033/P-034 (definisi/versioning, encoding-scaling only), P-061 (eksplisit defer "custom transforms (post-MVP)" saat bangun input contract coercion), P-062 (inference transform tapi reindex/get_dummies, bukan derived-feature), P-104 ("preview transform" FE = preview encoding). Tidak ada plan existing yang implementasi derived-feature expression — plan ini extend P-033/P-034/P-062, bukan overlap.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | Implemented. Lihat catatan di bawah. |

### Yang dibangun
- **Grammar + parser** (`internal/modules/feature_engineering/expr.go`): lexer + recursive-descent parser, 5 node kind (`number`, `column`, `reference_time`, `binary`, `call`). Unary minus di-desugar jadi `0 - x` supaya AST tetap 5 kind. Argumen date-diff sengaja dibatasi ke *column* atau `reference_time` saja — aritmatika atas instant tidak masuk grammar, jadi tidak ada jalan bikin `days_since(reference_time, a + b)`.
- **Evaluator Go** (`expr.go`) + **program terkompilasi** (`transform.go`): AST JSON-serializable, disimpan di `feature_set_versions.transform_program`, dipakai materialize dan dikirim ke runtime Python.
- **Evaluator Python** (`services/training-runtime/aiforge_runtime/transforms.py`): mirror 1:1 dari evaluator Go (konstanta + urutan layout datetime sama persis). Interpreter tertutup — tidak ada `eval`, import, atau resolusi nama di luar whitelist.
- **Jalur program**: materialize → `feature_set_versions.transform_program` → `feVersionResolver` → `POST /train {transforms}` → di-embed di joblib bundle → `predictor.predict()` apply sebelum `get_dummies`. Model artifact jadi *self-contained*: definisi derived feature ikut model, bukan di-lookup ulang saat serving.
- **Migration `0021_feature_set_transforms`**: `ALTER TABLE feature_set_versions ADD transform_program jsonb NOT NULL DEFAULT '{}'`, `reference_time timestamptz`. `feature_sets.features` tidak disentuh — entry lama tanpa key `transform` tetap valid, jadi tidak ada backfill.
- **`details[]` di error envelope**: `domerr.Detail` + `NewWithDetails()` baru, di-propagate `WriteDomainError`. Sebelumnya `WriteDomainError` membuang detail; sekarang 422 validasi feature set mengembalikan `details[]{field,issue}` per-field (`features[1].transform: unknown function "exec"`) sesuai docs/22. FE (`errorDetails()`) menampilkannya di toast.

### Keputusan yang perlu diingat
- **`months_since`/`years_since` pakai panjang rata-rata Gregorian** (30.436875 / 365.2425 hari), bukan diff kalender. Alasan: hasilnya jadi fungsi murni dari dua instant, jadi Go dan Python menghasilkan float64 identik tanpa harus menyamakan edge case akhir-bulan di dua bahasa. Kalau nanti butuh semantik kalender, itu fungsi baru (`calendar_months_since`), jangan ubah yang ini — mengubahnya diam-diam menggeser makna semua model yang sudah terlatih.
- **`reference_time` beku saat materialize, live saat serving.** Ini titik korektnes utama plan ini dan sudah dikunci tes di dua sisi (`TestReferenceTimeMaterializeVersusServing`, `test_apply_program_ignores_the_frozen_reference_time`). Field `reference_time` di program yang dikirim ke runtime **sengaja diabaikan** predictor — nilainya cuma untuk audit/reproduksi.
- **Null policy sama di kedua sisi**: source column kosong → `fill_value`, atau sel kosong/None kalau `nullable`. Tapi expression yang *rusak* (bagi nol, kolom non-numerik, datetime tak terparse) **gagal keras**, tidak diserap jadi fill value — kalau tidak, satu kolom penuh fill value akan jadi sinyal yang dipelajari model tanpa ada yang sadar.
- **Derived feature wajib `role: numerical`** dan tidak boleh sekaligus punya `column`. Grammar cuma menghasilkan angka; membolehkan role lain berarti encoding hilir salah label.
- **Validasi kolom transform butuh schema dataset version**, jadi `Update()` sekarang mengambil dataset version (lewat feature set) — sebelumnya tidak. Transform yang membaca `target_column` ditolak sebagai leakage.

### Verifikasi
- `make migrate-up` → `21/u feature_set_transforms` sukses di Postgres 16 lokal.
- Go: seluruh `go test ./...` hijau dengan `AIFORGE_DB_DSN` diset (integration test tidak di-skip). Dua tes DB baru — `TestFSVersionRepoTransformProgramRoundTrip` (program + `reference_time` bolak-balik lewat jsonb/timestamptz) dan `TestFSVersionRepoEmptyTransformProgram` (versi lama tanpa transform terbaca sebagai program kosong, bukan scan error).
- Python: `pytest` di container `python:3.12-slim` → **61 passed**, termasuk `test_predictor.py::test_predict_computes_derived_features_from_raw_inputs` (train di kolom derived, predict dari kolom sumber mentah — guard training-serving skew) dan `test_predict_derived_feature_ages_with_the_request`.
- `make openapi-lint` (redocly) → valid.

### Interaksi dengan P-061 (dicek, tidak butuh perubahan kode di P-061)
`validate.go` mengabaikan field yang tidak dideklarasikan di `input_schema` dan handler meneruskan `inputs` apa adanya, jadi kolom sumber derived feature sampai ke `predictor.py` tanpa perubahan di layer contract.

**Lubang yang tersisa:** kolom sumber yang tidak dikirim jatuh ke `fill_value`/None diam-diam, bukan 422 — model melayani feature konstan tanpa sinyal di log maupun metrik. Ini **bukan** hal yang bisa ditutup di P-088 (layer feature set tidak tahu apa-apa soal kontrak capability), jadi dipisah jadi **P-089** — sudah **DONE** (2026-07-10): `deployment.start()` sekarang menolak deployment yang `input_schema` capability-nya tidak mendeklarasikan setiap kolom sumber yang dibaca `transform_program`, dan kolom yang memberi makan derived feature non-nullable wajib `required`. P-089 juga menambah `DecodeProgram()`, `(*TransformProgram).Columns()`, dan `ColumnRequirements()` di modul ini, serta memindahkan daftar layout datetime ke `internal/pkg/temporal` (`ParseTimeValue` mendelegasi ke sana).
