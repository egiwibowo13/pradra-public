// Algorithm catalog mirrored from the training runtime registry
// (services/training-runtime/aiforge_runtime/algorithms.py). The API has no
// algorithm listing endpoint, so the FE ships the same names and defaults.

export interface AlgorithmInfo {
  name: string
  problems: Array<'classification' | 'regression'>
  defaults: Record<string, unknown>
  paramHint: string
}

export const ALGORITHMS: AlgorithmInfo[] = [
  {
    name: 'logistic_regression',
    problems: ['classification'],
    defaults: { C: 1.0, max_iter: 1000 },
    paramHint: 'C (number > 0), max_iter (integer ≥ 1)',
  },
  {
    name: 'linear_regression',
    problems: ['regression'],
    defaults: {},
    paramHint: 'no tunable params',
  },
  {
    name: 'random_forest',
    problems: ['classification', 'regression'],
    defaults: { n_estimators: 100, random_state: 42 },
    paramHint: 'n_estimators, max_depth, random_state (integers)',
  },
  {
    name: 'gradient_boosting',
    problems: ['classification', 'regression'],
    defaults: { learning_rate: 0.1, random_state: 42, backend: 'auto' },
    paramHint: 'n_estimators, max_depth, learning_rate, backend (auto|sklearn|xgboost|lightgbm)',
  },
]
