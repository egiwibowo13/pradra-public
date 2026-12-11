"""Inference (P-062 real-time, P-081 batch): load a trained artifact and predict
from contract input maps.

The artifact bundle is the one produced by the trainer: a joblib dump of
{model, feature_columns, target_column, algorithm, problem_type, transforms}.
Inference applies the same preprocessing as training — derived features first
(P-088), then one-hot via pandas.get_dummies — and aligns to the training
feature columns so the model sees an identical layout, then returns the
prediction and — for classifiers — per-class probabilities.

`predict` scores one row for the live endpoint. `predict_batch` scores a chunk
of rows in one vectorized model call for the batch job worker: the bundle is
loaded once, the frame is built once, and `reference_time` is supplied by the
caller (frozen for the whole job) rather than defaulting to now — a batch
spanning hours must not let days_since(...) drift between its first and last
row.

Loaded bundles are cached in memory keyed by artifact key so repeated requests
to a warm deployment avoid re-fetching and re-deserializing the model
(docs/26: inference servers cache models in memory).
"""

from __future__ import annotations

import io
import logging
from datetime import datetime, timezone
from threading import Lock
from typing import Any, Dict, List, Optional

import joblib
import numpy as np
import pandas as pd

from .transforms import apply_program

log = logging.getLogger("aiforge.runtime.predictor")

# _cache maps artifact key -> loaded bundle. Bounded lightly to avoid unbounded
# growth across many deployments; the eviction is naive (clear when over cap)
# which is acceptable for the MVP single-runtime topology.
_cache: Dict[str, Dict[str, Any]] = {}
_cache_lock = Lock()
_CACHE_CAP = 32


def _to_native(v: Any) -> Any:
    """Convert numpy scalars to native Python types for JSON serialization."""
    if isinstance(v, (np.generic,)):
        return v.item()
    return v


def load_bundle(artifact_bytes: bytes, cache_key: Optional[str] = None) -> Dict[str, Any]:
    if cache_key:
        with _cache_lock:
            cached = _cache.get(cache_key)
        if cached is not None:
            return cached
    bundle = joblib.load(io.BytesIO(artifact_bytes))
    if cache_key:
        with _cache_lock:
            if len(_cache) >= _CACHE_CAP:
                _cache.clear()
            _cache[cache_key] = bundle
    return bundle


def predict(
    artifact_bytes: bytes,
    inputs: Dict[str, Any],
    cache_key: Optional[str] = None,
    reference_time: Optional[datetime] = None,
) -> Dict[str, Any]:
    bundle = load_bundle(artifact_bytes, cache_key)
    model = bundle["model"]
    feature_columns = bundle.get("feature_columns", [])
    problem_type = bundle.get("problem_type", "")
    transforms = bundle.get("transforms")

    # Derived features are computed from the raw inputs before encoding, using
    # the request time as reference_time — the same expression the materialize
    # job ran, evaluated for "now" instead of the training cut-off (P-088).
    row = apply_program(transforms, inputs or {}, reference_time or datetime.now(timezone.utc))

    # Build a single-row frame, apply the training-time one-hot encoding, then
    # reindex to the exact training columns (missing -> 0, extras dropped). The
    # source columns a transform consumed are dropped here unless the feature
    # set also mapped them directly.
    X = pd.DataFrame([row])
    X = pd.get_dummies(X)
    if feature_columns:
        X = X.reindex(columns=feature_columns, fill_value=0)

    pred = model.predict(X)[0]
    result: Dict[str, Any] = {"prediction": _to_native(pred)}

    if problem_type == "classification" and hasattr(model, "predict_proba"):
        try:
            result["probabilities"] = _probabilities(model, model.predict_proba(X)[0])
        except Exception:  # pragma: no cover - defensive
            pass

    return result


def _probabilities(model: Any, proba_row: Any) -> Dict[str, float]:
    classes = [str(c) for c in getattr(model, "classes_", [])]
    return {cls: float(p) for cls, p in zip(classes, proba_row)}


def predict_batch(
    artifact_bytes: bytes,
    rows: List[Dict[str, Any]],
    cache_key: Optional[str] = None,
    reference_time: Optional[datetime] = None,
) -> List[Dict[str, Any]]:
    """Score `rows` in one model call, returning one result per input row.

    The returned list is index-aligned with `rows`. A row whose derived features
    could not be computed yields `{"error": "..."}` instead of a prediction: one
    malformed record must not fail the other 999 in its chunk. Infrastructure
    failures (a corrupt artifact, a model that cannot predict at all) still
    raise, because those are job-level, not row-level.
    """
    if not rows:
        return []

    bundle = load_bundle(artifact_bytes, cache_key)
    model = bundle["model"]
    feature_columns = bundle.get("feature_columns", [])
    problem_type = bundle.get("problem_type", "")
    transforms = bundle.get("transforms")

    ref_time = reference_time or datetime.now(timezone.utc)

    # Derived features are computed per row (the expression evaluator is
    # scalar), but a row that raises is set aside rather than aborting the
    # chunk. `prepared` keeps the surviving rows and their original positions.
    results: List[Optional[Dict[str, Any]]] = [None] * len(rows)
    prepared: List[Dict[str, Any]] = []
    positions: List[int] = []
    for i, row in enumerate(rows):
        try:
            prepared.append(apply_program(transforms, row or {}, ref_time))
            positions.append(i)
        except Exception as exc:  # noqa: BLE001 — a bad row is data, not a bug
            results[i] = {"error": str(exc)}

    if prepared:
        X = pd.DataFrame(prepared)
        X = pd.get_dummies(X)
        if feature_columns:
            X = X.reindex(columns=feature_columns, fill_value=0)

        preds = model.predict(X)

        proba = None
        if problem_type == "classification" and hasattr(model, "predict_proba"):
            try:
                proba = model.predict_proba(X)
            except Exception:  # pragma: no cover - defensive
                proba = None

        for offset, position in enumerate(positions):
            result: Dict[str, Any] = {"prediction": _to_native(preds[offset])}
            if proba is not None:
                result["probabilities"] = _probabilities(model, proba[offset])
            results[position] = result

    # Every slot took either the error branch or the prediction branch. The
    # fallback keeps the result list index-aligned with `rows` even if that
    # ever stops being true — dropping a slot would silently misalign every
    # prediction after it with the wrong input record.
    return [r if r is not None else {"error": "row was not scored"} for r in results]


def clear_cache() -> None:
    with _cache_lock:
        _cache.clear()


__all__ = ["predict", "predict_batch", "load_bundle", "clear_cache"]
