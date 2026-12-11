# P-151 — Grounded LLM Explanations (Hybrid Pattern 3)

- Milestone: M12
- Status: Deferred
- Dependencies: P-141, P-182
- Doc Ref: docs/future/09-llm-ml-hybrid.md
- Started: -
- Finished: -

## Goal
LLM naratkan prediksi ML + atribusi SHAP jadi bahasa bisnis, dengan grounding check: angka di narasi harus ada di input.

## Scope
In:
- explanation endpoint: prediksi + SHAP (P-182) + deskripsi field kontrak → narasi
- grounding post-check numerik; gagal → fallback tabel atribusi mentah
- narasi merujuk contract input fields, bukan fitur encoded internal (lesson P-082)
- extend ke narasi drift run / eval report / penolakan retraining (on-demand, berlabel generated)
Out:
- LLM menghitung/estimasi angka apapun — dilarang
- penyimpanan narasi sebagai fakta (selalu generated-on-demand + cache opsional)

## Tasks
- [ ] prompt template narasi (data-only framing)
- [ ] grounding checker (angka output ⊆ angka input)
- [ ] endpoint `GET /predictions/{id}/explanation?narrative=true`
- [ ] narasi drift/eval report
- [ ] FE tampilan narasi + fallback tabel
- [ ] tests (kasus: narasi mengarang angka → fallback)

## Acceptance Criteria
- [ ] narasi lolos grounding check atau tidak ditampilkan sama sekali
- [ ] angka SHAP di narasi identik dengan report
- [ ] tanpa P-182, endpoint menolak rapi (explanation dulu, narasi belakangan)

## Notes
Narasi fasih tapi salah lebih buruk dari tanpa narasi — fallback bukan degradasi, itu kontrak.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
