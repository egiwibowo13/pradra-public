import { describe, expect, it } from 'vitest'
import {
  DEFAULT_FORM,
  availableReferences,
  formatInterval,
  formatTTL,
  fromSeconds,
  isRunTerminal,
  isRunnable,
  literalToString,
  mapValidationErrors,
  newStep,
  parseLiteral,
  runPollInterval,
  toRequestBody,
  toSeconds,
  validateMeta,
  type StepForm,
  type Workflow,
  type WorkflowForm,
} from './workflow'

function form(over: Partial<WorkflowForm> = {}): WorkflowForm {
  return { ...DEFAULT_FORM, name: 'WF', ...over }
}

function step(over: Partial<StepForm> = {}): StepForm {
  return { ...newStep('s'), ...over }
}

describe('duration conversion', () => {
  it('sends "7 days" as 604800 seconds (interval + TTL)', () => {
    expect(toSeconds(7, 'days')).toBe(604800)
    expect(fromSeconds(604800)).toEqual({ value: 7, unit: 'days' })
  })

  it('keeps hours when they do not divide into whole days', () => {
    expect(toSeconds(6, 'hours')).toBe(21600)
    expect(fromSeconds(21600)).toEqual({ value: 6, unit: 'hours' })
  })

  it('formats manual vs scheduled', () => {
    expect(formatInterval(0)).toBe('Manual only')
    expect(formatInterval(86400)).toBe('Every 1 day')
    expect(formatTTL(604800)).toBe('7 days')
    expect(formatTTL(0)).toBe('—')
  })
})

describe('run polling', () => {
  it('stops at terminal statuses', () => {
    for (const s of ['succeeded', 'failed', 'expired', 'cancelled'] as const) {
      expect(isRunTerminal(s)).toBe(true)
      expect(runPollInterval(s)).toBe(false)
    }
  })

  it('keeps polling while moving, slowly while parked', () => {
    expect(runPollInterval('queued')).toBe(2500)
    expect(runPollInterval('running')).toBe(2500)
    expect(runPollInterval('awaiting_approval')).toBe(15000)
  })
})

describe('literals', () => {
  it('parses numbers/booleans/null but keeps text as string', () => {
    expect(parseLiteral('5')).toBe(5)
    expect(parseLiteral('3.14')).toBe(3.14)
    expect(parseLiteral('true')).toBe(true)
    expect(parseLiteral('null')).toBe(null)
    expect(parseLiteral('high')).toBe('high')
    expect(parseLiteral('')).toBe('')
  })

  it('round-trips for display', () => {
    expect(literalToString(5)).toBe('5')
    expect(literalToString('high')).toBe('high')
    expect(literalToString(null)).toBe('')
  })
})

describe('validation error mapping', () => {
  it('addresses steps.<key>.<field> to the step, others to general', () => {
    const mapped = mapValidationErrors([
      { field: 'steps.score.inputs.temp', issue: 'required contract input "temp" is not mapped' },
      { field: 'steps.gate.ttl_seconds', issue: 'needs a positive ttl_seconds' },
      { field: 'start', issue: 'start references a step that is not defined' },
    ])
    expect(mapped.byStep.score['inputs.temp']).toContain('not mapped')
    expect(mapped.byStep.gate['ttl_seconds']).toContain('ttl_seconds')
    expect(mapped.general).toEqual(['start: start references a step that is not defined'])
  })
})

describe('toRequestBody', () => {
  it('emits "7 days" schedule as seconds only when armed', () => {
    const body = toRequestBody(
      form({
        start: 's',
        steps: [step({ type: 'approval', ttl_value: 7, ttl_unit: 'days' })],
        schedule_enabled: true,
        interval_value: 7,
        interval_unit: 'days',
      }),
      'ws-1',
    )
    expect(body.schedule_interval_seconds).toBe(604800)
    expect(body.definition.steps[0].ttl_seconds).toBe(604800)
  })

  it('omits schedule_interval_seconds when the schedule is off', () => {
    const body = toRequestBody(form({ start: 's', steps: [step()], schedule_enabled: false }), 'ws-1')
    expect(body.schedule_interval_seconds).toBeUndefined()
    expect(body.schedule_enabled).toBe(false)
  })

  it('emits only the fields a step type uses', () => {
    // A step configured as capability then switched to condition must not leak
    // its capability_id / inputs into the saved definition.
    const s = step({
      type: 'condition',
      capability_id: 'cap-1',
      inputs: [{ dest: 'temp', ref: '$trigger.t' }],
      condition: { left: '$steps.a.score', op: '>', right: '0.5' },
      on_true: 'yes',
      on_false: 'no',
    })
    const body = toRequestBody(form({ start: 's', steps: [s] }), 'ws-1')
    const out = body.definition.steps[0]
    expect(out.capability_id).toBeUndefined()
    expect(out.inputs).toBeUndefined()
    expect(out.condition).toEqual({ left: '$steps.a.score', op: '>', right: 0.5 })
    expect(out.on_true).toBe('yes')
    expect(out.on_false).toBe('no')
  })

  it('an external action carries only a connector, never a credential field', () => {
    const s = step({ type: 'external_action', connector_id: 'conn-1', idempotent: true })
    const body = toRequestBody(form({ start: 's', steps: [s] }), 'ws-1')
    const out = body.definition.steps[0]
    expect(out.connector_id).toBe('conn-1')
    expect(out.idempotent).toBe(true)
    // No password/token/secret keys exist on the step schema at all.
    expect(Object.keys(out)).not.toContain('secret')
  })
})

describe('isRunnable', () => {
  const base: Workflow = {
    id: 'w', workspace_id: 'ws', name: 'W', status: 'active',
    schedule_enabled: false, created_at: '', updated_at: '',
  } as Workflow

  it('needs a valid current version', () => {
    expect(isRunnable(undefined)).toBe(false)
    expect(isRunnable({ ...base })).toBe(false)
    expect(
      isRunnable({ ...base, current_version: { validation_status: 'invalid' } as Workflow['current_version'] }),
    ).toBe(false)
    expect(
      isRunnable({ ...base, current_version: { validation_status: 'valid' } as Workflow['current_version'] }),
    ).toBe(true)
  })

  it('an archived workflow is never runnable even with a valid version', () => {
    expect(
      isRunnable({
        ...base,
        status: 'archived',
        current_version: { validation_status: 'valid' } as Workflow['current_version'],
      }),
    ).toBe(false)
  })
})

describe('availableReferences', () => {
  it('offers trigger fields and other steps, never the current step itself', () => {
    const refs = availableReferences(
      {
        trigger_inputs: [{ name: 'asset_id' }],
        steps: [{ key: 'score' }, { key: 'gate' }],
      },
      'gate',
    )
    expect(refs.map((r) => r.value)).toEqual(['$trigger.asset_id', '$steps.score.'])
  })
})

describe('validateMeta', () => {
  it('requires name, a step, and a start', () => {
    expect(validateMeta(form({ name: '' }))).toMatch(/name/i)
    expect(validateMeta(form({ steps: [] }))).toMatch(/step/i)
    expect(validateMeta(form({ steps: [step()], start: '' }))).toMatch(/start/i)
    expect(validateMeta(form({ steps: [step()], start: 's' }))).toBeNull()
  })
})
