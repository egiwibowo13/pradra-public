# P-061 — API Generation from Contract

- Milestone: M6
- Status: DONE
- Dependencies: P-060, P-021
- Doc Ref: docs/14-model-deployment.md, docs/22-api-design.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
REST endpoint dari capability contract.

## Scope
In:
- generate prediction endpoint path + request/response schema dari capability input/output contract
- dynamic route registration per deployment
- request validation against contract
- route to prediction service

Out:
- custom transforms (post-MVP) — *lihat catatan P-088 di Status Log: derived-feature transform sudah dibangun, tapi bukan di layer contract ini*
- webhooks (post-MVP)

## Tasks
- [x] generator endpoint dari contract
- [x] dynamic route table per deployment
- [x] request validation against contract
- [x] integration dengan deployment (register on start, deregister on stop)
- [x] tests

## Acceptance Criteria
- [x] deployed capability exposes POST /v1/predict/{capability} sesuai contract
- [x] invalid input → 422
- [x] valid input routed to inference

## Notes
Route diregistrasi dinamis saat deployment start, dilepas saat stop. Validasi memakai schema dari capability contract.

Keputusan implementasi:
- Layer di module `prediction` (P-062 mengisi inference-nya). Route "generation" = registry in-memory `map[capability]Route` (thread-safe RWMutex) berisi endpoint + input/output contract. Satu route statis `POST /api/v1/predict/{capability}` di-dispatch by capability id lewat registry (bukan mutasi chi.Router saat runtime — hindari race pada server hidup); capability tak terdaftar → 404. "Dynamic registration per deployment" = gating registry, bukan add/remove route fisik.
- Integrasi deployment: interface `RouteRegistrar` (Register/Deregister) didefinisikan di module deployment, diimplement `*prediction.Service` (tak ada import cycle — deployment tak import prediction). deployment.start() daftarkan route SETELAH provision sukses, SEBELUM set running (invariant: running ⇒ route live); gagal register → provisioner.Stop + status failed. Stop()/Delete() → Deregister. endpointFor deployment diselaraskan ke `/api/v1/predict/{capability_id}` (was `/predictions/`).
- Validasi kontrak (`validate.go`): baca `input_schema.inputs[]{name,type,required?}`. Field required by default kecuali `required:false`. Cek tipe: string/text/category→string, number/float/double/decimal→float64, integer/int→float64 integral, boolean/bool→bool; tipe kosong/unknown→terima (custom transforms post-MVP). Missing/wrong → `[]FieldError` → `*ValidationError` → handler 422 dengan `details[]{field,issue}` (field `inputs.<name>`, sesuai docs/22).
- Predictor interface (P-062). Belum ada predictor → `Predict` return `ErrPredictorUnavailable` → handler 503 MODEL_UNAVAILABLE (route ada + input tervalidasi, inference belum serving). Wiring cmd/aiforge: predictionSvc.SetCapabilitySource(capSvc), deploySvc.SetRouter(predictionSvc); SetPredictor menyusul P-062.
- Endpoints: POST /predict/{capability} ({inputs}→{data:{capability_id,outputs}}), GET /predict (list live routes). openapi 2 path + 5 schema + tag + regen + lint.
- Catatan MVP: registry ephemeral (in-memory), sama seperti runtime LocalProvisioner P-060 — route di-register ulang saat deployment start, tidak persist lintas restart. Reconcile saat startup = out of scope MVP.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | prediction module: registry route table + contract validator + Predictor interface (P-062 stub) + handlers POST/GET /predict; deployment RouteRegistrar integrasi (register on running, deregister on stop/delete, endpoint /predict/{cap}); unit (predict valid→inference, missing/wrong→422 details, not-deployed→404, no-predictor→503, deregister, register-propagate) + http (200/422+details/404/503/list) + deployment (register route, register-fail→failed) green; openapi 2 endpoint + 5 schema + tag + regen + lint. |
| 2026-07-10 | DONE (catatan) | P-088 (feature transform expressions) selesai. **Tidak ada perubahan kode di P-061.** Item scope "custom transforms (post-MVP)" di atas dulu bermakna dua hal yang sekarang perlu dipisah — lihat di bawah. |

### Catatan P-088 vs "custom transforms" di sini (2026-07-10)
"custom transforms (post-MVP)" di plan ini merujuk ke **transform di layer contract** (koersi/derivasi nilai saat validasi request). Itu **masih out of scope** dan belum dibangun: `checkType()` tetap menerima tipe kosong/unknown apa adanya.

Yang P-088 bangun adalah **derived feature di layer feature set**, dihitung di runtime Python (`transforms.py`) sesudah validasi kontrak, bukan di `validate.go`. Keduanya tidak bertabrakan — justru dua sifat `validate.go` yang bikin P-088 jalan tanpa perubahan di sini:

1. `validateInputs()` **mengabaikan field yang tidak dideklarasikan** di `input_schema` (lenient), dan
2. handler meneruskan `req.Inputs` **apa adanya** ke predictor.

Jadi kolom sumber sebuah derived feature (mis. `signup_date`) sampai ke `predictor.py` walau contract tidak mendeklarasikannya. **Konsekuensi operasional:** kalau capability memakai feature set dengan derived feature, kolom sumbernya harus ikut dikirim di request. Kalau tidak, `apply_program` melihatnya sebagai null → feature jatuh ke `fill_value`/None diam-diam, bukan 422.

**→ Ditutup oleh P-089** (`plans/P-089-contract-input-transform-and-crosscheck.md`, DONE 2026-07-10), dua fase: (1) item "custom transforms" di atas selesai — tipe kontrak temporal (`date`/`datetime`/`timestamp`) + koersi kanonik RFC3339 UTC, dan tipe declared tak dikenal ditolak 422 saat capability disimpan (bukan saat request, supaya capability lama tidak mendadak 422); (2) gate keras di `deployment.start()` — kolom sumber transform yang tidak dideklarasikan di `input_schema` bikin deployment gagal start (`failed` + 422 `details[]`), bukan serving diam-diam salah.

Perubahan kode di modul ini akibat P-089: `parseInputFields`/`checkType` di `validate.go` sekarang memakai `ai_capability.InputFields` + `ai_capability.FieldType` (kontrak dimiliki capability, dan `deployment` juga membutuhkannya untuk cross-check), dan `Predict()` meneruskan nilai temporal yang sudah dikanonikalisasi ke runtime *dan* ke prediction history. Registry route, invariant `running ⇒ route live`, dan bentuk error envelope tidak berubah.