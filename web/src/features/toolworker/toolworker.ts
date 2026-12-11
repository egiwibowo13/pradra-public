import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type ToolWorkerPool = components['schemas']['ToolWorkerPool']
export type ToolWorkerPoolUpsert = components['schemas']['ToolWorkerPoolUpsert']
export type ToolWorkerPoolStatus = components['schemas']['ToolWorkerPoolStatus']
export type ToolWorker = components['schemas']['ToolWorker']

export const POOL_STATUSES: ToolWorkerPoolStatus[] = ['active', 'disabled']

export const POOL_STATUS_LABELS: Record<ToolWorkerPoolStatus, string> = {
  active: 'Active — accepts registrations and dispatches jobs',
  disabled: 'Disabled — a reversible off-switch; tools and grants are kept',
}

export async function listToolWorkerPools(orgId: string): Promise<ToolWorkerPool[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/tool-worker-pools', {
    params: { path: { id: orgId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load worker pools'))
  return data.data ?? []
}

export async function createToolWorkerPool(
  orgId: string,
  body: ToolWorkerPoolUpsert,
): Promise<ToolWorkerPool> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/tool-worker-pools', {
    params: { path: { id: orgId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to create worker pool'))
  return data.data
}

export async function updateToolWorkerPool(
  orgId: string,
  poolId: string,
  body: ToolWorkerPoolUpsert,
): Promise<ToolWorkerPool> {
  const { data, error } = await api.PUT('/api/v1/organizations/{id}/tool-worker-pools/{poolId}', {
    params: { path: { id: orgId, poolId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to update worker pool'))
  return data.data
}

// deleteToolWorkerPool surfaces the server's own refusal text. A pool that
// still has tools bound to it answers 409 with the reason, and that reason is
// what an operator acts on — never replace it with a generic failure message.
export async function deleteToolWorkerPool(orgId: string, poolId: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/organizations/{id}/tool-worker-pools/{poolId}', {
    params: { path: { id: orgId, poolId } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete worker pool'))
}

// listToolWorkers is observability only: a job is claimed by whichever worker
// polls first, never routed to a row here.
export async function listToolWorkers(orgId: string, poolId: string): Promise<ToolWorker[]> {
  const { data, error } = await api.GET(
    '/api/v1/organizations/{id}/tool-worker-pools/{poolId}/workers',
    { params: { path: { id: orgId, poolId } } },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load workers'))
  return data.data ?? []
}

// relativeSeen renders a heartbeat age. It deliberately reports TIME, never a
// derived liveness verdict: a stale `last_seen_at` is not the same thing as a
// dead worker, and nothing is dispatched on the strength of this row.
export function relativeSeen(iso: string, now: number = Date.now()): string {
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return '—'
  const secs = Math.max(0, Math.round((now - then) / 1000))
  if (secs < 60) return `${secs}s ago`
  const mins = Math.round(secs / 60)
  if (mins < 60) return `${mins}m ago`
  const hours = Math.round(mins / 60)
  if (hours < 24) return `${hours}h ago`
  return `${Math.round(hours / 24)}d ago`
}
