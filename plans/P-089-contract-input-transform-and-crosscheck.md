# P-089 — Contract Input Transform & Feature Transform Cross-Check

- Milestone: M8
- Status: Done
- Dependencies: P-061, P-062, P-088
- Doc Ref: docs/22-api-design.md, docs/14-model-deployment.md, docs/09-feature-engineering.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Dua lubang yang bersebelahan tapi beda layer, digabung karena fase 2 tidak punya gigi tanpa fase 1.

**Fase 1 (contract):** tutup item scope "custom transforms (post-MVP)" milik P-061. `checkType()` sekarang menerima tipe field yang tidak dikenal apa adanya, jadi kontrak `{"name":"signup_date","type":"date"}` tidak memvalidasi apa pun — string sampah lolos validasi kontrak dan baru meledak sebagai 400 dari runtime Python. Tambah tipe kontrak temporal + koersi kanonik, dan tolak tipe *declared* yang tidak dikenal saat capability disimpan (bukan saat request masuk).

**Fase 2 (cross-check):** capability yang memakai feature set ber-derived-feature (P-088) bisa di-deploy walau `input_schema`-nya tidak pernah mendeklarasikan kolom sumber transform. Requestnya lolos (`validateInputs()` mengabaikan field tak terdeklarasi), lalu `apply_program` melihat kolom sumbernya null → derived feature jatuh ke `fill_value`/None **diam-diam**. Model melayani dengan feature yang selalu konstan dan tidak ada yang tahu. Blokir di `deployment.start()`.

## Scope
In:
- **Fase 1:**
  - tipe kontrak temporal: `date`, `datetime`, `timestamp` → nilai harus string yang parse ke layout yang sama dengan `feature_engineering.ParseTimeValue` / `transforms.parse_time`
  - koersi kanonik ke RFC3339 UTC sebelum diteruskan ke runtime, supaya `parse_time` deterministik dan tidak bergantung layout yang dikirim klien
  - tipe *declared* di luar whitelist → 422 saat **simpan/patch capability** (`ai_capability` service), bukan saat request
  - tipe kosong (`""`) tetap diterima apa adanya (lenient) — ini yang bikin capability lama tidak pecah
- **Fase 2:**
  - `feature_engineering`: `DecodeProgram(map[string]any) (*TransformProgram, error)` + `(*TransformProgram).Columns()` (hari ini `Columns()` cuma ada di `Node`)
  - `deployment`: interface `FeatureSetVersionSource` (resolve `model.FeatureSetVersionID` → `transform_program`), adapter di `cmd/aiforge` mengikuti pola `feVersionResolver`
  - gate di `deployment.start()`: kolom sumber transform yang tidak dideklarasikan di `input_schema` → `provisioner.Stop` + status `failed` + 422 `details[]{field,issue}`
  - aturan required: kolom sumber wajib `required: true`, kecuali feature turunannya `nullable: true` (maka `required:false` boleh)
Out:
- transform/derivasi nilai di layer kontrak (mis. contract bikin field baru) — itu pekerjaan feature set, sudah dijawab P-088
- tipe kontrak non-temporal baru (`enum`, `array`, `object`) — plan terpisah kalau memang dibutuhkan
- menurunkan `input_schema` otomatis dari feature set (generate kontrak dari feature set) — menarik, tapi mengubah siapa yang memiliki kontrak; jangan diselundupkan ke sini
- reconcile deployment yang **sudah** running sebelum gate ini ada (registry ephemeral per P-061; gate berlaku saat start berikutnya)

## Tasks
- [x] Fase 1: whitelist tipe kontrak + validasi tipe saat simpan/patch capability (422 `details[]`)
- [x] Fase 1: `checkType` temporal + koersi kanonik RFC3339 UTC di `prediction/validate.go`
- [x] Fase 1: layout temporal dibagi satu sumber dengan `feature_engineering` (jangan duplikat daftar layout ketiga kalinya)
- [x] Fase 2: `DecodeProgram` + `(*TransformProgram).Columns()` di `feature_engineering`
- [x] Fase 2: `FeatureSetVersionSource` di `deployment` + adapter `cmd/aiforge`
- [x] Fase 2: gate di `deployment.start()` sebelum `provisioner.Start` (gagal cepat, jangan sempat provision)
- [x] tests: kontrak (tipe tak dikenal ditolak saat simpan, temporal valid/invalid, koersi kanonik, tipe kosong tetap lolos)
- [x] tests: gate (kolom sumber hilang → deployment failed + details; nullable → required:false boleh; feature set tanpa transform → tidak terpengaruh)
- [x] tests: regresi — capability lama (tipe kosong, tanpa derived feature) deploy & predict persis seperti sebelumnya

## Acceptance Criteria
- [x] capability dengan `type: "date"` menolak `"hello"` dengan 422 di layer kontrak, bukan 400 dari runtime Python
- [x] capability dengan tipe declared tak dikenal (`type: "vector"`) ditolak 422 **saat disimpan**
- [x] deployment capability yang feature set-nya punya `days_since(reference_time, signup_date)` tapi `input_schema` tidak mendeklarasikan `signup_date` → gagal start, status `failed`, `details[]` menyebut kolom yang hilang
- [x] derived feature `nullable: true` boleh punya kolom sumber `required: false`
- [x] capability tanpa derived feature dan tanpa tipe declared: deploy + predict tidak berubah perilakunya (regresi hijau)

## Notes
**Kenapa satu plan, dua fase.** Fase 2 tanpa fase 1 setengah gigi: gate cuma memastikan `signup_date` *dideklarasikan*, tapi kalau tipenya boleh kosong maka `checkType` menerima apa saja dan string sampah tetap sampai ke `parse_time` di runtime. Error surface-nya salah (400 INTERNAL dari Python, bukan 422 VALIDATION_FAILED dari kontrak). Kerjakan fase 1 dulu.

**Kenapa gate-nya keras di deploy, bukan warning.** Konsisten dengan invariant P-061 (`running ⇒ route live`): kalau deployment boleh running dengan kontrak yang tidak mungkin memenuhi feature set-nya, endpoint-nya hidup tapi melayani feature konstan. Itu bug yang tidak kelihatan di log, tidak kelihatan di metrik latency/error, dan baru ketahuan lewat drift detection (P-082) berbulan-bulan kemudian — kalau beruntung. Gagal saat start, sebelum `provisioner.Start`, supaya tidak ada runtime yang terlanjur naik.

**Kenapa tipe declared tak dikenal ditolak saat simpan, bukan saat request.** Menolak saat request berarti capability yang hari ini deployed dengan `type: "date"` mendadak 422 di semua request begitu rilis ini naik. Menolak saat simpan menahan konfigurasi buruk di pintu masuk dan membiarkan yang lama jalan sampai di-patch. Tipe kosong tetap lenient selamanya — itu default untuk capability yang dibuat sebelum ada tipe.

**Koersi kanonik, bukan koersi bebas.** Koersi hanya boleh: parse string temporal → validasi → tulis ulang sebagai RFC3339 UTC. Tidak ada aritmatika, tidak ada template, tidak ada ekspresi. Alasannya sama dengan P-088: input ini sampai ke live prediction path. Kalau butuh menurunkan nilai baru, itu derived feature, bukan contract transform.

**Satu sumber layout datetime.** Sekarang daftar layout hidup di dua tempat (`expr.go` dan `transforms.py`) dan sudah punya catatan "ubah satu, ubah dua". Fase 1 akan bikin tempat ketiga. Ekspor dari `feature_engineering` dan pakai ulang di `prediction`; Python tetap mirror manual (batas proses).

**Non-duplication check.** `P-061` (out: custom transforms — plan inilah yang menutupnya), `P-062` (transform inference = reindex/get_dummies, bukan validasi kontrak), `P-088` (derived feature di feature set; gate fase 2 mengonsumsi `transform_program` miliknya, tidak menduplikasi evaluator), `P-060` (deployment lifecycle; plan ini menambah satu precondition di `start()`, tidak mengubah state machine). Tidak ada plan existing yang memvalidasi tipe kontrak atau menyilangkan kontrak dengan feature set.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | Implemented, dua fase. Catatan di bawah. |

### Yang dibangun
- **`internal/pkg/temporal`** (baru): satu sumber daftar layout datetime + `Parse` (selalu UTC) + `Canonical` (RFC3339 UTC). `feature_engineering.ParseTimeValue` sekarang mendelegasi ke sini.
- **Fase 1 — kontrak.** `ai_capability/contract.go` (baru) memiliki kosakata kontrak: `FieldType` (whitelist 14 tipe + `""`), `ContractField`, `InputFields()`, `ValidateInputTypes()`. `Service.Create/Update` menolak tipe declared di luar whitelist dengan 422 + `details[]{field,issue}`. `prediction/validate.go` sekarang memakai `ai_capability.InputFields` dan menambah tipe temporal (`date`/`datetime`/`timestamp`): nilai divalidasi lalu **dikanonikalisasi ke RFC3339 UTC** sebelum diteruskan.
- **Fase 2 — cross-check.** `feature_engineering`: `DecodeProgram()`, `(*TransformProgram).Columns()`, `ColumnRequirements()`. `deployment/crosscheck.go` (baru): interface `FeatureSetVersionSource` + `crossCheckContract()` dipanggil di `start()` **sebelum** `provisioner.Start`. Adapter `deployFeatureSetResolver` di `cmd/aiforge`.

### Penyimpangan dari plan (disengaja)
- **Layout datetime tidak diekspor dari `feature_engineering`** seperti tulisan plan, tapi dipindah ke `internal/pkg/temporal`. Alasan: `prediction` → `feature_engineering` menembus batas modul (§6.2 — tiap modul memetakan ke calon service terpisah, dan prediction plane tidak boleh bergantung pada feature-engineering plane). `internal/pkg` memang tempat kode lintas-modul. Python tetap mirror manual (batas proses), komentarnya sekarang menunjuk ke pkg baru.
- **Parsing field kontrak pindah ke `ai_capability`, bukan diduplikasi di `deployment`.** Kontrak itu milik capability; `prediction` dan `deployment` dua-duanya sudah mengimpor modul itu, jadi `parseInputFields` yang tadinya unexported di `prediction` naik jadi `ai_capability.InputFields`. Tidak ada duplikasi, tidak ada import cycle.
- **Tidak ada `provisioner.Stop` saat gate gagal.** Plan menulis "`provisioner.Stop` + status `failed`", tapi juga "gagal sebelum `provisioner.Start`" — dua hal itu bertentangan. Yang benar yang kedua: gate jalan sebelum provisioning, jadi tidak ada runtime untuk di-stop. Deployment ditandai `failed` lalu error 422 dikembalikan.
- **Whitelist tipe hanya berlaku untuk `input_schema`, bukan `output_schema`.** Output tidak pernah divalidasi saat request, jadi menolak `type: "probability"` di output cuma bikin repot tanpa menutup lubang apa pun.

### Keputusan yang perlu diingat
- **`ColumnRequirements()` — pembaca paling ketat menang.** Kalau satu kolom sumber dibaca dua derived feature, satu `nullable` satu tidak, kolom itu tetap wajib `required`. Kalau dilonggarkan, request yang menghilangkan kolom itu diam-diam mengisi feature yang non-nullable dengan `fill_value` — persis lubang yang plan ini tutup.
- **Tipe declared tak dikenal ditolak saat simpan, diterima saat request.** Menolak saat request akan membuat capability yang sudah deployed dengan `type: "date"` (diterima diam-diam sebelum rilis ini) mendadak 422 di semua request. `checkType` punya `default:` yang menerima, dengan komentar kenapa.
- **Koersi mengubah apa yang tercatat di prediction history.** Nilai kanonik-lah yang masuk ke runtime *dan* ke history, jadi yang tersimpan persis yang dilihat model. Ini disengaja (`TestPredict_ForwardsCanonicalTemporalToRuntime`).
- **Gate juga berlaku saat restart**, bukan cuma create — `start()` dipakai keduanya. Kontrak yang diregresikan saat deployment stopped akan menolak `Start()` (`TestCrossCheck_AppliesOnRestart`).

### Verifikasi
- `go build ./...`, `go vet ./...`, `gofmt` bersih; seluruh `go test ./...` hijau dengan `AIFORGE_DB_DSN` diset (integration test tidak di-skip).
- Test baru: `internal/pkg/temporal` (layout, normalisasi zona, kanonikalisasi idempoten, tolak format ambigu `01/03/2024` & epoch), `ai_capability/contract_test.go` (whitelist, `required` default, HTTP 422 + `details[]` sampai ke wire), `prediction/validate_test.go` (koersi semua layout → satu bentuk, caller map tak dimutasi, temporal invalid → 422, tipe tak dikenal tetap lolos saat request, field tak terdeklarasi lewat apa adanya), `deployment/crosscheck_test.go` (kolom hilang → `failed` + details + provisioner tidak pernah start, nullable → optional boleh, pembaca ketat menang, program kosong dilewati, berlaku saat restart), `feature_engineering/transform_test.go` (`DecodeProgram` round-trip, `Columns`, `ColumnRequirements`).
- `make openapi-lint` valid (deskripsi `input_schema` sekarang menyebut whitelist tipe + aturan derived feature); `make openapi-codegen` + `pnpm api:gen` regen.
- Python 61 pytest hijau di container `python:3.12-slim` (tidak ada perubahan perilaku; `transforms.py` cuma docstring yang menunjuk ke `internal/pkg/temporal`).
- Web: `tsc --noEmit` bersih, 71 vitest hijau.
- `go test -race` tetap tidak jalan lokal (gcc tidak terpasang) — CI yang cover.

### Yang tidak berubah (sesuai Out)
Deployment yang **sudah** running sebelum gate ini tidak direconcile — registry P-061 ephemeral, gate berlaku saat start berikutnya. `input_schema` tidak diturunkan otomatis dari feature set. Tipe non-temporal baru (`enum`/`array`/`object`) tidak ditambah.
