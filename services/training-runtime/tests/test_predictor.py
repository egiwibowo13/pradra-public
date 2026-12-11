"""Inference tests: train an in-memory model, then predict a single row from a
contract input map (no S3)."""

from __future__ import annotations

import io
from datetime import datetime, timezone

import pandas as pd
import pytest

from aiforge_runtime import predictor, trainer


def _csv(df: pd.DataFrame) -> bytes:
    buf = io.BytesIO()
    df.to_csv(buf, index=False)
    return buf.getvalue()


def test_predict_classification_returns_label_and_probabilities():
    df = pd.DataFrame(
        {
            "age": [25, 30, 35, 40, 22, 28, 33, 45, 50, 27],
            "income": [40, 50, 60, 70, 35, 45, 55, 80, 90, 42],
            "target": ["no", "no", "yes", "yes", "no", "no", "yes", "yes", "yes", "no"],
        }
    )
    result = trainer.train(_csv(df), "logistic_regression", "classification", "target")

    out = predictor.predict(result.artifact, {"age": 33, "income": 55})
    assert out["prediction"] in ("yes", "no")
    assert "probabilities" in out
    assert abs(sum(out["probabilities"].values()) - 1.0) < 1e-6


def test_predict_regression_returns_number():
    df = pd.DataFrame(
        {
            "x1": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
            "x2": [2, 4, 6, 8, 10, 12, 14, 16, 18, 20],
            "target": [3, 6, 9, 12, 15, 18, 21, 24, 27, 30],
        }
    )
    result = trainer.train(_csv(df), "linear_regression", "regression", "target")

    out = predictor.predict(result.artifact, {"x1": 5, "x2": 10})
    assert isinstance(out["prediction"], float)
    assert "probabilities" not in out


def test_predict_missing_feature_is_filled():
    df = pd.DataFrame(
        {
            "age": [25, 30, 35, 40, 22, 28, 33, 45, 50, 27],
            "income": [40, 50, 60, 70, 35, 45, 55, 80, 90, 42],
            "target": ["no", "no", "yes", "yes", "no", "no", "yes", "yes", "yes", "no"],
        }
    )
    result = trainer.train(_csv(df), "logistic_regression", "classification", "target")

    # Omit "income": reindex fills it, so inference still runs.
    out = predictor.predict(result.artifact, {"age": 33})
    assert out["prediction"] in ("yes", "no")


def _age_days_program() -> dict:
    return {
        "reference_time": "2025-01-01T00:00:00Z",
        "features": [
            {
                "name": "customer_age_days",
                "expr": {
                    "type": "call",
                    "fn": "days_since",
                    "args": [{"type": "reference_time"}, {"type": "column", "name": "signup_date"}],
                },
            }
        ],
    }


def test_predict_computes_derived_features_from_raw_inputs():
    """The training CSV carries the derived column; the request carries its source.

    This is the training-serving skew guard: the model only ever saw
    customer_age_days, and inference must reconstruct it from signup_date
    rather than dropping it to the reindex fill value.
    """
    # Materialized feature CSV as the Go job would write it: derived column only.
    df = pd.DataFrame(
        {
            "customer_age_days": [10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
            "target": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
        }
    )
    result = trainer.train(
        _csv(df), "linear_regression", "regression", "target", transforms=_age_days_program()
    )

    bundle = predictor.load_bundle(result.artifact)
    assert bundle["transforms"]["features"][0]["name"] == "customer_age_days"
    assert bundle["feature_columns"] == ["customer_age_days"]

    # A customer who signed up 50 days before the request.
    request_time = datetime(2025, 3, 1, tzinfo=timezone.utc)
    out = predictor.predict(
        result.artifact, {"signup_date": "2025-01-10"}, reference_time=request_time
    )
    # signup 2025-01-10 -> request 2025-03-01 is 50 days; the model is y = x/10.
    assert out["prediction"] == pytest.approx(5.0, abs=1e-6)


def test_predict_derived_feature_ages_with_the_request():
    df = pd.DataFrame(
        {
            "customer_age_days": [10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
            "target": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
        }
    )
    result = trainer.train(
        _csv(df), "linear_regression", "regression", "target", transforms=_age_days_program()
    )

    early = predictor.predict(
        result.artifact,
        {"signup_date": "2025-01-01"},
        reference_time=datetime(2025, 2, 1, tzinfo=timezone.utc),
    )["prediction"]
    late = predictor.predict(
        result.artifact,
        {"signup_date": "2025-01-01"},
        reference_time=datetime(2025, 3, 1, tzinfo=timezone.utc),
    )["prediction"]
    # Same row, later request: the customer is older, so the prediction moves.
    assert late > early


def test_predict_without_transforms_is_unchanged():
    """Artifacts from feature sets with no transforms behave exactly as before."""
    df = pd.DataFrame(
        {
            "x1": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
            "target": [2, 4, 6, 8, 10, 12, 14, 16, 18, 20],
        }
    )
    result = trainer.train(_csv(df), "linear_regression", "regression", "target")
    assert predictor.load_bundle(result.artifact)["transforms"] == {}

    out = predictor.predict(result.artifact, {"x1": 5})
    assert out["prediction"] == pytest.approx(10.0, abs=1e-6)


def test_predict_uses_cache():
    predictor.clear_cache()
    df = pd.DataFrame(
        {
            "x1": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
            "target": [2, 4, 6, 8, 10, 12, 14, 16, 18, 20],
        }
    )
    result = trainer.train(_csv(df), "linear_regression", "regression", "target")

    a = predictor.predict(result.artifact, {"x1": 3}, cache_key="k1")
    b = predictor.predict(b"garbage-not-a-model", {"x1": 3}, cache_key="k1")
    assert a["prediction"] == b["prediction"]  # served from cache, bytes ignored
    predictor.clear_cache()
