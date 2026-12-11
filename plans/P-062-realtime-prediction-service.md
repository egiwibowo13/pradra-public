# P-062 — Realtime Prediction Service

- Milestone: M6
- Status: DONE
- Dependencies: P-060, P-061
- Doc Ref: docs/15-prediction-service.md
- Started: 2026-07-08
- Finished: 2026-07-08

## Goal
Serve prediction real-time.

## Scope
In:
- python inference service
- load model artifact
- input → features transform (reuse feature set config)
- predict
- format response per contract
- auth (JWT/token) + capability access check
- rate limit basic
- latency budget

Out:
- batch (P-081)
- streaming (post-MVP)

## Tasks
- [x] python inference service
- [x] transform pipeline (input → features, reuse feature set config)
- [x] prediction handler + format response per contract
- [x] auth integration (JWT/token) + capability access check
- [x] rate limit basic
- [x] tests
- [x] k6 load test baseline

## Acceptance Criteria
- [x] POST input → prediction
- [x] response per contract
- [x] auth enforced
- [x] latency < baseline (define target)

## Notes
Latency target didefinisikan saat baseline k6. Transform memakai feature set config agar konsisten dengan training.

Keputusan implementasi:
- Python `predictor.py` + `POST /predict` di app.py. Muat artifact bundle (joblib {model, feature_columns, target_column, algorithm, problem_type} dari trainer). Transform 1 baris: `pd.DataFrame([inputs])` → `get_dummies` → `reindex(feature_columns, fill_value=0)` — layout identik training (konsisten dengan feature set config yang sudah ter-encode di artifact). Return `{prediction, probabilities?}` (probabilities utk classifier via predict_proba + classes_). numpy → native lewat `_to_native`. Cache bundle in-memory keyed by artifact_key (cap 32, clear saat penuh) → hindari refetch+deserialize (docs/26 warm cache, latency).
- Go `RemotePredictor` (implements prediction.Predictor): POST runtime `/predict` {artifact_key (dari Route.ArtifactRef), inputs, storage}, timeout 10s (latency budget). Response `{prediction, probabilities}` di-shape ke output contract: prediction → nama field output pertama (default "prediction"), probabilities → key "probabilities" (`shapeOutputs`/`primaryOutputField`). Error runtime → CodeInternal "inference failed: <detail>".
- Route.ArtifactRef ditambah; RouteRegistrar.Register(ctx, cap, endpoint, artifactRef) — deployment.start kirim model.ArtifactRef saat register. Predictor tahu artifact mana yang dimuat tanpa lookup ulang.
- Auth: seluruh /api/v1 sudah di belakang Auth middleware + RateLimit (server.go) → auth enforced + rate limit basic global. Capability access check: handler predict tolak principal kosong (401) sebelum inference. RBAC per-capability (workspace scope) ditunda (belum di scope MVP AC).
- Wiring cmd/aiforge: predictionSvc.SetPredictor(NewRemotePredictor(TrainingRuntimeURL, storage)) — MVP monolith pakai runtime python yang sama dgn training/eval. URL kosong → predict validasi lalu 503 MODEL_UNAVAILABLE (P-061).
- k6 baseline `scripts/k6/predict.js`: ramping-vus 1→25, threshold p95<300ms & error<1% (budget awal, kalibrasi ulang saat baseline hardware nyata).
- Verifikasi: Go RemotePredictor vs mock python (wire contract: artifact_key/inputs/storage in, prediction/probabilities out, shaping) + Python predictor vs model nyata (classification label+proba, regression number, missing feature terisi, cache) + deployment↔prediction integrasi. Go `go test ./...` + Python 39 test hijau (via image aiforge-runtime-test). Kontrak dua sisi cocok by schema.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-08 | DONE | Python predictor.py + /predict (load bundle, transform 1-row reindex, predict, proba, cache) + Go RemotePredictor (dispatch + shape outputs per contract) + Route.ArtifactRef via RouteRegistrar + auth/access (401 no-principal, rate limit global) + k6 baseline. Go suite + Python 39 test hijau. |