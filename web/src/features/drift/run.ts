import type { components } from '../../api/schema'

export type DriftRun = components['schemas']['DriftRun']
export type FeatureDrift = components['schemas']['FeatureDrift']
export type DriftSeverity = components['schemas']['DriftSeverity']

/**
 * A `skipped` run measured nothing: the window held too few succeeded
 * predictions to compare against the training distribution. Its
 * `dataset_drift_score` is 0 only because the column is NOT NULL DEFAULT 0 —
 * *not* because there is no drift. The backend deliberately deletes the
 * Prometheus gauge for such a run rather than publishing a 0, and the UI has to
 * make the same distinction: rendering 0.00 in green would claim "safe" on no
 * evidence.
 */
export function hasScores(run: DriftRun): boolean {
  return run.status === 'succeeded'
}

/**
 * `prediction_drift_score` is absent when the capability declares no target
 * column, or when too few samples carried a prediction. Absent is not zero.
 */
export function hasModelDrift(run: DriftRun): boolean {
  return hasScores(run) && run.prediction_drift_score != null
}

/**
 * PSI is unbounded — a fully shifted categorical feature scored 26.5 in the
 * P-082 end-to-end run. Never render it as a percentage, a progress bar, or a
 * 0–100 gauge. Four decimals reads the low band (< 0.1) without truncating it
 * to 0.00, while big values stay legible.
 */
export function formatPSI(psi: number): string {
  if (psi >= 100) return psi.toFixed(0)
  if (psi >= 1) return psi.toFixed(2)
  return psi.toFixed(4)
}

/**
 * Severity bands are the conventional PSI reading, matching the Go
 * `severityFor`: low < 0.1 ≤ medium < 0.2 ≤ high.
 *
 * Severity and status are different axes — a run can be `succeeded` and `high`.
 * Never feed a severity into StatusBadge, or vice versa.
 */
export const SEVERITY_CLASSES: Record<DriftSeverity, string> = {
  low: 'bg-success-bg text-success-fg',
  medium: 'bg-warning-bg text-warning-fg',
  high: 'bg-danger-bg text-danger-fg',
}

/** Sorted worst-first: the max PSI is the headline score, so it belongs on top. */
export function sortByDrift(features: FeatureDrift[]): FeatureDrift[] {
  return [...features].sort((a, b) => b.psi - a.psi)
}

/**
 * `dataset_drift_score` is the MAX per-feature PSI, not the mean. Averaging
 * across many stable features hides the one that collapsed, which is the case
 * the alert exists to catch — so the label has to say so, or a reader concludes
 * the opposite of what the number means.
 */
export const DATASET_SCORE_LABEL = 'Worst-feature drift (PSI)'

export function formatWindow(run: DriftRun): string {
  const start = new Date(run.window_start)
  const end = new Date(run.window_end)
  const hours = Math.round((end.getTime() - start.getTime()) / 3_600_000)
  return `${hours}h window`
}

export function formatSamples(n: number): string {
  return `${n.toLocaleString()} prediction${n === 1 ? '' : 's'}`
}

/** Why a run produced no scores, in the operator's language. */
export function skippedReason(run: DriftRun): string {
  return `Not enough evidence: only ${formatSamples(run.sample_count)} in the ${formatWindow(run)}.`
}
