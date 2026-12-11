# P-050 — Evaluation Pipeline

- Milestone: M5
- Status: DONE
- Dependencies: P-044
- Doc Ref: docs/12-model-evaluation.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Pipeline evaluasi: held-out split, hitung metrics, hasilkan report JSON untuk candidate model.

## Scope
In:
- Tabel `evaluation_jobs`
- Split logic (train/val/test configurable)
- Classification metrics (accuracy, precision, recall, f1, auc-roc, confusion matrix)
- Regression metrics (mae, mse, rmse, r2)
- Report JSON
- Handlers `/v1/evaluations` + `/v1/evaluations/{id}/report`
- Run evaluation pada candidate
Out:
- Advanced reports (post-MVP)
- Fairness metrics (post-MVP)

## Tasks
- [x] Migration `evaluation_jobs` + report jsonb
- [x] Evaluation service (Python)
- [x] Split logic configurable (train/val/test ratio)
- [x] Classification metrics (accuracy/precision/recall/f1/auc-roc/confusion matrix)
- [x] Regression metrics (mae/mse/rmse/r2)
- [x] Report JSON schema
- [x] HTTP handlers `/v1/evaluations` + `/v1/evaluations/{id}/report`
- [x] Sample dataset end-to-end
- [x] Tests unit + integration

## Acceptance Criteria
- [x] Run evaluation pada candidate → status succeeded
- [x] Report berisi semua metrics sesuai problem_type
- [x] Confusion matrix dihasilkan untuk classification
- [x] 404 handled untuk evaluation tidak ditemukan

## Notes
Split dilakukan di Python runtime agar feature set version dimuat sekali. Report JSON disimpan persisten untuk dipakai acceptance gate (P-051) dan audit.

Keputusan implementasi:
- Python: `evaluator.py` + endpoint `POST /evaluate` di runtime yang sama dengan training (reuse `AIFORGE_TRAINING_RUNTIME_URL`, tanpa config baru). Split configurable (train/val/test + seed, wajib total 1.0); default 0.7/0.1/0.2 seed 42 = holdout trainer sehingga test split disjoint dari fitted rows. Preprocess sama dengan trainer (get_dummies + reindex ke feature_columns artifact).
- Metrics classification: accuracy, precision/recall/f1 (weighted + macro + alias pendek), roc_auc (binary proba / multiclass ovr-weighted, null bila tak bisa), confusion_matrix + labels. Regression: mae/mse/rmse/r2.
- Go: module `evaluation` — Submit membuat row queued lalu run async goroutine (Service async flag; tests drive `Run` sinkron); Run: running → RemoteEvaluator (POST /evaluate) → UpdateReport → succeeded, gagal → failed + error persisten. `LatestSucceededReport(modelID)` untuk gate P-051/P-052.
- Endpoint: POST/GET /evaluations, GET /evaluations/{id}, GET /evaluations/{id}/report (422 sebelum succeeded).
- Bug latent yang ketemu saat verifikasi end-to-end (commit terpisah): typo `_random_fores_reg` (algorithms.py gagal import), `joblib.dumps` tidak ada (trainer), SQL `f.f.id` di feature_engineering list-by-dataset, dataset integration tests tanpa Source.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | Python evaluator + /evaluate; Go module evaluation (migration 0016, repo/service/remote/http); pytest 35 green (Docker python:3.11), go test full + integration green, openapi-lint + codegen green. |