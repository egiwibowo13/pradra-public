# P-140 — LLM Model Adapter Registry

- Milestone: M11
- Status: Done (registry + interface + secret + pin; real provider path credential-gated, offline-proven)
- Dependencies: P-120, P-085
- Doc Ref: docs/future/05-generative-ai.md
- Started: 2026-07-12
- Finished: 2026-07-12

## Goal
Adapter registry netral untuk model open + closed: satu interface (generate/embed/fine-tune where supported), model identifier di-pin per capability version.

## Scope
In:
- interface adapter Go+Python: generate, embed, (opsional) fine-tune
- adapter external provider (≥2 provider closed, mis. Anthropic + satu lagi) + adapter self-hosted (≥1 model open di Inference Plane)
- kredensial provider via secret facility (`internal/pkg/secret`, pola P-085): encrypted, tidak pernah di log/audit
- pin model identifier eksak per capability version; deprecation provider di-surface
- registry CRUD per org (adapter mana yang enabled)
Out:
- capability types generatif (P-141), fine-tuning flow (P-144)

## Tasks
- [x] definisi interface + registry (tabel + modul)
- [x] 2 adapter closed + 1 adapter self-hosted
- [x] wiring secret facility, redaksi log
- [x] pin & lineage model identifier
- [x] tests (termasuk mock provider)

## Acceptance Criteria
- [x] ganti adapter di capability = config change, tanpa perubahan kode pemanggil (re-pin `PUT /organizations/{id}/capabilities/{cap}/model-pin`; pemanggil `predict` tidak berubah)
- [x] API key tidak pernah muncul di log/audit/response (sealed AES-256-GCM; write-only di HTTP; `ModelAdapter` tanpa field kunci; `providerError` tidak membawa header/request — diuji)
- [x] output selalu traceable ke model identifier eksak (pin snapshot provider+identifier saat pin; `GenerateResult.ModelIdentifier` echo model yang menjawab; "latest" ditolak di save)

## Notes
Multi-model open+closed = hard requirement (keputusan 2026-07-11). "Model terbaru" tanpa pin ditolak.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-12 | Done | Modul `modeladapter` (`internal/modules/modeladapter/`), migrasi `0028_model_adapters` (tabel `model_adapters` per-org + `capability_model_pins`, permission `manage:model_adapter` → platform_admin/org_admin). Interface runtime netral `Adapter{Provider, Generate, Embed}` + `FineTuner` opsional; 3 adapter: `anthropic`, `openai` (closed), `selfhosted` (Inference Plane). Transport `httpDoer` di-inject → test offline pakai mock provider (`make`-less, tanpa kredensial). Kunci provider di-seal via `internal/pkg/secret` (pola P-085), key baru `AIFORGE_MODEL_ADAPTER_SECRET_KEY` (terpisah dari connector agar rotasi independen). CRUD registry per-org RBAC-gated; write-only secret (blank = keep, kosong-eksplisit = clear di update). `Resolve` dekripsi kunci → build adapter (kunci hanya sampai header, tak pernah ke struct yang di-log/serialize; `providerError` truncate body ≤512, tak bawa request). Pin: upsert per `(capability, capability_version)` — `capability_version` default 0 supaya usable sebelum P-141 punya versi; snapshot provider+model_identifier saat pin = lineage anchor. Guard: closed-provider tanpa kunci ditolak saat create/update; adapter disabled tak bisa di-resolve/pin; pin lintas-org dijawab not-found; delete adapter yang masih di-pin ditolak 409 (soft-delete tak memicu FK RESTRICT). Embeddings Anthropic → error eksplisit (bukan reroute diam). Count-check embed (vektor==input) di openai+selfhosted. Belum: real call ke provider live (butuh kredensial), `CapabilityLookup` di-wire (port ada, nil-safe; P-141 yang menyambung), FE. `go build ./...`+`go vet`+`go test ./internal/modules/modeladapter/` hijau; migrasi belum di-apply ke Postgres nyata (Docker tak tersedia di WSL ini) — DDL mirror 0025/0026. |
