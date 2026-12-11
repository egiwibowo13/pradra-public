import { api, errorMessage, type APIErrorDetail } from '../../api/client'
import type { components } from '../../api/schema'

export type Workflow = components['schemas']['Workflow']
export type WorkflowRequest = components['schemas']['WorkflowRequest']
export type WorkflowStatus = components['schemas']['WorkflowStatus']
export type WorkflowVersion = components['schemas']['WorkflowVersion']
export type WorkflowValidationStatus = components['schemas']['WorkflowValidationStatus']
export type WorkflowValidationIssue = components['schemas']['WorkflowValidationIssue']
export type WorkflowDefinition = components['schemas']['WorkflowDefinition']
export type WorkflowStep = components['schemas']['WorkflowStep']
export type WorkflowStepType = components['schemas']['WorkflowStepType']
export type WorkflowOperator = components['schemas']['WorkflowOperator']
export type WorkflowCondition = components['schemas']['WorkflowCondition']
export type WorkflowFieldDecl = components['schemas']['WorkflowFieldDecl']
export type WorkflowTriggerDef = components['schemas']['WorkflowTriggerDef']
export type WorkflowTriggerKind = components['schemas']['WorkflowTriggerKind']
export type WorkflowRun = components['schemas']['WorkflowRun']
export type WorkflowRunStatus = components['schemas']['WorkflowRunStatus']
export type WorkflowStepRun = components['schemas']['WorkflowStepRun']
export type WorkflowStepStatus = components['schemas']['WorkflowStepStatus']

// --- Vocabulary ---------------------------------------------------------------

export const STEP_TYPES: WorkflowStepType[] = [
  'capability',
  'condition',
  'external_action',
  'approval',
  'transform',
]

export const STEP_TYPE_LABELS: Record<WorkflowStepType, string> = {
  capability: 'Capability',
  condition: 'Condition',
  external_action: 'External action',
  approval: 'Approval',
  transform: 'Transform',
}

export const OPERATORS: WorkflowOperator[] = ['==', '!=', '>', '>=', '<', '<=']

// The event names the backend can subscribe a workflow to (P-121). A short
// picker, not a free-form event editor (plan scope: "cukup daftar pilihan").
export const TRIGGER_EVENTS = [
  'batch_prediction.succeeded',
  'drift.succeeded',
  'retraining.succeeded',
] as const

// --- Duration: the API speaks seconds, humans think hours/days (trap #9) -------

export const HOUR = 3600
export const DAY = 86400

export type DurationUnit = 'hours' | 'days'

export function toSeconds(value: number, unit: DurationUnit): number {
  return unit === 'days' ? value * DAY : value * HOUR
}

/** Picks the coarsest unit that divides evenly, so 604800 reads as "7 days". */
export function fromSeconds(seconds: number): { value: number; unit: DurationUnit } {
  if (seconds > 0 && seconds % DAY === 0) return { value: seconds / DAY, unit: 'days' }
  return { value: Math.max(1, Math.round(seconds / HOUR)), unit: 'hours' }
}

export function formatInterval(seconds: number | null | undefined): string {
  if (!seconds || seconds <= 0) return 'Manual only'
  const { value, unit } = fromSeconds(seconds)
  const label = value === 1 ? unit.slice(0, -1) : unit
  return `Every ${value} ${label}`
}

export function formatTTL(seconds: number | null | undefined): string {
  if (!seconds || seconds <= 0) return '—'
  const { value, unit } = fromSeconds(seconds)
  const label = value === 1 ? unit.slice(0, -1) : unit
  return `${value} ${label}`
}

// --- Run polling (identical shape to batch P-110 / retraining P-112 / P-113) --

const RUN_TERMINAL: ReadonlySet<WorkflowRunStatus> = new Set<WorkflowRunStatus>([
  'succeeded',
  'failed',
  'expired',
  'cancelled',
])

export function isRunTerminal(status: WorkflowRunStatus | undefined): boolean {
  return !!status && RUN_TERMINAL.has(status)
}

/**
 * Poll interval for a run. Stops (false) once terminal. A run parked on
 * `awaiting_approval` can sit for a long time (approval TTL is in hours/days),
 * so it polls slowly rather than hammering — a manual approve/refresh drives it
 * forward (trap #3).
 */
export function runPollInterval(status: WorkflowRunStatus | undefined): number | false {
  if (isRunTerminal(status)) return false
  if (status === 'awaiting_approval') return 15000
  return 2500
}

// --- References: $trigger.field / $steps.key.field / literal (trap #8) --------

export function isRef(value: string): boolean {
  return value.startsWith('$')
}

export function triggerRef(field: string): string {
  return `$trigger.${field}`
}

export function stepRef(stepKey: string, field: string): string {
  return `$steps.${stepKey}.${field}`
}

/**
 * References an editor can offer at a step: every declared trigger field plus a
 * `$steps.<key>.` stub for each other step. The backend is the authority on
 * which references actually resolve (it rejects a forward reference at save);
 * this is only an aid to composing them.
 */
export function availableReferences(
  def: { trigger_inputs?: { name?: string }[]; steps?: { key?: string }[] },
  currentStepKey: string,
): { label: string; value: string }[] {
  const refs: { label: string; value: string }[] = []
  for (const f of def.trigger_inputs ?? []) {
    if (f.name) refs.push({ label: `trigger · ${f.name}`, value: triggerRef(f.name) })
  }
  for (const s of def.steps ?? []) {
    if (!s.key || s.key === currentStepKey) continue
    refs.push({ label: `${s.key} · output`, value: `$steps.${s.key}.` })
  }
  return refs
}

// --- Literals (condition/guard right operand is a JSON literal, not a string) -

/** Renders a stored JSON literal for a text field. */
export function literalToString(v: unknown): string {
  if (v === undefined || v === null) return ''
  if (typeof v === 'string') return v
  return JSON.stringify(v)
}

/** Parses a typed literal: a number/boolean/null round-trips; everything else
 *  stays a string (so "high" is text, "5" is the number 5). */
export function parseLiteral(raw: string): unknown {
  const s = raw.trim()
  if (s === '') return ''
  if (s === 'true') return true
  if (s === 'false') return false
  if (s === 'null') return null
  if (/^-?\d+(\.\d+)?$/.test(s)) return Number(s)
  return raw
}

// --- Validation error mapping → step/field (trap #1) --------------------------

export interface MappedValidationErrors {
  // Issues not tied to a specific step (start, step count, cycles, …).
  general: string[]
  // stepKey → field → issue. `field` is the part after "steps.<key>.".
  byStep: Record<string, Record<string, string>>
}

/**
 * Maps a 422's `details[]` (fields addressed "steps.<key>.<field>", per the
 * backend's invalidDefinitionError) back onto the step/field they belong to so
 * the editor can point at the offending row, not just show a global toast.
 */
export function mapValidationErrors(details: APIErrorDetail[] | undefined): MappedValidationErrors {
  const out: MappedValidationErrors = { general: [], byStep: {} }
  for (const d of details ?? []) {
    const field = d.field ?? ''
    const issue = d.issue ?? ''
    if (field.startsWith('steps.')) {
      const rest = field.slice('steps.'.length)
      const dot = rest.indexOf('.')
      const stepKey = dot === -1 ? rest : rest.slice(0, dot)
      const sub = dot === -1 ? '' : rest.slice(dot + 1)
      out.byStep[stepKey] ??= {}
      out.byStep[stepKey][sub] = issue
    } else {
      out.general.push(field ? `${field}: ${issue}` : issue)
    }
  }
  return out
}

/** A version stored `invalid` (or contract drift on trigger) means the workflow
 *  cannot run until it is re-saved. A workflow with no version at all is the same. */
export function isRunnable(workflow: Workflow | undefined): boolean {
  if (!workflow) return false
  if (workflow.status === 'archived') return false
  return workflow.current_version?.validation_status === 'valid'
}

// --- Form model ---------------------------------------------------------------

export interface MappingRow {
  dest: string
  ref: string
}

export interface ConditionForm {
  left: string
  op: WorkflowOperator
  right: string
}

export interface StepForm {
  key: string
  type: WorkflowStepType
  next: string
  // capability / external_action
  capability_id: string
  connector_id: string
  idempotent: boolean
  inputs: MappingRow[]
  // transform
  mapping: MappingRow[]
  // condition
  condition: ConditionForm
  on_true: string
  on_false: string
  // approval
  ttl_value: number
  ttl_unit: DurationUnit
  guard_enabled: boolean
  guard: ConditionForm
}

export interface WorkflowForm {
  name: string
  description: string
  start: string
  steps: StepForm[]
  trigger_inputs: WorkflowFieldDecl[]
  triggers: WorkflowTriggerDef[]
  schedule_enabled: boolean
  interval_value: number
  interval_unit: DurationUnit
}

export function emptyCondition(): ConditionForm {
  return { left: '', op: '==', right: '' }
}

export function newStep(key: string): StepForm {
  return {
    key,
    type: 'capability',
    next: '',
    capability_id: '',
    connector_id: '',
    idempotent: false,
    inputs: [],
    mapping: [],
    condition: emptyCondition(),
    on_true: '',
    on_false: '',
    ttl_value: 1,
    ttl_unit: 'days',
    guard_enabled: false,
    guard: emptyCondition(),
  }
}

export const DEFAULT_FORM: WorkflowForm = {
  name: '',
  description: '',
  start: '',
  steps: [],
  trigger_inputs: [],
  triggers: [{ kind: 'api' }],
  schedule_enabled: false,
  interval_value: 1,
  interval_unit: 'days',
}

// --- Definition ⇄ form --------------------------------------------------------

function rowsToMap(rows: MappingRow[]): Record<string, string> | undefined {
  const m: Record<string, string> = {}
  for (const { dest, ref } of rows) {
    const d = dest.trim()
    if (d) m[d] = ref.trim()
  }
  return Object.keys(m).length > 0 ? m : undefined
}

function mapToRows(m: Record<string, string> | undefined): MappingRow[] {
  return Object.entries(m ?? {}).map(([dest, ref]) => ({ dest, ref }))
}

function conditionToForm(c: WorkflowCondition | undefined): ConditionForm {
  if (!c) return emptyCondition()
  return { left: c.left ?? '', op: (c.op as WorkflowOperator) ?? '==', right: literalToString(c.right) }
}

function formToCondition(c: ConditionForm): WorkflowCondition {
  return { left: c.left.trim(), op: c.op, right: parseLiteral(c.right) }
}

// Builds the API Step from a form step, emitting only the fields the type uses
// so a stray field from a previous type choice never leaks into the definition.
function stepFromForm(s: StepForm): WorkflowStep {
  const step: WorkflowStep = { key: s.key.trim(), type: s.type }
  switch (s.type) {
    case 'capability':
      if (s.capability_id) step.capability_id = s.capability_id
      step.inputs = rowsToMap(s.inputs)
      if (s.next.trim()) step.next = s.next.trim()
      break
    case 'external_action':
      if (s.connector_id) step.connector_id = s.connector_id
      if (s.idempotent) step.idempotent = true
      step.inputs = rowsToMap(s.inputs)
      if (s.next.trim()) step.next = s.next.trim()
      break
    case 'transform':
      step.mapping = rowsToMap(s.mapping)
      if (s.next.trim()) step.next = s.next.trim()
      break
    case 'condition':
      step.condition = formToCondition(s.condition)
      if (s.on_true.trim()) step.on_true = s.on_true.trim()
      if (s.on_false.trim()) step.on_false = s.on_false.trim()
      break
    case 'approval':
      step.ttl_seconds = toSeconds(s.ttl_value, s.ttl_unit)
      if (s.guard_enabled) step.guard = formToCondition(s.guard)
      if (s.next.trim()) step.next = s.next.trim()
      break
  }
  return step
}

function stepToForm(s: WorkflowStep): StepForm {
  const f = newStep(s.key ?? '')
  f.type = s.type
  f.next = s.next ?? ''
  f.capability_id = s.capability_id ?? ''
  f.connector_id = s.connector_id ?? ''
  f.idempotent = s.idempotent ?? false
  f.inputs = mapToRows(s.inputs)
  f.mapping = mapToRows(s.mapping)
  f.condition = conditionToForm(s.condition)
  f.on_true = s.on_true ?? ''
  f.on_false = s.on_false ?? ''
  if (s.ttl_seconds) {
    const { value, unit } = fromSeconds(s.ttl_seconds)
    f.ttl_value = value
    f.ttl_unit = unit
  }
  f.guard_enabled = !!s.guard
  f.guard = conditionToForm(s.guard)
  return f
}

export function toFormValues(w: Workflow): WorkflowForm {
  const def = w.current_version?.definition
  const schedule = w.schedule_interval_seconds
    ? fromSeconds(w.schedule_interval_seconds)
    : { value: DEFAULT_FORM.interval_value, unit: DEFAULT_FORM.interval_unit }
  return {
    name: w.name,
    description: w.description ?? '',
    start: def?.start ?? '',
    steps: (def?.steps ?? []).map(stepToForm),
    trigger_inputs: (def?.trigger_inputs ?? []).map((f) => ({ ...f })),
    triggers: def?.triggers?.length ? def.triggers.map((t) => ({ ...t })) : [{ kind: 'api' }],
    schedule_enabled: w.schedule_enabled,
    interval_value: schedule.value,
    interval_unit: schedule.unit,
  }
}

export function toRequestBody(form: WorkflowForm, workspaceId: string): WorkflowRequest {
  const definition: WorkflowDefinition = {
    start: form.start.trim(),
    steps: form.steps.map(stepFromForm),
  }
  const triggerInputs = form.trigger_inputs
    .filter((f) => f.name.trim())
    .map((f) => ({ name: f.name.trim(), type: f.type?.trim() || undefined, required: f.required || undefined }))
  if (triggerInputs.length > 0) definition.trigger_inputs = triggerInputs
  const triggers = form.triggers.filter((t) => t.kind)
  if (triggers.length > 0) {
    definition.triggers = triggers.map((t) =>
      t.kind === 'event' ? { kind: t.kind, event: t.event } : { kind: t.kind },
    )
  }

  const body: WorkflowRequest = {
    workspace_id: workspaceId,
    name: form.name.trim(),
    definition,
    schedule_enabled: form.schedule_enabled,
  }
  if (form.description.trim()) body.description = form.description.trim()
  // schedule_interval_seconds is only meaningful with an armed schedule.
  if (form.schedule_enabled) {
    body.schedule_interval_seconds = toSeconds(form.interval_value, form.interval_unit)
  }
  return body
}

/** Client-side pre-checks that mirror validateMeta so the operator gets a fast
 *  message before the 422. The DAG itself is the backend's authority. */
export function validateMeta(form: WorkflowForm): string | null {
  if (!form.name.trim()) return 'Name is required.'
  if (form.steps.length === 0) return 'Add at least one step.'
  if (!form.start.trim()) return 'Choose the start step.'
  if (form.schedule_enabled && !(form.interval_value > 0)) {
    return 'Set a positive schedule interval.'
  }
  return null
}

// --- API calls ----------------------------------------------------------------

/** Carries a 422's field-level details so the editor can address them to steps. */
export class WorkflowSaveError extends Error {
  details: APIErrorDetail[]
  constructor(message: string, details: APIErrorDetail[]) {
    super(message)
    this.name = 'WorkflowSaveError'
    this.details = details
  }
}

interface ErrBody {
  error?: { message?: string; details?: APIErrorDetail[] }
}

export async function saveWorkflow(
  form: WorkflowForm,
  workspaceId: string,
  id?: string,
): Promise<Workflow> {
  const body = toRequestBody(form, workspaceId)
  if (id) {
    const { data, error } = await api.PUT('/api/v1/workflows/{id}', {
      params: { path: { id } },
      body,
    })
    if (error || !data) throw saveError(error)
    return data.data
  }
  const { data, error } = await api.POST('/api/v1/workflows', { body })
  if (error || !data) throw saveError(error)
  return data.data
}

function saveError(error: unknown): Error {
  const body = error as ErrBody | undefined
  const details = body?.error?.details ?? []
  const message = body?.error?.message ?? 'Failed to save workflow'
  if (details.length > 0) return new WorkflowSaveError(message, details)
  return new Error(message)
}

export async function fetchWorkflow(id: string): Promise<Workflow> {
  const { data, error } = await api.GET('/api/v1/workflows/{id}', { params: { path: { id } } })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load workflow'))
  return data.data
}

export async function fetchRun(id: string): Promise<WorkflowRun> {
  const { data, error } = await api.GET('/api/v1/workflow-runs/{id}', { params: { path: { id } } })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load run'))
  return data.data
}

export async function triggerRun(id: string, input: Record<string, unknown>): Promise<WorkflowRun> {
  const { data, error } = await api.POST('/api/v1/workflows/{id}/runs', {
    params: { path: { id } },
    body: { input },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to start run'))
  return data.data
}

export async function approveStep(id: string): Promise<WorkflowStepRun> {
  const { data, error } = await api.POST('/api/v1/workflow-step-runs/{id}/approve', {
    params: { path: { id } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to approve step'))
  return data.data
}

export async function rejectStep(id: string, reason: string): Promise<WorkflowStepRun> {
  const { data, error } = await api.POST('/api/v1/workflow-step-runs/{id}/reject', {
    params: { path: { id } },
    body: reason.trim() ? { reason: reason.trim() } : {},
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to reject step'))
  return data.data
}
