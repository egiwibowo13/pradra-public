"""Training pipeline: load feature CSV, train a model, evaluate, serialize.

The materialized feature CSV (produced by the Go feature_engineering module,
P-034) has a header row of feature names followed by the target column. This
module trains a model on all non-target columns and reports a single summary
metric suitable for experiment tracking and comparison.

Derived features (P-088) are already computed in that CSV, so training reads
them like any other column. The transform program is carried into the artifact
untouched so the serving path can recompute those same columns from raw inputs.
"""

from __future__ import annotations

import io
import logging
from dataclasses import dataclass
from typing import Any, Dict, Optional, Tuple

import joblib
import numpy as np
import pandas as pd
from sklearn.metrics import accuracy_score, mean_squared_error
from sklearn.model_selection import train_test_split

from . import algorithms

log = logging.getLogger("aiforge.runtime.trainer")

RANDOM_SEED = 42
TEST_SPLIT = 0.2


@dataclass
class TrainingResult:
    metrics: Dict[str, Any]
    artifact: bytes


def _coerce_target(y: pd.Series, problem_type: str) -> pd.Series:
    if problem_type == "regression":
        return pd.to_numeric(y, errors="coerce")
    return y.astype(str)


def train(
    csv_bytes: bytes,
    algorithm: str,
    problem_type: str,
    target_column: str,
    hyperparams: Optional[Dict[str, Any]] = None,
    transforms: Optional[Dict[str, Any]] = None,
) -> TrainingResult:
    df = pd.read_csv(io.BytesIO(csv_bytes))
    if target_column not in df.columns:
        raise ValueError(
            f"target column {target_column!r} not in CSV header {list(df.columns)}"
        )
    feature_cols = [c for c in df.columns if c != target_column]
    if not feature_cols:
        raise ValueError("no feature columns found (only target present)")

    X = df[feature_cols]
    y = _coerce_target(df[target_column], problem_type)

    # Drop rows where the target is missing.
    mask = y.notna()
    X, y = X[mask], y[mask]

    if problem_type == "classification":
        # Encode categorical features with simple one-hot via pandas.
        X = pd.get_dummies(X, drop_first=True)
        stratify = y if y.nunique() > 1 else None
        X_tr, X_te, y_tr, y_te = train_test_split(
            X, y, test_size=TEST_SPLIT, random_state=RANDOM_SEED, stratify=stratify
        )
    else:
        X = pd.get_dummies(X, drop_first=True)
        X_tr, X_te, y_tr, y_te = train_test_split(
            X, y, test_size=TEST_SPLIT, random_state=RANDOM_SEED
        )

    model = algorithms.build(algorithm, problem_type, hyperparams)
    model.fit(X_tr, y_tr)
    preds = model.predict(X_te)

    if problem_type == "classification":
        score = accuracy_score(y_te, preds)
        metrics = {"accuracy": float(score)}
    else:
        rmse = float(np.sqrt(mean_squared_error(y_te, preds)))
        metrics = {"rmse": rmse}

    buf = io.BytesIO()
    joblib.dump(
        {
            "model": model,
            "feature_columns": list(X.columns),
            "target_column": target_column,
            "algorithm": algorithm,
            "problem_type": problem_type,
            "transforms": transforms or {},
        },
        buf,
    )
    artifact = buf.getvalue()
    log.info("trained %s: %s", algorithm, metrics)
    return TrainingResult(metrics=metrics, artifact=artifact)


__all__ = ["TrainingResult", "train"]
