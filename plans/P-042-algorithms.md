# P-042 — Algorithms

- Milestone: M4
- Status: DONE
- Dependencies: P-041
- Doc Ref: docs/10-training-engine.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Algoritma baseline: logistic/linear regression, random forest, gradient boosting (XGBoost/LightGBM) dengan hyperparameter schema dan validasi.

## Scope
In:
- Algorithm registry di Python runtime
- Hyperparameter schema per algorithm
- Default configs per algorithm
- Mapping `problem_type` → supported algorithms
- Parameter validation
- Logistic/linear regression (sklearn)
- Random forest (sklearn)
- Gradient boosting (XGBoost/LightGBM)
Out:
- AutoML (post-MVP)
- Deep learning (post-MVP)

## Tasks
- [x] Algorithm registry + mapping problem_type → algos
- [x] Logistic regression (sklearn) + param schema
- [x] Linear regression (sklearn) + param schema
- [x] Random forest (sklearn) + param schema
- [x] Gradient boosting XGBoost + param schema
- [x] Gradient boosting LightGBM + param schema
- [x] Default configs per algorithm
- [x] Parameter validation
- [x] Tests per algorithm
- [x] Docs algoritma + param schema

## Acceptance Criteria
- [x] Train tiap algorithm pada sample dataset → metrics dihasilkan
- [x] Invalid params ditolak dengan pesan jelas sebelum training
- [x] Mapping problem_type mengembalikan daftar algos yang valid

## Notes
XGBoost dan LightGBM dipasang keduanya untuk fleksibilitas; default ke LightGBM untuk kecepatan training pada dataset menengah. Param schema memakai JSON Schema agar dapat divalidasi di sisi Go maupun Python.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |