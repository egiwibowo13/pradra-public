"""HTTP contract tests for the FastAPI app (no S3)."""

from __future__ import annotations

import pytest
from fastapi.testclient import TestClient

from aiforge_runtime.app import app

client = TestClient(app)


def test_healthz():
    r = client.get("/healthz")
    assert r.status_code == 200
    assert r.json()["status"] == "ok"


def test_list_algorithms():
    r = client.get("/algorithms")
    assert r.status_code == 200
    assert "logistic_regression" in r.json()["algorithms"]


def test_list_algorithms_filtered():
    r = client.get("/algorithms?problem_type=regression")
    assert r.status_code == 200
    assert "linear_regression" in r.json()["algorithms"]
    assert "logistic_regression" not in r.json()["algorithms"]


def test_train_missing_field_rejected():
    r = client.post("/train", json={"job_id": "x"})
    assert r.status_code == 422  # pydantic validation


def test_train_unknown_algorithm_reports_400():
    payload = {
        "job_id": "j1",
        "workspace_id": "w1",
        "algorithm": "nope",
        "problem_type": "classification",
        "target_column": "target",
        "source_key": "x.csv",
        "artifact_key": "y.bin",
        "storage": {
            "bucket": "aiforge",
            "endpoint": "",
            "access_key": "",
            "secret_key": "",
        },
    }
    # Source object can't be fetched (no real S3) → 400 with detail.
    r = client.post("/train", json=payload)
    assert r.status_code == 400


def test_evaluate_missing_field_rejected():
    r = client.post("/evaluate", json={"evaluation_id": "e1"})
    assert r.status_code == 422  # pydantic validation


def test_evaluate_success_with_mocked_storage(monkeypatch):
    import io

    import numpy as np
    import pandas as pd

    from aiforge_runtime import app as app_module
    from aiforge_runtime.trainer import train

    rng = np.random.default_rng(3)
    x1 = rng.normal(size=120)
    x2 = rng.normal(size=120)
    label = np.where(x1 - x2 > 0, "a", "b")
    buf = io.BytesIO()
    pd.DataFrame({"x1": x1, "x2": x2, "label": label}).to_csv(buf, index=False)
    csv_bytes = buf.getvalue()
    trained = train(csv_bytes, "logistic_regression", "classification", "label")
    objects = {"features.csv": csv_bytes, "artifact.bin": trained.artifact}

    monkeypatch.setattr(
        app_module.storage, "get_object", lambda cfg, key: objects[key]
    )

    payload = {
        "evaluation_id": "e1",
        "workspace_id": "w1",
        "problem_type": "classification",
        "target_column": "label",
        "source_key": "features.csv",
        "artifact_key": "artifact.bin",
        "split": {},
        "storage": {"bucket": "aiforge"},
    }
    r = client.post("/evaluate", json=payload)
    assert r.status_code == 200
    body = r.json()
    assert body["evaluation_id"] == "e1"
    assert 0.0 <= body["report"]["metrics"]["accuracy"] <= 1.0
    assert body["report"]["confusion_matrix"]


def _seed_regression_artifact(monkeypatch) -> None:
    """Train y = 2x and serve it from a mocked object store as artifact.bin."""
    import io

    import pandas as pd

    from aiforge_runtime import app as app_module
    from aiforge_runtime.trainer import train

    buf = io.BytesIO()
    pd.DataFrame({"x1": list(range(1, 11)), "target": [2 * i for i in range(1, 11)]}).to_csv(
        buf, index=False
    )
    trained = train(buf.getvalue(), "linear_regression", "regression", "target")
    monkeypatch.setattr(
        app_module.storage, "get_object", lambda cfg, key: trained.artifact
    )


def test_predict_batch_scores_rows(monkeypatch):
    _seed_regression_artifact(monkeypatch)

    r = client.post(
        "/predict-batch",
        json={
            "artifact_key": "artifact.bin",
            "rows": [{"x1": 1}, {"x1": 5}],
            "storage": {"bucket": "aiforge"},
        },
    )
    assert r.status_code == 200
    rows = r.json()["rows"]
    assert len(rows) == 2
    assert rows[0]["prediction"] == pytest.approx(2.0, abs=1e-6)
    assert rows[1]["prediction"] == pytest.approx(10.0, abs=1e-6)


def test_predict_batch_accepts_frozen_reference_time(monkeypatch):
    _seed_regression_artifact(monkeypatch)

    r = client.post(
        "/predict-batch",
        json={
            "artifact_key": "artifact.bin",
            "rows": [{"x1": 3}],
            "storage": {"bucket": "aiforge"},
            "reference_time": "2026-07-10T09:00:00Z",
        },
    )
    assert r.status_code == 200
    assert r.json()["rows"][0]["prediction"] == pytest.approx(6.0, abs=1e-6)


def test_predict_batch_bad_reference_time_reports_400(monkeypatch):
    _seed_regression_artifact(monkeypatch)

    r = client.post(
        "/predict-batch",
        json={
            "artifact_key": "artifact.bin",
            "rows": [{"x1": 3}],
            "storage": {"bucket": "aiforge"},
            "reference_time": "yesterday",
        },
    )
    assert r.status_code == 400
    assert "datetime" in r.json()["detail"]


def test_predict_batch_empty_rows_returns_empty(monkeypatch):
    _seed_regression_artifact(monkeypatch)

    r = client.post(
        "/predict-batch",
        json={"artifact_key": "artifact.bin", "rows": [], "storage": {"bucket": "aiforge"}},
    )
    assert r.status_code == 200
    assert r.json()["rows"] == []


def test_evaluate_bad_split_reports_400(monkeypatch):
    from aiforge_runtime import app as app_module

    monkeypatch.setattr(app_module.storage, "get_object", lambda cfg, key: b"")
    payload = {
        "evaluation_id": "e2",
        "workspace_id": "w1",
        "problem_type": "classification",
        "target_column": "label",
        "source_key": "features.csv",
        "artifact_key": "artifact.bin",
        "split": {"train_ratio": 0.9, "validation_ratio": 0.2, "test_ratio": 0.2},
        "storage": {"bucket": "aiforge"},
    }
    r = client.post("/evaluate", json=payload)
    assert r.status_code == 400
    assert "sum to 1.0" in r.json()["detail"]
