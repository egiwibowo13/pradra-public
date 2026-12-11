# P-141 — Generative Capability Types & Prompt Versioning

- Milestone: M11
- Status: Done (types + prompt versioning + generative serving path; P-142 eval gate + FE + OpenAPI open)
- Dependencies: P-140, P-021, P-089
- Doc Ref: docs/future/05-generative-ai.md
- Started: 2026-07-12
- Finished: 2026-07-12

## Goal
Tipe capability generatif (text_generation, summarization, extraction, embedding) dengan kontrak typed, prompt versioned bareng capability.

## Scope
In:
- tipe baru di whitelist `contract.go`; extraction: output contract = skema ekstraksi
- prompt template dengan placeholder typed terikat input fields; perubahan prompt = version baru
- generation config (temperature, max tokens, stop) bagian dari version
- serving via `POST /api/v1/predict/{capability}` — pemanggil tidak tahu ML atau LLM
- validasi output extraction terhadap output contract sebelum return; field gagal = null eksplisit
Out:
- RAG (P-143), evaluasi (P-142)

## Tasks
- [x] extend contract vocabulary + validasi save-time (pola P-089: tolak saat save, bukan saat request)
- [x] penyimpanan prompt versioned + diff
- [x] serving path generatif di prediction module + runtime
- [x] validasi output terstruktur + error envelope standar
- [x] prediction history untuk call generatif
- [x] tests

## Acceptance Criteria
- [~] deploy hanya version yang prompt-nya sudah dievaluasi (P-142 gate) — gate `Activate()` menolak tanpa model pin; hook evaluasi P-142 belum ada (P-142 deferred), jadi kriteria evaluasi belum ditegakkan penuh
- [x] output extraction invalid → error terstruktur, tidak pernah field tebakan (unparseable → 500 terstruktur; field hilang/salah-tipe → null eksplisit; diuji)
- [x] konsumen REST tidak bisa bedakan capability klasik vs generatif dari bentuk API (`DispatchPredictor` route by type di dalam `prediction.Predict`; envelope + endpoint sama persis)

## Notes
Prompt edit tidak pernah sampai production tanpa evaluasi — versioning yang menegakkan, bukan disiplin manual.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | Done | Modul `generative` (`internal/modules/generative/`), migrasi `0029_generative_capabilities`: lebarkan `ai_capabilities_type_check` (+`text_generation`/`summarization`/`extraction`/`embedding`), tabel `capability_prompts` (versi immutable per capability, 1 aktif via partial-unique). `ai_capability.Type` dapat 4 tipe generatif + `IsGenerative/IsExtraction/IsEmbedding` (di-Valid()-kan = save-time accept, pola P-089). Prompt: template `{{field}}` (placeholder = data hole, validasi save-time semua placeholder ∈ input field terdeklarasi; user input hanya masuk hole, tak pernah restrukturisasi template = injection separation), `system_prompt`, `generation_config` (temp/max_tokens/stop) bagian dari versi — ubah apa pun = versi baru. Diff LCS line-level antar versi. Serving: `DispatchPredictor` (baru) di `prediction` route by `Route.Type` — generatif → `generative.Predictor`, klasik → `RemotePredictor`; endpoint+envelope identik (`POST /predict/{capability}`). Predictor resolve pin (P-140 `ResolveForCapability` — pakai **model_identifier ter-pin**, bukan current adapter, supaya edit adapter tak diam-diam pindah model), render template, dispatch: text_generation/summarization → Generate→text di primary output field; extraction → Generate→parse JSON (toleran fence/prosa via `extractJSONObject`)→validasi tiap field vs output contract, hilang/salah-tipe = null eksplisit, non-JSON = 500 terstruktur (tak pernah field tebakan); embedding → Embed→vektor. Activate menolak tanpa model pin (prompt tanpa model tak bisa deploy) + register route; token usage + model eksak di-log (lineage P-140). History generatif lewat jalur `recordHistory` yang sama (inputs/outputs/latency/status). Belum: P-142 eval gate (deferred) — `Activate` sudah punya titik-sambung; runtime Python generatif untuk self-hosted `/generate`+`/embed` (closed provider Anthropic/OpenAI jalan tanpa Python); token accounting penuh + budget/cost di history (docs future/05 "cost control", follow-up); OpenAPI/FE types + UI. `go build ./...`+`go vet`+`go test ./internal/...` hijau (test offline: render/injection/extraction/diff/predictor/dispatch/service-gate); migrasi belum di-apply ke Postgres nyata (Docker tak tersedia). |
