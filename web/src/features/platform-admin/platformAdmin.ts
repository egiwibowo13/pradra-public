import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type User = components['schemas']['User']
export type UserList = components['schemas']['UserList']
export type PlatformOverview = components['schemas']['PlatformOverview']

export type UserStatus = components['schemas']['UserStatus']
export type UserType = components['schemas']['UserType']

export interface ListUsersParams {
  page?: number
  pageSize?: number
  status?: UserStatus | ''
  type?: UserType | ''
  q?: string
  orgId?: string
}

export async function listUsers(params: ListUsersParams = {}): Promise<UserList> {
  const { data, error } = await api.GET('/api/v1/users', {
    params: {
      query: {
        page: params.page,
        page_size: params.pageSize,
        // Empty filters are omitted so the backend sees no filter, not "".
        status: params.status || undefined,
        type: params.type || undefined,
        q: params.q || undefined,
        org_id: params.orgId || undefined,
      },
    },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load users'))
  return data
}

export async function suspendUser(userID: string): Promise<User> {
  const { data, error } = await api.POST('/api/v1/users/{userID}/suspend', {
    params: { path: { userID } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to suspend user'))
  return data.data
}

export async function deactivateUser(userID: string): Promise<User> {
  const { data, error } = await api.POST('/api/v1/users/{userID}/deactivate', {
    params: { path: { userID } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to deactivate user'))
  return data.data
}

export async function reactivateUser(userID: string): Promise<User> {
  const { data, error } = await api.POST('/api/v1/users/{userID}/reactivate', {
    params: { path: { userID } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to reactivate user'))
  return data.data
}

// availableActions returns the lifecycle actions offered for a user's current
// status: an active account can be suspended or deactivated; anything else can
// only be reactivated. Mirrors the backend's legal transitions (P-193).
export function availableActions(status: string): ('suspend' | 'deactivate' | 'reactivate')[] {
  return status === 'active' ? ['suspend', 'deactivate'] : ['reactivate']
}

// countTotal sums a status→count map (overview card totals).
export function countTotal(counts: Record<string, number>): number {
  return Object.values(counts).reduce((sum, n) => sum + n, 0)
}

export async function getPlatformOverview(): Promise<PlatformOverview> {
  const { data, error } = await api.GET('/api/v1/admin/overview')
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load overview'))
  return data.data
}
