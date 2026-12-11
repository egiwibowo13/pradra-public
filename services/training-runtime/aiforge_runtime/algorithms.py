"""Algorithm registry (P-042).

Baseline supervised algorithms with hyperparameter schemas, default configs,
and problem_type → supported-algorithms mapping. Schemas are simple JSON
Schema-like dicts that can be validated on both the Go and Python sides.

XGBoost and LightGBM are optional dependencies: if unavailable, the gradient
boosting variants fall back to sklearn's GradientBoostingClassifier/Regressor
so the runtime remains functional in minimal installs. The algorithm name
remains `gradient_boosting` (sklearn) regardless of backend.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any, Callable, Dict, List, Optional

from sklearn.ensemble import (
    GradientBoostingClassifier,
    GradientBoostingRegressor,
    RandomForestClassifier,
    RandomForestRegressor,
)
from sklearn.linear_model import LinearRegression, LogisticRegression


@dataclass
class AlgorithmSpec:
    name: str
    problem_types: List[str]
    factory: Callable[[Dict[str, Any]], Any]
    default_params: Dict[str, Any] = field(default_factory=dict)
    param_schema: Dict[str, Any] = field(default_factory=dict)


# --- factories ---------------------------------------------------------------


def _logistic(params: Dict[str, Any]):
    p = {"max_iter": 1000}
    p.update(params)
    return LogisticRegression(**p)


def _linear(params: Dict[str, Any]):
    return LinearRegression(**params)


def _random_forest_clf(params: Dict[str, Any]):
    p = {"n_estimators": 100, "random_state": 42}
    p.update(params)
    return RandomForestClassifier(**p)


def _random_forest_reg(params: Dict[str, Any]):
    p = {"n_estimators": 100, "random_state": 42}
    p.update(params)
    return RandomForestRegressor(**p)


def _gradient_boosting_clf(params: Dict[str, Any]):
    p = {"random_state": 42}
    p.update(params)
    backend = p.pop("backend", "auto")
    if backend in ("xgboost", "lightgbm"):
        impl = _try_optional_boosting(backend, classification=True, params=p)
        if impl is not None:
            return impl
    return GradientBoostingClassifier(**p)


def _gradient_boosting_reg(params: Dict[str, Any]):
    p = {"random_state": 42}
    p.update(params)
    backend = p.pop("backend", "auto")
    if backend in ("xgboost", "lightgbm"):
        impl = _try_optional_boosting(backend, classification=False, params=p)
        if impl is not None:
            return impl
    return GradientBoostingRegressor(**p)


def _try_optional_boosting(backend: str, classification: bool, params: Dict[str, Any]):
    """Return an XGBoost/LightGBM model if the package is installed, else None."""
    try:
        if backend == "xgboost":
            from xgboost import XGBClassifier, XGBRegressor

            cls = XGBClassifier if classification else XGBRegressor
            return cls(**params)
        if backend == "lightgbm":
            from lightgbm import LGBMClassifier, LGBMRegressor

            cls = LGBMClassifier if classification else LGBMRegressor
            return cls(**params)
    except Exception:
        return None
    return None


# --- registry ----------------------------------------------------------------

_TREE_PARAMS = {
    "n_estimators": {"type": "integer", "minimum": 1, "default": 100},
    "max_depth": {"type": "integer", "minimum": 1},
    "random_state": {"type": "integer"},
}

_REGISTRY: Dict[str, AlgorithmSpec] = {
    "logistic_regression": AlgorithmSpec(
        name="logistic_regression",
        problem_types=["classification"],
        factory=_logistic,
        default_params={"max_iter": 1000},
        param_schema={
            "C": {"type": "number", "exclusive_minimum": 0, "default": 1.0},
            "max_iter": {"type": "integer", "minimum": 1, "default": 1000},
        },
    ),
    "linear_regression": AlgorithmSpec(
        name="linear_regression",
        problem_types=["regression"],
        factory=_linear,
        default_params={},
        param_schema={},
    ),
    "random_forest": AlgorithmSpec(
        name="random_forest",
        problem_types=["classification", "regression"],
        factory=None,  # set below per problem_type
        default_params={"n_estimators": 100, "random_state": 42},
        param_schema=_TREE_PARAMS,
    ),
    "gradient_boosting": AlgorithmSpec(
        name="gradient_boosting",
        problem_types=["classification", "regression"],
        factory=None,  # set below per problem_type
        default_params={"random_state": 42},
        param_schema={
            **_TREE_PARAMS,
            "learning_rate": {"type": "number", "exclusive_minimum": 0, "default": 0.1},
            "backend": {
                "type": "string",
                "enum": ["auto", "sklearn", "xgboost", "lightgbm"],
                "default": "auto",
            },
        },
    ),
}

# random_forest / gradient_boosting are problem-type-aware; choose the right
# factory at build time rather than registering two separate names.

_RF_FACTORIES = {"classification": _random_forest_clf, "regression": _random_forest_reg}
_GB_FACTORIES = {
    "classification": _gradient_boosting_clf,
    "regression": _gradient_boosting_reg,
}


def algorithms() -> List[str]:
    return list(_REGISTRY.keys())


def supported_for(problem_type: str) -> List[str]:
    return [
        name for name, spec in _REGISTRY.items() if problem_type in spec.problem_types
    ]


def get(name: str) -> AlgorithmSpec:
    if name not in _REGISTRY:
        raise ValueError(f"unknown algorithm: {name}")
    return _REGISTRY[name]


def _validate_param(value: Any, schema: Dict[str, Any]) -> Optional[str]:
    t = schema.get("type")
    if t == "integer" and not isinstance(value, int):
        return f"expected integer, got {type(value).__name__}"
    if t == "number" and not isinstance(value, (int, float)):
        return f"expected number, got {type(value).__name__}"
    if t == "string" and not isinstance(value, str):
        return f"expected string, got {type(value).__name__}"
    if (
        "minimum" in schema
        and isinstance(value, (int, float))
        and value < schema["minimum"]
    ):
        return f"value {value} below minimum {schema['minimum']}"
    if (
        "exclusive_minimum" in schema
        and isinstance(value, (int, float))
        and value <= schema["exclusive_minimum"]
    ):
        return f"value {value} must be > {schema['exclusive_minimum']}"
    if "enum" in schema and value not in schema["enum"]:
        return f"value {value!r} not in {schema['enum']}"
    return None


def validate_params(name: str, params: Optional[Dict[str, Any]]) -> None:
    spec = get(name)
    schema = spec.param_schema
    if not params:
        return
    for key, value in params.items():
        if key not in schema:
            continue  # unknown params are passed through to the estimator
        err = _validate_param(value, schema[key])
        if err:
            raise ValueError(f"invalid hyperparameter {name}.{key}: {err}")


def build(name: str, problem_type: str, params: Optional[Dict[str, Any]] = None):
    spec = get(name)
    if problem_type and problem_type not in spec.problem_types:
        raise ValueError(
            f"algorithm {name} does not support problem_type {problem_type}"
        )
    validate_params(name, params)
    merged = dict(spec.default_params)
    if params:
        merged.update(params)
    if name == "random_forest":
        return _RF_FACTORIES[problem_type](merged)
    if name == "gradient_boosting":
        return _GB_FACTORIES[problem_type](merged)
    return spec.factory(merged)


__all__ = [
    "AlgorithmSpec",
    "algorithms",
    "supported_for",
    "get",
    "build",
    "validate_params",
]
