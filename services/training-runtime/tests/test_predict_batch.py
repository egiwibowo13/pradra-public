"""Batch inference tests (P-081): score many rows in one vectorized call."""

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


def _regression_artifact() -> bytes:
    df = pd.DataFrame(
        {
            "x1": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
            "target": [2, 4, 6, 8, 10, 12, 14, 16, 18, 20],
        }
    )
    return trainer.train(_csv(df), "linear_regression", "regression", "target").artifact


def _classification_artifact() -> bytes:
    df = pd.DataFrame(
        {
            "age": [25, 30, 35, 40, 22, 28, 33, 45, 50, 27],
            "income": [40, 50, 60, 70, 35, 45, 55, 80, 90, 42],
            "target": ["no", "no", "yes", "yes", "no", "no", "yes", "yes", "yes", "no"],
        }
    )
    return trainer.train(_csv(df), "logistic_regression", "classification", "target").artifact


def _age_days_program() -> dict:
    return {
        "reference_time": "2025-01-01T00:00:00Z",
        "features": [
            {
                "name": "customer_age_days",
                "expr": {
                    "type": "call",
                    "fn": "days_since",
                    "args": [
                        {"type": "reference_time"},
                        {"type": "column", "name": "signup_date"},
                    ],
                },
            }
        ],
    }


def test_predict_batch_empty_rows_returns_empty():
    assert predictor.predict_batch(b"unused", []) == []


def test_predict_batch_scores_every_row_in_order():
    artifact = _regression_artifact()

    out = predictor.predict_batch(artifact, [{"x1": 1}, {"x1": 5}, {"x1": 10}])

    assert len(out) == 3
    # The model is y = 2x, so results must line up with their inputs.
    assert out[0]["prediction"] == pytest.approx(2.0, abs=1e-6)
    assert out[1]["prediction"] == pytest.approx(10.0, abs=1e-6)
    assert out[2]["prediction"] == pytest.approx(20.0, abs=1e-6)


def test_predict_batch_matches_single_row_predict():
    """A batch of one must equal the real-time path for the same row."""
    artifact = _classification_artifact()
    rows = [{"age": 33, "income": 55}, {"age": 26, "income": 41}]

    batched = predictor.predict_batch(artifact, rows)
    singles = [predictor.predict(artifact, row) for row in rows]

    for b, s in zip(batched, singles):
        assert b["prediction"] == s["prediction"]
        assert b["probabilities"] == pytest.approx(s["probabilities"])


def test_predict_batch_classification_returns_probabilities():
    artifact = _classification_artifact()

    out = predictor.predict_batch(artifact, [{"age": 33, "income": 55}])

    assert out[0]["prediction"] in ("yes", "no")
    assert abs(sum(out[0]["probabilities"].values()) - 1.0) < 1e-6


def test_predict_batch_regression_omits_probabilities():
    out = predictor.predict_batch(_regression_artifact(), [{"x1": 3}])
    assert "probabilities" not in out[0]


def test_predict_batch_frozen_reference_time_applies_to_every_row():
    """A job's frozen reference_time must produce identical derived features.

    Two identical rows in the same chunk must score identically; the same rows
    scored against a later reference_time must move. That is the whole reason
    the control plane freezes reference_time per job (P-081).
    """
    df = pd.DataFrame(
        {
            "customer_age_days": [10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
            "target": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
        }
    )
    artifact = trainer.train(
        _csv(df), "linear_regression", "regression", "target", transforms=_age_days_program()
    ).artifact

    rows = [{"signup_date": "2025-01-01"}, {"signup_date": "2025-01-01"}]

    early = predictor.predict_batch(
        artifact, rows, reference_time=datetime(2025, 2, 1, tzinfo=timezone.utc)
    )
    late = predictor.predict_batch(
        artifact, rows, reference_time=datetime(2025, 3, 1, tzinfo=timezone.utc)
    )

    assert early[0]["prediction"] == pytest.approx(early[1]["prediction"])
    assert late[0]["prediction"] > early[0]["prediction"]


def test_predict_batch_derived_feature_reconstructed_from_source_column():
    df = pd.DataFrame(
        {
            "customer_age_days": [10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
            "target": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
        }
    )
    artifact = trainer.train(
        _csv(df), "linear_regression", "regression", "target", transforms=_age_days_program()
    ).artifact

    # signup 2025-01-10 -> reference 2025-03-01 is 50 days; the model is y = x/10.
    out = predictor.predict_batch(
        artifact,
        [{"signup_date": "2025-01-10"}],
        reference_time=datetime(2025, 3, 1, tzinfo=timezone.utc),
    )
    assert out[0]["prediction"] == pytest.approx(5.0, abs=1e-6)


def test_predict_batch_bad_row_is_isolated_and_alignment_holds():
    """One unparseable row must not fail its chunk, nor shift the others."""
    df = pd.DataFrame(
        {
            "customer_age_days": [10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
            "target": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
        }
    )
    artifact = trainer.train(
        _csv(df), "linear_regression", "regression", "target", transforms=_age_days_program()
    ).artifact

    rows = [
        {"signup_date": "2025-01-10"},
        {"signup_date": "not-a-date"},
        {"signup_date": "2025-01-10"},
    ]
    out = predictor.predict_batch(
        artifact, rows, reference_time=datetime(2025, 3, 1, tzinfo=timezone.utc)
    )

    assert len(out) == 3
    assert "error" in out[1] and "prediction" not in out[1]
    # The good rows keep their positions and their (identical) predictions.
    assert out[0]["prediction"] == pytest.approx(5.0, abs=1e-6)
    assert out[2]["prediction"] == pytest.approx(5.0, abs=1e-6)


def test_predict_batch_null_source_column_uses_fill_value():
    """A missing source column falls back to the program's null policy, not an error."""
    df = pd.DataFrame(
        {
            "customer_age_days": [10, 20, 30, 40, 50, 60, 70, 80, 90, 100],
            "target": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
        }
    )
    program = _age_days_program()
    program["features"][0]["fill_value"] = "0"
    artifact = trainer.train(
        _csv(df), "linear_regression", "regression", "target", transforms=program
    ).artifact

    out = predictor.predict_batch(artifact, [{}])
    assert "error" not in out[0]
    assert out[0]["prediction"] == pytest.approx(0.0, abs=1e-6)


def test_predict_batch_uses_cache():
    predictor.clear_cache()
    artifact = _regression_artifact()

    a = predictor.predict_batch(artifact, [{"x1": 3}], cache_key="batch-k1")
    b = predictor.predict_batch(b"garbage-not-a-model", [{"x1": 3}], cache_key="batch-k1")
    assert a[0]["prediction"] == b[0]["prediction"]  # served from cache, bytes ignored
    predictor.clear_cache()
