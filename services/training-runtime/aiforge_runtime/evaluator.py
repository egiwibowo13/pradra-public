"""Evaluation pipeline (P-050): load a trained artifact and a feature CSV,
carve out a held-out test split, compute problem-type metrics, and produce a
persistent report JSON.

The split is configurable (train/validation/test ratios + seed). The default
matches the trainer's holdout (test 0.2, seed 42, stratified for
classification) so the evaluation split is disjoint from the rows the model
was fitted on.
"""

from __future__ import annotations

import io
import logging
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any, Dict, Optional

import joblib
import numpy as np
import pandas as pd
from sklearn.metrics import (
    accuracy_score,
    confusion_matrix,
    f1_score,
    mean_absolute_error,
    mean_squared_error,
    precision_score,
    r2_score,
    recall_score,
    roc_auc_score,
)
from sklearn.model_selection import train_test_split

log = logging.getLogger("aiforge.runtime.evaluator")

DEFAULT_SPLIT = {
    "train_ratio": 0.7,
    "validation_ratio": 0.1,
    "test_ratio": 0.2,
    "seed": 42,
}


@dataclass
class SplitConfig:
    train_ratio: float = 0.7
    validation_ratio: float = 0.1
    test_ratio: float = 0.2
    seed: int = 42

    @classmethod
    def from_dict(cls, d: Optional[Dict[str, Any]]) -> "SplitConfig":
        merged = {**DEFAULT_SPLIT, **(d or {})}
        cfg = cls(
            train_ratio=float(merged["train_ratio"]),
            validation_ratio=float(merged["validation_ratio"]),
            test_ratio=float(merged["test_ratio"]),
            seed=int(merged["seed"]),
        )
        cfg.validate()
        return cfg

    def validate(self) -> None:
        if not (0 < self.test_ratio < 1):
            raise ValueError("test_ratio must be in (0, 1)")
        if self.train_ratio <= 0 or self.validation_ratio < 0:
            raise ValueError("train_ratio must be > 0 and validation_ratio >= 0")
        total = self.train_ratio + self.validation_ratio + self.test_ratio
        if abs(total - 1.0) > 1e-6:
            raise ValueError(f"split ratios must sum to 1.0, got {total}")

    def to_dict(self) -> Dict[str, Any]:
        return {
            "train_ratio": self.train_ratio,
            "validation_ratio": self.validation_ratio,
            "test_ratio": self.test_ratio,
            "seed": self.seed,
        }


def _classification_metrics(y_true, y_pred, proba) -> Dict[str, Any]:
    labels = sorted(pd.Series(y_true).astype(str).unique().tolist())
    metrics: Dict[str, Any] = {
        "accuracy": float(accuracy_score(y_true, y_pred)),
        "precision_weighted": float(
            precision_score(y_true, y_pred, average="weighted", zero_division=0)
        ),
        "recall_weighted": float(
            recall_score(y_true, y_pred, average="weighted", zero_division=0)
        ),
        "f1_weighted": float(f1_score(y_true, y_pred, average="weighted", zero_division=0)),
        "precision_macro": float(
            precision_score(y_true, y_pred, average="macro", zero_division=0)
        ),
        "recall_macro": float(recall_score(y_true, y_pred, average="macro", zero_division=0)),
        "f1_macro": float(f1_score(y_true, y_pred, average="macro", zero_division=0)),
    }
    # Convenience aliases used by acceptance criteria and dashboards: for
    # binary problems these equal the weighted scores.
    metrics["precision"] = metrics["precision_weighted"]
    metrics["recall"] = metrics["recall_weighted"]
    metrics["f1"] = metrics["f1_weighted"]

    roc_auc = None
    if proba is not None:
        try:
            if proba.shape[1] == 2:
                roc_auc = float(roc_auc_score(y_true, proba[:, 1]))
            else:
                roc_auc = float(
                    roc_auc_score(y_true, proba, multi_class="ovr", average="weighted")
                )
        except ValueError:
            roc_auc = None  # e.g. a class missing from the test split
    metrics["roc_auc"] = roc_auc

    cm = confusion_matrix(pd.Series(y_true).astype(str), pd.Series(y_pred).astype(str), labels=labels)
    return {"metrics": metrics, "confusion_matrix": cm.tolist(), "labels": labels}


def _regression_metrics(y_true, y_pred) -> Dict[str, Any]:
    mse = float(mean_squared_error(y_true, y_pred))
    return {
        "metrics": {
            "mae": float(mean_absolute_error(y_true, y_pred)),
            "mse": mse,
            "rmse": float(np.sqrt(mse)),
            "r2": float(r2_score(y_true, y_pred)),
        }
    }


def evaluate(
    csv_bytes: bytes,
    artifact_bytes: bytes,
    problem_type: str,
    target_column: str,
    split: Optional[Dict[str, Any]] = None,
) -> Dict[str, Any]:
    """Runs the evaluation pipeline and returns the report JSON."""
    cfg = SplitConfig.from_dict(split)
    bundle = joblib.load(io.BytesIO(artifact_bytes))
    model = bundle["model"]
    feature_columns = bundle.get("feature_columns", [])
    target_column = target_column or bundle.get("target_column", "")
    problem_type = problem_type or bundle.get("problem_type", "")
    if problem_type not in ("classification", "regression"):
        raise ValueError(f"unsupported problem_type {problem_type!r}")

    df = pd.read_csv(io.BytesIO(csv_bytes))
    if target_column not in df.columns:
        raise ValueError(
            f"target column {target_column!r} not in CSV header {list(df.columns)}"
        )

    X = df[[c for c in df.columns if c != target_column]]
    y = df[target_column]
    if problem_type == "regression":
        y = pd.to_numeric(y, errors="coerce")
    else:
        y = y.astype(str)
    mask = y.notna()
    X, y = X[mask], y[mask]
    if len(y) == 0:
        raise ValueError("no rows with a non-missing target")

    # Same preprocessing as the trainer, then align to the training columns so
    # the model sees an identical feature layout.
    X = pd.get_dummies(X, drop_first=True)
    if feature_columns:
        X = X.reindex(columns=feature_columns, fill_value=0)

    stratify = None
    if problem_type == "classification" and y.nunique() > 1:
        stratify = y
    _, X_te, _, y_te = train_test_split(
        X, y, test_size=cfg.test_ratio, random_state=cfg.seed, stratify=stratify
    )

    preds = model.predict(X_te)
    if problem_type == "classification":
        proba = None
        if hasattr(model, "predict_proba"):
            try:
                proba = model.predict_proba(X_te)
            except Exception:  # pragma: no cover - defensive
                proba = None
        section = _classification_metrics(y_te, preds, proba)
    else:
        section = _regression_metrics(y_te, preds)

    report: Dict[str, Any] = {
        "problem_type": problem_type,
        "target_column": target_column,
        "row_count": int(len(y)),
        "test_row_count": int(len(y_te)),
        "split": cfg.to_dict(),
        "evaluated_at": datetime.now(timezone.utc).isoformat(),
    }
    report.update(section)
    log.info("evaluated %s: %s", problem_type, report["metrics"])
    return report


__all__ = ["SplitConfig", "evaluate", "DEFAULT_SPLIT"]
