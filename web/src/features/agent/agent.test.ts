import { describe, expect, it } from 'vitest'
import { isRunTerminal, metricValue, runPollInterval, type AgentRun } from './agent'

function run(status: AgentRun['status']): AgentRun {
  return {
    id: 'r',
    org_id: 'o',
    workspace_id: 'w',
    capability_id: 'c',
    status,
    goal: {},
    eval_mode: false,
    turns: 0,
    input_tokens: 0,
    output_tokens: 0,
    cost_usd: 0,
    tool_cost_weight: 0,
    violations: 0,
    created_at: '',
    updated_at: '',
  } as AgentRun
}

describe('agent helpers', () => {
  it('marks only terminal states final', () => {
    expect(isRunTerminal('succeeded')).toBe(true)
    expect(isRunTerminal('failed')).toBe(true)
    expect(isRunTerminal('expired')).toBe(true)
    expect(isRunTerminal('cancelled')).toBe(true)
    expect(isRunTerminal('queued')).toBe(false)
    expect(isRunTerminal('running')).toBe(false)
    expect(isRunTerminal('awaiting_approval')).toBe(false)
  })

  it('polls while a run is still moving, stops once terminal', () => {
    expect(runPollInterval(undefined)).toBe(false)
    expect(runPollInterval(run('succeeded'))).toBe(false)
    expect(runPollInterval(run('running'))).toBe(2000)
    expect(runPollInterval(run('awaiting_approval'))).toBe(2000)
  })

  it('reads a named metric out of an evaluation report', () => {
    expect(metricValue({ metrics: { task_success_rate: 0.8 } }, 'task_success_rate')).toBe(0.8)
    expect(metricValue({ metrics: {} }, 'task_success_rate')).toBeUndefined()
    expect(metricValue(undefined, 'task_success_rate')).toBeUndefined()
  })
})
