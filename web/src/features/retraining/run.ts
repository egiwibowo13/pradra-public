import type { components } from '../../api/schema'

export type RetrainingRun = components['schemas']['RetrainingRun']
export type RetrainingRunStatus = components['schemas']['RetrainingRunStatus']
export type AcceptanceCheck = components['schemas']['AcceptanceCheck']

/**
 * Statuses the pipeline moves through on its own. Poll only while one of these
 * holds.
 *
 * `awaiting_approval` is deliberately absent: it is *not* terminal, but nothing
 * changes until a human presses a button. Polling it would refetch forever. This
 * is why the predicate can't be copied from BatchSection, which stops only at
 * terminal statuses.
 */
const IN_FLIGHT: ReadonlySet<string> = new Set(['pending', 'training', 'evaluating'])

export function isInFlight(status: RetrainingRunStatus): boolean {
  return IN_FLIGHT.has(status)
}

export function isAwaitingApproval(run: RetrainingRun): boolean {
  return run.status === 'awaiting_approval'
}

/**
 * Poll while any run is still moving; otherwise stop.
 *
 * Array-guarded: this runs inside react-query's refetchInterval, where a throw
 * is not attached to any render and surfaces as an unrelated failure elsewhere.
 */
export function pollInterval(runs: RetrainingRun[] | undefined): number | false {
  if (!Array.isArray(runs)) return false
  if (!runs.some((r) => isInFlight(r.status))) return false
  return 5000
}

/**
 * `rejected` is not `failed`.
 *
 * A rejected candidate lost a gate — acceptance criteria, the comparison against
 * the active model, or the promotion budget — and the active version was left
 * untouched. That is the safety controls working. Painting it red teaches
 * operators that the system is broken every time it protects them. Only a
 * pipeline error is `failed`, and only that is red.
 */
export function isFailure(status: RetrainingRunStatus): boolean {
  return status === 'failed'
}

/** Human-readable explanation of where a run ended up. */
export function outcomeText(run: RetrainingRun): string {
  if (run.status === 'failed') return run.error || 'The retraining pipeline failed.'
  if (run.reason) return run.reason
  switch (run.status) {
    case 'promoted':
      return 'The candidate passed every gate and is now the active version.'
    case 'rejected':
      return 'The candidate lost a gate. The active version was left untouched.'
    case 'awaiting_approval':
      return 'The candidate passed the gate and is waiting for an owner.'
    default:
      return ''
  }
}

/** The failing rules of an acceptance check, for the approval dialog. */
export function failingRules(check: AcceptanceCheck | undefined): string[] {
  return (check?.checks ?? []).filter((c) => !c.passed).map((c) => c.reason ?? c.metric)
}

export function formatRule(rule: NonNullable<AcceptanceCheck['checks']>[number]): string {
  const actual = rule.actual == null ? '—' : String(Number(rule.actual.toFixed(6)))
  return `${rule.metric} ${rule.operator} ${rule.threshold} (actual ${actual})`
}
