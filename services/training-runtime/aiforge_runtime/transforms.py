"""Derived-feature transform evaluation (P-088).

The Go control plane parses a feature set's `transform` expressions into a
whitelist AST and ships the serialized program along with the training job; the
trainer embeds it in the model artifact. This module replays that program at
serving time so a derived feature is computed from the exact same definition
the model was trained on (docs/09: one definition for training and serving).

Two rules make this correct:

* The evaluator is a closed interpreter over five node types. It never eval()s,
  imports, or resolves a name it was not told about — the expression is user
  input that reaches the live prediction path.
* `reference_time` resolves to the *request* time here, not to the instant
  frozen into the training CSV. A feature like customer_age_days must age with
  the request; pinning it to the training cut-off would make the model serve on
  semantics it never learned.

The date-diff constants below mirror
internal/modules/feature_engineering/expr.go, and `_TIME_FORMATS` mirrors
internal/pkg/temporal (same layouts, same order) — that package is the Go-side
single source of truth, shared with the prediction contract validator. This
process cannot import it, so the mirror is by hand. Change one, change both.
"""

from __future__ import annotations

import math
from datetime import datetime, timezone
from typing import Any, Dict, Mapping, Optional

# Days represented by one unit of each date-diff function's result. Fixed
# average lengths (mean Gregorian month/year) keep the result a pure function
# of the two instants, so Go and Python agree.
DATE_FNS: Dict[str, float] = {
    "days_since": 1.0,
    "months_since": 30.436875,
    "years_since": 365.2425,
}

REFERENCE_TIME_IDENT = "reference_time"

# Accepted datetime layouts, in the same order as internal/pkg/temporal.Layouts.
_TIME_FORMATS = (
    "%Y-%m-%dT%H:%M:%S.%f%z",
    "%Y-%m-%dT%H:%M:%S%z",
    "%Y-%m-%dT%H:%M:%S",
    "%Y-%m-%d %H:%M:%S",
    "%Y-%m-%d",
)


class NullValue(Exception):
    """A source column was absent or empty."""

    def __init__(self, column: str) -> None:
        super().__init__(f"column {column!r} is null")
        self.column = column


class TransformError(Exception):
    """The expression could not be evaluated."""


def parse_time(raw: str) -> datetime:
    text = str(raw).strip()
    # Go's RFC3339 parser accepts a trailing "Z"; strptime's %z does not until
    # 3.7+, and only for "+00:00". Normalize so both accept the same inputs.
    normalized = text[:-1] + "+0000" if text.endswith("Z") else text
    for fmt in _TIME_FORMATS:
        for candidate in (normalized, text):
            try:
                dt = datetime.strptime(candidate, fmt)
            except ValueError:
                continue
            if dt.tzinfo is None:
                dt = dt.replace(tzinfo=timezone.utc)
            return dt.astimezone(timezone.utc)
    raise TransformError(f"value {text!r} is not a recognized datetime")


def _cell(row: Mapping[str, Any], column: str) -> str:
    if column not in row:
        raise NullValue(column)
    value = row[column]
    if value is None:
        raise NullValue(column)
    text = str(value).strip()
    if text == "":
        raise NullValue(column)
    return text


def _eval_time(node: Mapping[str, Any], row: Mapping[str, Any], ref_time: datetime) -> datetime:
    kind = node.get("type")
    if kind == "reference_time":
        return ref_time
    if kind == "column":
        return parse_time(_cell(row, node["name"]))
    raise TransformError(f"date-diff arguments must be a column or {REFERENCE_TIME_IDENT}")


def eval_node(node: Optional[Mapping[str, Any]], row: Mapping[str, Any], ref_time: datetime) -> float:
    if not node:
        raise TransformError("empty expression")
    kind = node.get("type")

    if kind == "number":
        return float(node.get("value", 0.0))

    if kind == "column":
        raw = _cell(row, node["name"])
        try:
            return float(raw)
        except ValueError as exc:
            raise TransformError(f"column {node['name']!r} is not numeric: {raw!r}") from exc

    if kind == "reference_time":
        raise TransformError(f"{REFERENCE_TIME_IDENT} is only valid as a date-diff argument")

    if kind == "binary":
        left = eval_node(node.get("left"), row, ref_time)
        right = eval_node(node.get("right"), row, ref_time)
        op = node.get("op")
        if op == "+":
            return left + right
        if op == "-":
            return left - right
        if op == "*":
            return left * right
        if op == "/":
            if right == 0:
                raise TransformError("division by zero")
            result = left / right
            if math.isinf(result) or math.isnan(result):
                raise TransformError("division produced a non-finite value")
            return result
        raise TransformError(f"unsupported operator {op!r}")

    if kind == "call":
        fn = node.get("fn")
        unit = DATE_FNS.get(str(fn))
        if unit is None:
            raise TransformError(f"unknown function {fn!r}")
        args = node.get("args") or []
        if len(args) != 2:
            raise TransformError(f"{fn} expects 2 arguments")
        a = _eval_time(args[0], row, ref_time)
        b = _eval_time(args[1], row, ref_time)
        return (a - b).total_seconds() / 86400.0 / unit

    raise TransformError(f"unsupported node type {kind!r}")


def apply_program(
    program: Optional[Mapping[str, Any]],
    row: Mapping[str, Any],
    ref_time: Optional[datetime] = None,
) -> Dict[str, Any]:
    """Return row augmented with every derived feature in program.

    ref_time defaults to now (UTC) — the request time. The program's own
    `reference_time` field records what training froze and is deliberately
    ignored here.

    A derived feature whose source column is null yields the feature's
    fill_value, or None when it is nullable — matching the materialize job's
    null policy so a null at serving lands in the same place it landed during
    training.
    """
    if not program or not program.get("features"):
        return dict(row)
    if ref_time is None:
        ref_time = datetime.now(timezone.utc)

    out = dict(row)
    for feature in program["features"]:
        name = feature.get("name")
        if not name:
            continue
        try:
            out[name] = eval_node(feature.get("expr"), row, ref_time)
        except NullValue:
            if feature.get("nullable"):
                out[name] = None
            else:
                fill = feature.get("fill_value", "")
                out[name] = _coerce_fill(fill)
    return out


def _coerce_fill(fill: Any) -> Any:
    if fill is None or fill == "":
        return None
    try:
        return float(fill)
    except (TypeError, ValueError):
        return fill


__all__ = [
    "DATE_FNS",
    "NullValue",
    "TransformError",
    "apply_program",
    "eval_node",
    "parse_time",
]
