import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type Secret = components['schemas']['Secret']
export type SecretType = components['schemas']['SecretType']
export type SecretCreate = components['schemas']['SecretCreate']
export type SecretRotate = components['schemas']['SecretRotate']

export const SECRET_TYPES: SecretType[] = ['llm_api_key', 'db_credential', 's3_credential', 'opaque']

export const TYPE_LABELS: Record<SecretType, string> = {
  llm_api_key: 'LLM API key',
  db_credential: 'Database credential',
  s3_credential: 'S3 / object storage credential',
  opaque: 'Opaque value',
}

// The payload field vocabulary per type (mirrors the backend's requiredFields).
export const PAYLOAD_FIELDS: Record<SecretType, { key: string; label: string; secret: boolean }[]> = {
  llm_api_key: [{ key: 'api_key', label: 'API key', secret: true }],
  db_credential: [
    { key: 'username', label: 'Username', secret: false },
    { key: 'password', label: 'Password', secret: true },
  ],
  s3_credential: [
    { key: 'access_key', label: 'Access key', secret: false },
    { key: 'secret_key', label: 'Secret key', secret: true },
  ],
  opaque: [{ key: 'value', label: 'Value', secret: true }],
}

export function hintSummary(s: Secret): string {
  const parts = Object.entries(s.hint ?? {}).map(([k, v]) => (k === 'last4' ? v : `${k}: ${v}`))
  return parts.length > 0 ? parts.join(' · ') : '—'
}

export async function listSecrets(orgId: string, type?: SecretType): Promise<Secret[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/secrets', {
    params: { path: { id: orgId }, query: { page_size: 100, ...(type ? { type } : {}) } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load secrets'))
  return data.data
}

export async function createSecret(orgId: string, body: SecretCreate): Promise<Secret> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/secrets', {
    params: { path: { id: orgId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to create secret'))
  return data.data
}

export async function renameSecret(orgId: string, id: string, name: string): Promise<Secret> {
  const { data, error } = await api.PATCH('/api/v1/organizations/{id}/secrets/{secretID}', {
    params: { path: { id: orgId, secretID: id } },
    body: { name },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to rename secret'))
  return data.data
}

export async function rotateSecret(orgId: string, id: string, payload: SecretRotate['payload']): Promise<Secret> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/secrets/{secretID}/rotate', {
    params: { path: { id: orgId, secretID: id } },
    body: { payload },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to rotate secret'))
  return data.data
}

export async function deleteSecret(orgId: string, id: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/organizations/{id}/secrets/{secretID}', {
    params: { path: { id: orgId, secretID: id } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete secret'))
}
