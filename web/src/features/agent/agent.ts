import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type AgentConfig = components['schemas']['AgentConfig']
export type AgentConfigUpsert = components['schemas']['AgentConfigUpsert']
export type AgentRun = components['schemas']['AgentRun']
export type AgentRunStatus = components['schemas']['AgentRunStatus']
export type AgentStep = components['schemas']['AgentStep']
export type PendingApproval = components['schemas']['PendingApproval']
export type AgentHealth = components['schemas']['AgentHealth']
export type AgentGoldenSet = components['schemas']['AgentGoldenSet']
export type AgentGoldenSetCreate = components['schemas']['AgentGoldenSetCreate']
export type AgentEvalRun = components['schemas']['AgentEvalRun']

const TERMINAL: ReadonlySet<AgentRunStatus> = new Set<AgentRunStatus>([
  'succeeded',
  'failed',
  'expired',
  'cancelled',
])

export function isRunTerminal(status: AgentRunStatus): boolean {
  return TERMINAL.has(status)
}

/** Poll while the run is still moving; stop once it reaches a terminal state. */
export function runPollInterval(run: AgentRun | undefined): number | false {
  if (!run) return false
  return isRunTerminal(run.status) ? false : 2000
}

// The named metrics an evaluation report carries (P-162), in display order.
export const EVAL_METRIC_KEYS: { key: string; label: string }[] = [
  { key: 'task_success_rate', label: 'Task success rate' },
  { key: 'golden_goal_score', label: 'Golden goal score' },
  { key: 'avg_steps', label: 'Avg. steps' },
  { key: 'avg_cost_usd', label: 'Avg. cost (USD)' },
  { key: 'violation_count', label: 'Violation count' },
]

export function metricValue(report: Record<string, unknown> | undefined, key: string): number | undefined {
  const v = report?.metrics as Record<string, unknown> | undefined
  const n = v?.[key]
  return typeof n === 'number' ? n : undefined
}

// --- API calls ----------------------------------------------------------------

export async function getConfig(capabilityId: string): Promise<AgentConfig> {
  const { data, error } = await api.GET('/api/v1/capabilities/{id}/agent-config', {
    params: { path: { id: capabilityId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load agent config'))
  return data.data
}

export async function saveConfig(capabilityId: string, body: AgentConfigUpsert): Promise<AgentConfig> {
  const { data, error } = await api.PUT('/api/v1/capabilities/{id}/agent-config', {
    params: { path: { id: capabilityId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to save agent config'))
  return data.data
}

export async function activateAgent(capabilityId: string): Promise<AgentConfig> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/agent-config/activate', {
    params: { path: { id: capabilityId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to activate agent'))
  return data.data
}

export async function deactivateAgent(capabilityId: string): Promise<AgentConfig> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/agent-config/deactivate', {
    params: { path: { id: capabilityId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to deactivate agent'))
  return data.data
}

export async function listRuns(capabilityId: string): Promise<AgentRun[]> {
  const { data, error } = await api.GET('/api/v1/capabilities/{id}/agent-runs', {
    params: { path: { id: capabilityId }, query: { page_size: 50 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load agent runs'))
  return data.data ?? []
}

export async function triggerRun(capabilityId: string, goal: Record<string, unknown>): Promise<AgentRun> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/agent-runs', {
    params: { path: { id: capabilityId } },
    body: { goal },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to trigger agent run'))
  return data.data
}

export async function getRun(runId: string): Promise<AgentRun> {
  const { data, error } = await api.GET('/api/v1/agent-runs/{id}', {
    params: { path: { id: runId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load agent run'))
  return data.data
}

export async function approveStep(stepId: string): Promise<AgentStep> {
  const { data, error } = await api.POST('/api/v1/agent-steps/{id}/approve', {
    params: { path: { id: stepId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to approve step'))
  return data.data
}

export async function rejectStep(stepId: string, reason?: string): Promise<AgentStep> {
  const { data, error } = await api.POST('/api/v1/agent-steps/{id}/reject', {
    params: { path: { id: stepId } },
    body: reason ? { reason } : undefined,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to reject step'))
  return data.data
}

export async function listPendingApprovals(workspaceId: string): Promise<PendingApproval[]> {
  const { data, error } = await api.GET('/api/v1/agent-approvals', {
    params: { query: { workspace_id: workspaceId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load pending approvals'))
  return data.data ?? []
}

export async function getHealth(capabilityId: string, windowHours = 24): Promise<AgentHealth> {
  const { data, error } = await api.GET('/api/v1/capabilities/{id}/agent-health', {
    params: { path: { id: capabilityId }, query: { window_hours: windowHours } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load agent health'))
  return data.data
}

export async function listGoldenSets(capabilityId: string): Promise<AgentGoldenSet[]> {
  const { data, error } = await api.GET('/api/v1/capabilities/{id}/agent-golden-sets', {
    params: { path: { id: capabilityId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load golden goal sets'))
  return data.data ?? []
}

export async function createGoldenSet(
  capabilityId: string,
  body: AgentGoldenSetCreate,
): Promise<AgentGoldenSet> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/agent-golden-sets', {
    params: { path: { id: capabilityId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to create golden goal set'))
  return data.data
}

export async function activateGoldenSet(capabilityId: string, version: number): Promise<AgentGoldenSet> {
  const { data, error } = await api.POST(
    '/api/v1/capabilities/{id}/agent-golden-sets/{version}/activate',
    { params: { path: { id: capabilityId, version } } },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to activate golden goal set'))
  return data.data
}

export async function listEvalRuns(capabilityId: string): Promise<AgentEvalRun[]> {
  const { data, error } = await api.GET('/api/v1/capabilities/{id}/agent-evaluations', {
    params: { path: { id: capabilityId }, query: { page_size: 50 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load evaluation runs'))
  return data.data ?? []
}

export async function runEvaluation(capabilityId: string): Promise<AgentEvalRun> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/agent-evaluations', {
    params: { path: { id: capabilityId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to run evaluation'))
  return data.data
}
