# Algorithms (P-042)

The training runtime ships a baseline supervised algorithm set with
hyperparameter schemas, default configs, and `problem_type` mapping.

## Registry

| Algorithm | problem_types | Default params |
| --- | --- | --- |
| `logistic_regression` | classification | `max_iter=1000` |
| `linear_regression` | regression | — |
| `random_forest` | classification, regression | `n_estimators=100, random_state=42` |
| `gradient_boosting` | classification, regression | `random_state=42` |

## problem_type → algorithms

`GET /algorithms?problem_type=classification` → `logistic_regression`,
`random_forest`, `gradient_boosting`.

`GET /algorithms?problem_type=regression` → `linear_regression`,
`random_forest`, `gradient_boosting`.

## Hyperparameter schemas

Schemas are JSON Schema-like dicts (type, minimum, exclusive_minimum, enum,
default) validated on the Python side by `algorithms.validate_params`. The
same shapes can be enforced on the Go control plane before dispatch in a
later hardening pass.

```json
{
  "n_estimators": {"type": "integer", "minimum": 1, "default": 100},
  "max_depth":    {"type": "integer", "minimum": 1},
  "learning_rate":{"type": "number", "exclusive_minimum": 0, "default": 0.1},
  "C":           {"type": "number", "exclusive_minimum": 0, "default": 1.0},
  "max_iter":    {"type": "integer", "minimum": 1, "default": 1000},
  "backend":     {"type": "string", "enum": ["auto","sklearn","xgboost","lightgbm"], "default": "auto"}
}
```

Invalid params (wrong type, below minimum, not in enum) raise `ValueError`
*before* training, surfacing as a `400` from `/train`.

## XGBoost / LightGBM

`gradient_boosting` prefers the configured backend (`auto`/`xgboost`/`lightgbm`)
when the package is installed and silently falls back to sklearn's
`GradientBoosting{Classifier,Regressor}` when it is not. This keeps a minimal
install functional while allowing high-performance backends in production.

## Extending

Register a new algorithm by adding an `AlgorithmSpec` to the registry in
`aiforge_runtime/algorithms.py` with a factory, default params, and a schema.