"""Derived-feature evaluator tests (P-088).

These pin the two properties that keep training and serving in agreement:
the evaluator is closed over the whitelist, and reference_time is the request
time here (never the instant frozen into the training CSV).
"""

from __future__ import annotations

from datetime import datetime, timezone

import pytest

from aiforge_runtime import transforms

REF = datetime(2025, 1, 1, tzinfo=timezone.utc)


def col(name: str) -> dict:
    return {"type": "column", "name": name}


def num(v: float) -> dict:
    return {"type": "number", "value": v}


def binary(op: str, left: dict, right: dict) -> dict:
    return {"type": "binary", "op": op, "left": left, "right": right}


def call(fn: str, *args: dict) -> dict:
    return {"type": "call", "fn": fn, "args": list(args)}


def test_arithmetic():
    row = {"a": "10", "b": "4"}
    assert transforms.eval_node(binary("-", col("a"), col("b")), row, REF) == 6.0
    assert transforms.eval_node(binary("+", col("a"), col("b")), row, REF) == 14.0
    assert transforms.eval_node(binary("*", col("a"), col("b")), row, REF) == 40.0
    assert transforms.eval_node(binary("/", col("a"), col("b")), row, REF) == 2.5
    assert transforms.eval_node(binary("*", num(2), col("a")), row, REF) == 20.0


def test_division_by_zero_raises():
    with pytest.raises(transforms.TransformError):
        transforms.eval_node(binary("/", col("a"), col("b")), {"a": "1", "b": "0"}, REF)


def test_non_numeric_column_raises():
    with pytest.raises(transforms.TransformError):
        transforms.eval_node(col("a"), {"a": "abc"}, REF)


def test_missing_column_raises_null_value():
    with pytest.raises(transforms.NullValue):
        transforms.eval_node(col("a"), {}, REF)
    with pytest.raises(transforms.NullValue):
        transforms.eval_node(col("a"), {"a": ""}, REF)
    with pytest.raises(transforms.NullValue):
        transforms.eval_node(col("a"), {"a": None}, REF)


@pytest.mark.parametrize(
    "raw",
    [
        "2024-01-01",
        "2024-01-01T00:00:00Z",
        "2024-01-01T00:00:00",
        "2024-01-01 00:00:00",
        "2024-01-01T00:00:00.000Z",
    ],
)
def test_date_diff_accepts_the_same_layouts_as_go(raw):
    # 2024 is a leap year: 2024-01-01 -> 2025-01-01 is 366 days.
    node = call("days_since", {"type": "reference_time"}, col("signup"))
    assert transforms.eval_node(node, {"signup": raw}, REF) == pytest.approx(366.0)


def test_months_and_years_use_the_same_constants_as_go():
    node_m = call("months_since", {"type": "reference_time"}, col("signup"))
    node_y = call("years_since", {"type": "reference_time"}, col("signup"))
    row = {"signup": "2024-01-01"}
    assert transforms.eval_node(node_m, row, REF) == pytest.approx(366 / 30.436875)
    assert transforms.eval_node(node_y, row, REF) == pytest.approx(366 / 365.2425)


def test_date_diff_argument_order():
    node = call("days_since", col("signup"), {"type": "reference_time"})
    assert transforms.eval_node(node, {"signup": "2024-01-01"}, REF) == pytest.approx(-366.0)


def test_reference_time_is_not_a_number():
    with pytest.raises(transforms.TransformError):
        transforms.eval_node(binary("-", {"type": "reference_time"}, col("a")), {"a": "1"}, REF)


def test_unknown_node_kinds_and_functions_are_rejected():
    """A forged program must not reach anything the parser would never emit."""
    with pytest.raises(transforms.TransformError):
        transforms.eval_node({"type": "exec", "name": "rm -rf /"}, {}, REF)
    with pytest.raises(transforms.TransformError):
        transforms.eval_node(call("system", col("a"), col("b")), {"a": "1", "b": "1"}, REF)
    with pytest.raises(transforms.TransformError):
        transforms.eval_node(binary("**", num(2), num(3)), {}, REF)
    with pytest.raises(transforms.TransformError):
        transforms.eval_node({}, {}, REF)


def test_bad_datetime_rejected():
    node = call("days_since", {"type": "reference_time"}, col("signup"))
    with pytest.raises(transforms.TransformError):
        transforms.eval_node(node, {"signup": "hello"}, REF)


def test_apply_program_adds_derived_columns():
    program = {
        "reference_time": "2025-01-01T00:00:00Z",
        "features": [
            {"name": "age_days", "expr": call("days_since", {"type": "reference_time"}, col("signup"))},
            {"name": "temp_delta", "expr": binary("-", col("temp_in"), col("temp_out"))},
        ],
    }
    row = {"signup": "2024-01-01", "temp_in": "20", "temp_out": "15"}
    out = transforms.apply_program(program, row, REF)
    assert out["age_days"] == pytest.approx(366.0)
    assert out["temp_delta"] == pytest.approx(5.0)
    # The raw source columns survive; reindexing to the training columns drops
    # whatever the model never saw.
    assert out["signup"] == "2024-01-01"


def test_apply_program_ignores_the_frozen_reference_time():
    """The program records what training froze; serving must use the request time."""
    program = {
        "reference_time": "2025-01-01T00:00:00Z",
        "features": [
            {"name": "age_days", "expr": call("days_since", {"type": "reference_time"}, col("signup"))}
        ],
    }
    row = {"signup": "2024-01-01"}
    trained = transforms.apply_program(program, row, REF)["age_days"]
    later = datetime(2026, 1, 1, tzinfo=timezone.utc)
    served = transforms.apply_program(program, row, later)["age_days"]
    assert trained == pytest.approx(366.0)
    assert served == pytest.approx(731.0)  # a year older, not pinned to training


def test_apply_program_null_policy_matches_materialize():
    nullable = {
        "features": [
            {
                "name": "age_days",
                "nullable": True,
                "expr": call("days_since", {"type": "reference_time"}, col("signup")),
            }
        ]
    }
    filled = {
        "features": [
            {
                "name": "age_days",
                "fill_value": "0",
                "expr": call("days_since", {"type": "reference_time"}, col("signup")),
            }
        ]
    }
    assert transforms.apply_program(nullable, {"signup": ""}, REF)["age_days"] is None
    assert transforms.apply_program(filled, {"signup": ""}, REF)["age_days"] == 0.0


def test_apply_program_without_transforms_is_a_passthrough():
    row = {"a": 1, "b": "x"}
    assert transforms.apply_program(None, row) == row
    assert transforms.apply_program({}, row) == row
    assert transforms.apply_program({"features": []}, row) == row


def test_apply_program_surfaces_broken_expressions():
    """A division by zero must fail the request, not silently fill a column."""
    program = {"features": [{"name": "r", "fill_value": "0", "expr": binary("/", col("a"), col("b"))}]}
    with pytest.raises(transforms.TransformError):
        transforms.apply_program(program, {"a": "1", "b": "0"}, REF)
