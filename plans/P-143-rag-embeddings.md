# P-143 — Embeddings Store & RAG

- Milestone: M11
- Status: Done
- Dependencies: P-140, P-141
- Doc Ref: docs/future/05-generative-ai.md
- Started: 2026-07-13
- Finished: 2026-07-13

## Goal
Knowledge source workspace-scoped: ingest (chunk → embed → store) ke pgvector, retrieval jadi bagian capability version.

## Scope
In:
- ekstensi pgvector di Postgres existing (tambah ke migrasi + conformance P-123)
- knowledge sources: upload/connector, chunking, embedding via adapter (P-140), versioned
- retrieval config per capability version: top-k, filter, scoping source
- lineage jawaban: chunk mana yang di-retrieve, tercatat di prediction history
- PII scan opsional saat ingest; flagged butuh acknowledgment
Out:
- vector DB terpisah (baru kalau skala menuntut)
- retrieval lintas workspace — dilarang struktural

## Tasks
- [x] migrasi pgvector + tabel knowledge_sources/chunks
- [x] pipeline ingest (async, 202) + embedding batch
- [x] retrieval di serving path generatif
- [x] lineage chunk di history
- [x] PII scan hook
- [x] tests

## Acceptance Criteria
- [x] jawaban RAG traceable ke chunk + source version
- [x] query workspace A tidak pernah kena source workspace B
- [x] update source = version baru; capability pin version source

## Notes
Boring where it matters: pgvector dulu, bukan service stateful baru.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-13 | Done | Modul `knowledge` (migrasi `0033`: ekstensi `vector` + `knowledge_sources`/`knowledge_chunks`/`capability_retrieval_configs` + kolom `retrieved_chunks` di `prediction_history`). Sumber knowledge **workspace-scoped + versioned**: re-ingest menulis generasi chunk baru di bawah versi baru, capability nge-pin `(source, version)` persis — update sumber tak menggeser capability yang sudah deploy. Pipeline ingest **async (202)**: `Ingest` set status `ingesting` lalu spawn goroutine (timeout 30m, pola connector), caller poll `GetSource` sampai terminal (`ready`/`flagged`/`failed`); `runIngest` sinkron & unit-testable = chunk (char-window + overlap, deterministik, potong di whitespace) → PII scan → embed batch (64/panggilan lewat adapter P-140 dgn **embedding model yang di-pin per sumber**) → store. `ReplaceVersion` menulis chunk + finalize baris sumber atomik. **Retrieval di serving path**: `knowledge.Service.Retrieve` implement `generative.Retriever` — resolve binding aktif, embed query dgn **model embedding sumber** (bukan model generasi — vektor harus sebanding), KNN cosine (`<=>`, skor `1-distance`) di-scope ke `(source_id, source_version, workspace_id)`, filter `min_score`, kembalikan blok konteks (dibingkai sbg DATA "NOT instructions" — pemisahan prompt-injection) + refs lineage. Predictor generatif prepend konteks ke prompt (setelah render, sebelum content filter, jadi konteks ter-filter di sisi input juga), skip utk tipe `embedding`. **Lineage chunk** ikut `PredictResponse.RetrievedChunks` → direkam service ke `prediction_history.retrieved_chunks` (kosong utk non-RAG). **Batas tenant struktural**: `Bind` menolak kalau workspace capability (via `ai_capability.WorkspaceOf` baru) ≠ workspace sumber, dan karena `source_id` memetakan ke tepat satu workspace, query tak pernah bisa menyentuh chunk workspace lain — akseptansi #2 dijaga struktural + di bind-time. **PII hook**: scan regex deterministik (email/ssn/credit_card/phone, hanya count, teks match tak disimpan) saat ingest bila diaktifkan; temuan → status `flagged`; sumber flagged **tak bisa di-retrieve** sampai di-`acknowledge`. `Search` re-check status sumber sengaja TIDAK dilakukan di serve (pin ke versi lama tetap valid walau versi terbaru kelak di-flag). Infra: image dev Postgres diganti ke `pgvector/pgvector:pg16`, `vector` ditambah di `postgres-init.sql` + migrasi. Tervalidasi: `go build ./...` + suite hijau; migrasi 0033 up/down jalan di pgvector nyata (ephemeral pg), query KNN cosine mengembalikan tetangga terdekat dulu dgn skor `1-<=>`. Ditunda (konsisten P-141/142/145): OpenAPI/FE; sumber via connector/file (inline text = pipeline inti sudah jalan); metering token query-embedding ke budget; ANN index (exact KNN dulu, plan out-of-scope). Belum dijalankan lawan provider embedding nyata (fake adapter offline di test) atau di browser. `-race` lokal tak jalan (no gcc); CI cakup. |
| 2026-07-13 | Done | **OpenAPI + FE.** `openapi/aiforge.yaml`: tag `Knowledge` + 6 path (`/knowledge-sources` list/create/get/delete/ingest/acknowledge, `/capabilities/{id}/retrieval` get/bind/unbind) + skema (`KnowledgeSource`/`KnowledgeSourceRequest`/`KnowledgeIngestRequest`/`RetrievalConfig`/`RetrievalBindRequest`/`PIIFinding` + envelope/list), `make openapi-lint` bersih (sekalian fix bug lama `nullable: true` di `EvalConfigUpsert` → idiom OpenAPI 3.1 `type: [string,"null"]`), tipe di-regen `pnpm api:gen`. FE: `web/src/features/knowledge/knowledge.ts` (tipe + API call + helper poll) + halaman `/knowledge` (`KnowledgeSourcesPage`: list, create dialog dgn picker adapter embedding + param chunking + toggle PII, dialog ingest → 202 → poll ke terminal, acknowledge PII, delete) di grup nav Generative AI, + **tab Retrieval** di detail kapabilitas generatif (`RetrievalTab`: bind source+versi ter-pin, top-k, min_score, unbind; disembunyikan utk tipe `embedding`). `StatusBadge` ditambah `ready`/`ingesting`/`flagged`. Verifikasi: web `tsc --noEmit` + `eslint` (0 error) + `vite build` + 257 test vitest hijau. Belum di-drive di browser lawan backend hidup. |
