import { z } from 'zod'
import type { components } from '../../api/schema'

export type RetrainingPolicy = components['schemas']['RetrainingPolicy']
export type RetrainingPolicyRequest = components['schemas']['RetrainingPolicyRequest']
export type ApprovalMode = components['schemas']['RetrainingApprovalMode']

/**
 * The backend floors any cooldown at 60s. A zero cooldown lets a flapping drift
 * score retrain in a loop, spending compute and republishing production models
 * until someone notices — so this is validated here, and the server's 422 is
 * only a safety net.
 */
export const MIN_INTERVAL_SECONDS = 60

export const HOUR = 3600
export const DAY = 86400

/** Durations cross the API as seconds; humans think in hours and days. */
export function toSeconds(value: number, unit: 'hours' | 'days'): number {
  return unit === 'days' ? value * DAY : value * HOUR
}

/** Picks the coarsest unit that divides evenly, so 604800 reads as "7 days". */
export function fromSeconds(seconds: number): { value: number; unit: 'hours' | 'days' } {
  if (seconds % DAY === 0) return { value: seconds / DAY, unit: 'days' }
  return { value: Math.round(seconds / HOUR), unit: 'hours' }
}

export function formatDuration(seconds: number): string {
  const { value, unit } = fromSeconds(seconds)
  const label = value === 1 ? unit.slice(0, -1) : unit
  return `${value} ${label}`
}

const COOLDOWN_MESSAGE =
  'Cooldown must be at least 1 hour: a shorter one lets a noisy trigger retrain in a loop'
const SCHEDULE_MESSAGE = 'A scheduled retrain needs an interval of at least 1 hour'

// The messages live on `.positive()`, not only in the superRefine below. Zod
// skips refinements once the base type check fails, so a superRefine-only
// message would never be seen for the value that most needs it: 0. The smallest
// unit the form offers is hours, so a non-positive number is in fact the only
// way to breach the 60s floor — the refinement stays as a backstop for the day
// a "minutes" unit is added.
export const policySchema = z
  .object({
    enabled: z.boolean(),
    schedule_enabled: z.boolean(),
    schedule_value: z.coerce.number().int().positive(SCHEDULE_MESSAGE),
    schedule_unit: z.enum(['hours', 'days']),
    drift_enabled: z.boolean(),
    drift_threshold: z.coerce.number().gt(0, 'Must be greater than 0'),
    min_interval_value: z.coerce.number().int().positive(COOLDOWN_MESSAGE),
    min_interval_unit: z.enum(['hours', 'days']),
    max_auto_promotions: z.coerce.number().int().min(0, 'Must not be negative'),
    approval_mode: z.enum(['automatic', 'approval_required']),
  })
  .superRefine((v, ctx) => {
    if (toSeconds(v.min_interval_value, v.min_interval_unit) < MIN_INTERVAL_SECONDS) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['min_interval_value'],
        message: COOLDOWN_MESSAGE,
      })
    }
    // An armed schedule with no interval is incoherent, and the server rejects it.
    if (v.schedule_enabled && toSeconds(v.schedule_value, v.schedule_unit) < MIN_INTERVAL_SECONDS) {
      ctx.addIssue({
        code: z.ZodIssueCode.custom,
        path: ['schedule_value'],
        message: SCHEDULE_MESSAGE,
      })
    }
  })

export type PolicyForm = z.infer<typeof policySchema>

export const DEFAULT_POLICY_FORM: PolicyForm = {
  enabled: false,
  schedule_enabled: false,
  schedule_value: 7,
  schedule_unit: 'days',
  drift_enabled: false,
  drift_threshold: 0.25,
  min_interval_value: 1,
  min_interval_unit: 'days',
  max_auto_promotions: 2,
  approval_mode: 'approval_required',
}

export function toFormValues(policy: RetrainingPolicy): PolicyForm {
  const schedule = policy.schedule_interval_seconds
    ? fromSeconds(policy.schedule_interval_seconds)
    : { value: DEFAULT_POLICY_FORM.schedule_value, unit: DEFAULT_POLICY_FORM.schedule_unit }
  const cooldown = fromSeconds(policy.min_interval_seconds)
  return {
    enabled: policy.enabled,
    schedule_enabled: policy.schedule_enabled,
    schedule_value: schedule.value,
    schedule_unit: schedule.unit,
    drift_enabled: policy.drift_enabled,
    drift_threshold: policy.drift_threshold,
    min_interval_value: cooldown.value,
    min_interval_unit: cooldown.unit,
    max_auto_promotions: policy.max_auto_promotions,
    approval_mode: policy.approval_mode,
  }
}

/**
 * Builds the PUT body.
 *
 * `max_auto_promotions: 0` means "never auto-promote" and MUST be sent. The
 * backend's Normalize() reads an *absent* field as "use the default of 2" — this
 * was a real bug there, fixed by making the field a pointer. Dropping a falsy 0
 * here would resurrect it from the client side: a capability the operator
 * disarmed would quietly auto-promote twice a day.
 *
 * `schedule_interval_seconds` is only sent when the schedule is armed; the
 * server stores NULL otherwise.
 */
export function toRequestBody(values: PolicyForm, workspaceId: string): RetrainingPolicyRequest {
  const body: RetrainingPolicyRequest = {
    workspace_id: workspaceId,
    enabled: values.enabled,
    schedule_enabled: values.schedule_enabled,
    drift_enabled: values.drift_enabled,
    drift_threshold: values.drift_threshold,
    min_interval_seconds: toSeconds(values.min_interval_value, values.min_interval_unit),
    max_auto_promotions: values.max_auto_promotions,
    approval_mode: values.approval_mode,
  }
  if (values.schedule_enabled) {
    body.schedule_interval_seconds = toSeconds(values.schedule_value, values.schedule_unit)
  }
  return body
}

/**
 * A zero budget cannot auto-promote even when approval_mode is `automatic`: the
 * backend gate parks the candidate because used(0) >= max(0). Say so, rather
 * than letting the two fields silently contradict each other on screen.
 */
export function budgetDisarmsAutomation(values: PolicyForm): boolean {
  return values.approval_mode === 'automatic' && values.max_auto_promotions === 0
}
