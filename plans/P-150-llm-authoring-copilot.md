# P-150 — LLM Authoring Copilot (Hybrid Pattern 5)

- Milestone: M12
- Status: Deferred
- Dependencies: P-140, P-141, P-021, P-051, P-088
- Doc Ref: docs/future/09-llm-ml-hybrid.md
- Started: -
- Finished: -

## Goal
LLM bantu user konfigurasi platform — draft kontrak, acceptance criteria, transform expression, ringkasan — semua output = draft yang lolos validator existing. Slice hybrid pertama: zero risiko serving-path.

## Scope
In:
- draft kontrak capability dari deskripsi bahasa natural → divalidasi `ValidateInputTypes()` sebelum save
- saran acceptance criteria (format `{"rules":[…]}` existing) dari tipe capability + histori eval
- saran transform expression — harus parse di grammar whitelist `expr.go` (grammar = guardrail, tanpa fungsi baru)
- ringkasan leaderboard/drift-history, read-only, berlabel generated
Out:
- auto-apply tanpa review manusia — semua draft, user approve
- perubahan apapun di validator/grammar

## Tasks
- [ ] endpoint assist per use case (prompt template + adapter P-140)
- [ ] validasi draft dengan parser/gate existing sebelum ditampilkan
- [ ] FE: tombol assist di form kontrak/criteria/transform, label generated jelas
- [ ] token accounting via P-145
- [ ] tests (termasuk: draft invalid tidak pernah bisa tersimpan)

## Acceptance Criteria
- [ ] draft invalid ditolak oleh validator yang sama dengan input manusia
- [ ] tidak ada satu pun path save yang melewati review user
- [ ] semua konten generated berlabel jelas di UI

## Notes
LLM mengusulkan, gate lama memutuskan. Latihan machinery Stage 3 (adapter/prompt/cost) tanpa risiko baru.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
