import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type Plugin = components['schemas']['Plugin']
export type PluginVersion = components['schemas']['PluginVersion']
export type PluginType = components['schemas']['PluginType']
export type PluginStatus = components['schemas']['PluginStatus']
export type PluginManifest = components['schemas']['PluginManifest']
export type PluginGrant = components['schemas']['PluginGrant']
export type PluginRegister = components['schemas']['PluginRegister']
export type PluginVersionCreate = components['schemas']['PluginVersionCreate']

export const PLUGIN_TYPES: PluginType[] = ['algorithm', 'connector', 'metric', 'transform']

export const TYPE_LABELS: Record<PluginType, string> = {
  algorithm: 'Algorithm',
  connector: 'Connector',
  metric: 'Metric',
  transform: 'Transform',
}

export const TYPE_HELP: Record<PluginType, string> = {
  algorithm: 'A training runtime alternative — trains a model, serves predictions.',
  connector: 'A dataset source — extracts rows to CSV/JSONL. May declare network egress.',
  metric: 'An evaluation metric — scores predictions + labels into named numbers appended to the report.',
  transform: 'A feature transform — batch-transforms a column frame out-of-process.',
}

// The current interface version the platform expects for a type (mirrors the
// backend's interfaceVersions N/N-1 whitelist — the current is offered as the
// default when adding a version).
export function currentInterface(type: PluginType): string {
  return `${type}/v1`
}

// canValidate/canEnable mirror the server lifecycle (plugin.Status): a version
// can be validated from Submitted, enabled from Validated. Used to gate the
// action buttons so a user isn't offered a transition the API will refuse.
export function canValidate(status: PluginStatus): boolean {
  return status === 'submitted'
}
export function canEnable(status: PluginStatus): boolean {
  return status === 'validated'
}

// The lifecycle transitions offered at the PLUGIN level (deprecate / disable /
// re-enable), given the current plugin status.
export function pluginTransitions(status: PluginStatus): PluginStatus[] {
  switch (status) {
    case 'enabled':
      return ['deprecated', 'disabled']
    case 'deprecated':
      return ['enabled', 'disabled']
    case 'disabled':
      return [] // re-enable goes through re-validating a version
    default:
      return ['disabled']
  }
}

// A short "image_ref@digest" summary — the digest is the immutable identity, so
// show a truncated form.
export function digestShort(digest: string): string {
  const hex = digest.replace(/^sha256:/, '')
  return hex.length > 12 ? `sha256:${hex.slice(0, 12)}…` : digest
}

export async function listPlugins(orgId: string, type?: PluginType): Promise<Plugin[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/plugins', {
    params: { path: { id: orgId }, query: type ? { type } : {} },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load plugins'))
  return data.data
}

export async function getPlugin(orgId: string, pluginId: string): Promise<Plugin> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/plugins/{pluginID}', {
    params: { path: { id: orgId, pluginID: pluginId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load plugin'))
  return data.data
}

export async function registerPlugin(orgId: string, body: PluginRegister): Promise<Plugin> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/plugins', {
    params: { path: { id: orgId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to register plugin'))
  return data.data
}

export async function deletePlugin(orgId: string, pluginId: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/organizations/{id}/plugins/{pluginID}', {
    params: { path: { id: orgId, pluginID: pluginId } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete plugin'))
}

export async function setPluginStatus(
  orgId: string,
  pluginId: string,
  status: PluginStatus,
): Promise<Plugin> {
  const { data, error } = await api.PATCH('/api/v1/organizations/{id}/plugins/{pluginID}/status', {
    params: { path: { id: orgId, pluginID: pluginId } },
    body: { status },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to change status'))
  return data.data
}

export async function addPluginVersion(
  orgId: string,
  pluginId: string,
  body: PluginVersionCreate,
): Promise<PluginVersion> {
  const { data, error } = await api.POST(
    '/api/v1/organizations/{id}/plugins/{pluginID}/versions',
    { params: { path: { id: orgId, pluginID: pluginId } }, body },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to add version'))
  return data.data
}

export async function validatePluginVersion(
  orgId: string,
  pluginId: string,
  versionId: string,
): Promise<PluginVersion> {
  const { data, error } = await api.POST(
    '/api/v1/organizations/{id}/plugins/{pluginID}/versions/{versionID}/validate',
    { params: { path: { id: orgId, pluginID: pluginId, versionID: versionId } } },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to validate version'))
  return data.data
}

export async function enablePluginVersion(
  orgId: string,
  pluginId: string,
  versionId: string,
): Promise<PluginVersion> {
  const { data, error } = await api.POST(
    '/api/v1/organizations/{id}/plugins/{pluginID}/versions/{versionID}/enable',
    { params: { path: { id: orgId, pluginID: pluginId, versionID: versionId } } },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to enable version'))
  return data.data
}

export async function listPluginGrants(orgId: string, pluginId: string): Promise<PluginGrant[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/plugins/{pluginID}/grants', {
    params: { path: { id: orgId, pluginID: pluginId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load grants'))
  return data.data
}

export async function grantPlugin(
  orgId: string,
  pluginId: string,
  workspaceId: string,
): Promise<PluginGrant> {
  const { data, error } = await api.POST(
    '/api/v1/organizations/{id}/plugins/{pluginID}/grants',
    { params: { path: { id: orgId, pluginID: pluginId } }, body: { workspace_id: workspaceId } },
  )
  if (error || !data) throw new Error(errorMessage(error, 'Failed to grant plugin'))
  return data.data
}

export async function revokePlugin(
  orgId: string,
  pluginId: string,
  workspaceId: string,
): Promise<void> {
  const { error } = await api.DELETE(
    '/api/v1/organizations/{id}/plugins/{pluginID}/grants/{workspaceID}',
    { params: { path: { id: orgId, pluginID: pluginId, workspaceID: workspaceId } } },
  )
  if (error) throw new Error(errorMessage(error, 'Failed to revoke grant'))
}

// certifyPlugin flips the cross-tenant certified flag — platform_admin only.
// The API answers 403 for a non-platform admin; the button is shown but the
// error surfaces cleanly (same posture as the Subscription plans page).
export async function certifyPlugin(
  orgId: string,
  pluginId: string,
  certified: boolean,
): Promise<Plugin> {
  const { data, error } = await api.PUT('/api/v1/organizations/{id}/plugins/{pluginID}/certify', {
    params: { path: { id: orgId, pluginID: pluginId } },
    body: { certified },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to certify plugin'))
  return data.data
}

export interface WorkspaceOption {
  id: string
  name: string
}

// listWorkspaces powers the grant workspace picker (org-scoped).
export async function listWorkspaces(orgId: string): Promise<WorkspaceOption[]> {
  const { data, error } = await api.GET('/api/v1/workspaces', {
    params: { query: { organization_id: orgId, page: 1, page_size: 100 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load workspaces'))
  return data.data.map((w) => ({ id: w.id, name: w.name }))
}
