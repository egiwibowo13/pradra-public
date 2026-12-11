"""Evaluator tests: end-to-end train → evaluate on a synthetic sample dataset,
metric coverage per problem type, split config validation."""

import io

import numpy as np
import pandas as pd
import pytest

from aiforge_runtime.evaluator import SplitConfig, evaluate
from aiforge_runtime.trainer import train


def _classification_csv(rows: int = 200) -> bytes:
    rng = np.random.default_rng(7)
    x1 = rng.normal(size=rows)
    x2 = rng.normal(size=rows)
    label = np.where(x1 + x2 > 0, "yes", "no")
    df = pd.DataFrame({"x1": x1, "x2": x2, "label": label})
    buf = io.BytesIO()
    df.to_csv(buf, index=False)
    return buf.getvalue()


def _regression_csv(rows: int = 200) -> bytes:
    rng = np.random.default_rng(7)
    x1 = rng.normal(size=rows)
    x2 = rng.normal(size=rows)
    y = 3 * x1 - 2 * x2 + rng.normal(scale=0.1, size=rows)
    df = pd.DataFrame({"x1": x1, "x2": x2, "y": y})
    buf = io.BytesIO()
    df.to_csv(buf, index=False)
    return buf.getvalue()


def test_classification_report_end_to_end():
    csv = _classification_csv()
    trained = train(csv, "logistic_regression", "classification", "label")
    report = evaluate(csv, trained.artifact, "classification", "label")

    assert report["problem_type"] == "classification"
    m = report["metrics"]
    for key in (
        "accuracy",
        "precision",
        "recall",
        "f1",
        "precision_macro",
        "recall_macro",
        "f1_macro",
        "precision_weighted",
        "recall_weighted",
        "f1_weighted",
    ):
        assert 0.0 <= m[key] <= 1.0, key
    assert m["roc_auc"] is not None and 0.0 <= m["roc_auc"] <= 1.0
    assert report["labels"] == ["no", "yes"]
    cm = report["confusion_matrix"]
    assert len(cm) == 2 and len(cm[0]) == 2
    assert sum(sum(r) for r in cm) == report["test_row_count"]
    assert report["split"] == {
        "train_ratio": 0.7,
        "validation_ratio": 0.1,
        "test_ratio": 0.2,
        "seed": 42,
    }


def test_regression_report_end_to_end():
    csv = _regression_csv()
    trained = train(csv, "linear_regression", "regression", "y")
    report = evaluate(csv, trained.artifact, "regression", "y")

    assert report["problem_type"] == "regression"
    m = report["metrics"]
    for key in ("mae", "mse", "rmse", "r2"):
        assert key in m
    assert m["rmse"] == pytest.approx(m["mse"] ** 0.5)
    assert m["r2"] > 0.9  # near-linear data must fit well
    assert "confusion_matrix" not in report


def test_custom_split_ratio_changes_test_rows():
    csv = _classification_csv()
    trained = train(csv, "logistic_regression", "classification", "label")
    report = evaluate(
        csv,
        trained.artifact,
        "classification",
        "label",
        split={"train_ratio": 0.5, "validation_ratio": 0.1, "test_ratio": 0.4},
    )
    assert report["split"]["test_ratio"] == 0.4
    assert report["test_row_count"] == pytest.approx(report["row_count"] * 0.4, abs=2)


def test_invalid_split_rejected():
    with pytest.raises(ValueError, match="sum to 1.0"):
        SplitConfig.from_dict({"train_ratio": 0.9, "validation_ratio": 0.2, "test_ratio": 0.2})
    with pytest.raises(ValueError, match="test_ratio"):
        SplitConfig.from_dict({"train_ratio": 1.0, "validation_ratio": 0.0, "test_ratio": 0.0})


def test_missing_target_rejected():
    csv = _classification_csv()
    trained = train(csv, "logistic_regression", "classification", "label")
    with pytest.raises(ValueError, match="target column"):
        evaluate(csv, trained.artifact, "classification", "nope")


def test_unsupported_problem_type_rejected():
    csv = _classification_csv()
    trained = train(csv, "logistic_regression", "classification", "label")
    with pytest.raises(ValueError, match="unsupported problem_type"):
        evaluate(csv, trained.artifact, "clustering", "label")
