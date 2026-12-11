"""End-to-end trainer tests against an in-memory CSV (no S3)."""

from __future__ import annotations

import io

import pandas as pd

from aiforge_runtime import algorithms, trainer


def _csv(df: pd.DataFrame) -> bytes:
    buf = io.BytesIO()
    df.to_csv(buf, index=False)
    return buf.getvalue()


def test_train_classification():
    df = pd.DataFrame(
        {
            "age": [25, 30, 35, 40, 22, 28, 33, 45, 50, 27],
            "income": [40, 50, 60, 70, 35, 45, 55, 80, 90, 42],
            "target": ["no", "no", "yes", "yes", "no", "no", "yes", "yes", "yes", "no"],
        }
    )
    result = trainer.train(_csv(df), "logistic_regression", "classification", "target")
    assert "accuracy" in result.metrics
    assert 0.0 <= result.metrics["accuracy"] <= 1.0
    assert len(result.artifact) > 0


def test_train_regression():
    df = pd.DataFrame(
        {
            "x1": [1, 2, 3, 4, 5, 6, 7, 8, 9, 10],
            "x2": [2, 4, 6, 8, 10, 12, 14, 16, 18, 20],
            "target": [3, 6, 9, 12, 15, 18, 21, 24, 27, 30],
        }
    )
    result = trainer.train(_csv(df), "linear_regression", "regression", "target")
    assert "rmse" in result.metrics
    assert result.metrics["rmse"] >= 0.0


def test_unknown_algorithm_rejected():
    df = pd.DataFrame({"a": [1, 2, 3], "target": [0, 1, 0]})
    try:
        trainer.train(_csv(df), "nope", "classification", "target")
    except ValueError:
        return
    raise AssertionError("expected ValueError for unknown algorithm")


def test_problem_type_mismatch_rejected():
    # logistic regression cannot do regression
    df = pd.DataFrame({"a": [1, 2, 3, 4, 5], "target": [1.0, 2.0, 3.0, 4.0, 5.0]})
    try:
        trainer.train(_csv(df), "logistic_regression", "regression", "target")
    except ValueError:
        return
    raise AssertionError("expected ValueError for problem_type mismatch")


def test_missing_target_rejected():
    df = pd.DataFrame({"a": [1, 2], "b": [3, 4]})
    try:
        trainer.train(_csv(df), "linear_regression", "regression", "target")
    except ValueError:
        return
    raise AssertionError("expected ValueError for missing target column")


def test_algorithm_registry_mapping():
    assert "logistic_regression" in algorithms.algorithms()
    assert "logistic_regression" in algorithms.supported_for("classification")
    assert "logistic_regression" not in algorithms.supported_for("regression")
    assert "linear_regression" in algorithms.supported_for("regression")


def test_train_random_forest_classification():
    df = pd.DataFrame(
        {
            "age": [25, 30, 35, 40, 22, 28, 33, 45, 50, 27, 31, 29, 38, 41, 23],
            "income": [40, 50, 60, 70, 35, 45, 55, 80, 90, 42, 52, 47, 62, 75, 38],
            "target": [
                "no",
                "no",
                "yes",
                "yes",
                "no",
                "no",
                "yes",
                "yes",
                "yes",
                "no",
                "yes",
                "no",
                "yes",
                "yes",
                "no",
            ],
        }
    )
    result = trainer.train(
        _csv(df),
        "random_forest",
        "classification",
        "target",
        hyperparams={"n_estimators": 8},
    )
    assert "accuracy" in result.metrics
    assert len(result.artifact) > 0


def test_train_gradient_boosting_regression():
    df = pd.DataFrame(
        {
            "x1": list(range(1, 21)),
            "x2": [2 * i for i in range(1, 21)],
            "target": [3 * i for i in range(1, 21)],
        }
    )
    result = trainer.train(
        _csv(df),
        "gradient_boosting",
        "regression",
        "target",
        hyperparams={"n_estimators": 8, "learning_rate": 0.1},
    )
    assert "rmse" in result.metrics
    assert result.metrics["rmse"] >= 0.0
