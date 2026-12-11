# AIForge Training Runtime (P-041)

A stateless Python HTTP service that executes training jobs dispatched by the
Go control plane's training worker (P-040). It loads the materialized feature
CSV from object storage, trains a model, persists the artifact back to storage,
and reports metrics.

## Contract

`POST /train` — invoked by the Go worker for each job.

Request:
```json
{
  "job_id": "<uuid>",
  "workspace_id": "<uuid>",
  "algorithm": "logistic_regression",
  "problem_type": "classification",
  "target_column": "target",
  "hyperparams": {"C": 1.0},
  "source_key": "feature-sets/<fs>/v1/features.csv",
  "artifact_key": "models/<workspace_id>/<job_id>/artifact.bin",
  "storage": {
    "endpoint": "http://localhost:9000",
    "access_key": "aiforge",
    "secret_key": "aiforge123",
    "bucket": "aiforge",
    "region": "us-east-1"
  }
}
```

Response (200):
```json
{"job_id": "<uuid>", "metrics": {"accuracy": 0.9}, "artifact_key": "models/.../artifact.bin"}
```

On failure the runtime returns `400` with an `error.detail` string; the Go
worker records it on the job and marks the job `failed`.

`GET /healthz` — liveness. `GET /algorithms[?problem_type=...]` — list.

## Run locally

```bash
cd services/training-runtime
python -m venv .venv && source .venv/bin/activate
pip install -e ".[dev]"
uvicorn aiforge_runtime.app:app --reload --port 9002
```

## Tests

```bash
pip install -e ".[dev]"
pytest
```

## Docker

```bash
docker build -t aiforge/training-runtime:dev -f services/training-runtime/Dockerfile .
docker run --rm --network aiforge -p 9002:9002 \
  aiforge/training-runtime:dev
```

Point the Go control plane at it with
`AIFORGE_TRAINING_RUNTIME_URL=http://localhost:9002`.

## Notes

- The Go worker dispatches via HTTP (not the Python runtime consuming the
  queue directly). This keeps the queue consumer in the control plane and the
  runtime stateless.
- Algorithms (P-042): logistic + linear regression, random forest, and
  gradient boosting (sklearn by default; XGBoost/LightGBM via the `boosting`
  extra). Hyperparameter schemas are validated before training. See
  `docs/ALGORITHMS.md`.
- Artifact path convention: `models/{workspace_id}/{job_id}/artifact.bin`.