# P-182 — Model Explainability

- Milestone: M15
- Status: Deferred
- Dependencies: P-041, P-043, P-063
- Doc Ref: docs/future/08-other-ideas.md
- Started: -
- Finished: -

## Goal
Explanations global (saat training, di eval report) dan lokal (SHAP on-demand per prediksi) — portfolio tree-based bikin murah.

## Scope
In:
- global: importance/SHAP summary saat training → tersimpan di experiment/eval report, terlihat approver di gate
- lokal: `GET /api/v1/predictions/{id}/explanation`, dihitung runtime dari input tersimpan di history
- explanations merujuk contract input fields, bukan fitur encoded (lesson P-082)
- FE panel explanation di eval report + prediction detail
Out:
- narasi LLM (P-151, tergantung plan ini)
- counterfactuals

## Tasks
- [ ] SHAP di training runtime (train-time + on-demand path)
- [ ] mapping atribusi encoded → contract fields
- [ ] endpoint + caching hasil
- [ ] FE panels
- [ ] tests

## Acceptance Criteria
- [ ] approver lihat global importance sebelum approve promosi
- [ ] explanation lokal tersedia untuk prediksi yang ada di history
- [ ] atribusi selalu dalam vocabulary kontrak

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
