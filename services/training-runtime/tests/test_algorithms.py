"""Algorithm registry + validation tests (P-042)."""

from __future__ import annotations

import pytest

from aiforge_runtime import algorithms


def test_registry_contains_baselines():
    names = algorithms.algorithms()
    for expected in (
        "logistic_regression",
        "linear_regression",
        "random_forest",
        "gradient_boosting",
    ):
        assert expected in names, expected


def test_supported_for_classification():
    sup = algorithms.supported_for("classification")
    assert "logistic_regression" in sup
    assert "random_forest" in sup
    assert "gradient_boosting" in sup
    assert "linear_regression" not in sup


def test_supported_for_regression():
    sup = algorithms.supported_for("regression")
    assert "linear_regression" in sup
    assert "random_forest" in sup
    assert "gradient_boosting" in sup
    assert "logistic_regression" not in sup


def test_build_random_forest_classification():
    model = algorithms.build("random_forest", "classification", {"n_estimators": 5})
    assert model.n_estimators == 5


def test_build_gradient_boosting_regression():
    model = algorithms.build("gradient_boosting", "regression", {"n_estimators": 5})
    # Falls back to sklearn GradientBoostingRegressor when xgboost/lightgbm absent.
    assert model is not None


def test_build_unknown_rejected():
    with pytest.raises(ValueError):
        algorithms.build("nope", "classification")


def test_build_problem_type_mismatch_rejected():
    with pytest.raises(ValueError):
        algorithms.build("linear_regression", "classification")


def test_validate_params_type_error():
    with pytest.raises(ValueError, match="expected integer"):
        algorithms.validate_params("random_forest", {"n_estimators": "ten"})


def test_validate_params_bound_error():
    with pytest.raises(ValueError, match="below minimum"):
        algorithms.validate_params("random_forest", {"n_estimators": 0})


def test_validate_params_exclusive_minimum():
    with pytest.raises(ValueError, match="must be > 0"):
        algorithms.validate_params("logistic_regression", {"C": 0})


def test_validate_params_enum():
    with pytest.raises(ValueError, match="not in"):
        algorithms.validate_params("gradient_boosting", {"backend": "catboost"})


def test_validate_params_passes_unknown_keys():
    # unknown keys are passed through, not rejected
    algorithms.validate_params("random_forest", {"some_custom": 1})


def test_validate_params_none_ok():
    algorithms.validate_params("random_forest", None)
