import { api } from '../../api/client'
import type { components } from '../../api/schema'
import { useAuthStore } from '../../stores/auth'

type BatchAccepted = components['schemas']['BatchPredictionAccepted']

// Mirrors the server's inline cap (P-081). Checked here so a 10 001-row paste
// is refused before it is uploaded, with a message that points at the file
// mode, rather than after a round trip.
export const MAX_INLINE_ROWS = 10_000

export const ACCEPTED_EXTENSIONS = ['.csv', '.jsonl'] as const

export function hasAcceptedExtension(filename: string): boolean {
  const lower = filename.toLowerCase()
  return ACCEPTED_EXTENSIONS.some((ext) => lower.endsWith(ext))
}

/** Rows parsed from the inline editor, or a message explaining what is wrong. */
export type ParsedRows =
  { ok: true; rows: Record<string, unknown>[] } | { ok: false; error: string }

// The editor holds a JSON array of records. Anything else — an object, a
// string, an array of scalars — would be rejected by the contract validator
// row by row, which is a confusing way to learn the body was the wrong shape.
export function parseInlineRows(text: string): ParsedRows {
  const trimmed = text.trim()
  if (!trimmed) return { ok: false, error: 'Paste a JSON array of input records.' }

  let value: unknown
  try {
    value = JSON.parse(trimmed)
  } catch {
    return { ok: false, error: 'Not valid JSON.' }
  }
  if (!Array.isArray(value)) {
    return { ok: false, error: 'Expected a JSON array of records, e.g. [{ "age": 30 }].' }
  }
  if (value.length === 0) {
    return { ok: false, error: 'Provide at least one record.' }
  }
  if (value.length > MAX_INLINE_ROWS) {
    return {
      ok: false,
      error: `${value.length.toLocaleString()} records exceeds the inline limit of ${MAX_INLINE_ROWS.toLocaleString()}. Upload a .csv or .jsonl file instead.`,
    }
  }
  const bad = value.findIndex(
    (row) => row === null || typeof row !== 'object' || Array.isArray(row),
  )
  if (bad >= 0) {
    return { ok: false, error: `Record ${bad + 1} is not an object.` }
  }
  return { ok: true, rows: value as Record<string, unknown>[] }
}

export interface SubmitInlineParams {
  capabilityId: string
  workspaceId: string
  rows: Record<string, unknown>[]
}

export async function submitInlineBatch(params: SubmitInlineParams): Promise<BatchAccepted> {
  const { data, error } = await api.POST('/api/v1/predict/{capability}/batch', {
    params: { path: { capability: params.capabilityId } },
    body: { workspace_id: params.workspaceId, inputs: params.rows },
  })
  if (error || !data) {
    throw new Error(errorText(error, 'Failed to submit batch job'))
  }
  return data
}

export interface SubmitUploadParams {
  capabilityId: string
  workspaceId: string
  file: File
  onProgress?: (loaded: number, total: number) => void
}

// Multipart is not comfortably typed by openapi-fetch (the generated body
// shape is a JSON object with a binary string field), so the FormData is
// posted directly with the bearer token, as `features/datasets/upload.ts`
// already does. XHR also gives us upload progress, which matters here: a batch
// input can be hundreds of megabytes.
//
// Note the request carries no object key. The server names the object itself,
// under this workspace's upload prefix — a caller-chosen key would reach across
// tenants in the shared bucket (P-081).
export function submitUploadBatch(params: SubmitUploadParams): Promise<BatchAccepted> {
  return new Promise((resolve, reject) => {
    const form = new FormData()
    form.append('workspace_id', params.workspaceId)
    form.append('file', params.file)

    const xhr = new XMLHttpRequest()
    xhr.open('POST', `/api/v1/predict/${params.capabilityId}/batch`)
    const token = useAuthStore.getState().accessToken
    if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) params.onProgress?.(e.loaded, e.total)
    }
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          resolve(JSON.parse(xhr.responseText) as BatchAccepted)
        } catch {
          reject(new Error('Invalid response from server'))
        }
        return
      }
      let body: unknown
      try {
        body = JSON.parse(xhr.responseText)
      } catch {
        body = undefined
      }
      reject(new Error(errorText(body, 'Upload failed')))
    }
    xhr.onerror = () => reject(new Error('Network error during upload'))
    xhr.send(form)
  })
}

// errorText renders the API error envelope, appending the field-level details
// of a 422 so a contract rejection names the field it tripped on.
function errorText(body: unknown, fallback: string): string {
  const err = (
    body as { error?: { message?: string; details?: { field?: string; issue?: string }[] } }
  )?.error
  if (!err) return fallback
  const details = (err.details ?? [])
    .map((d) => (d.field ? `${d.field}: ${d.issue ?? ''}` : (d.issue ?? '')))
    .filter(Boolean)
  const message = err.message ?? fallback
  return details.length > 0 ? `${message} (${details.join('; ')})` : message
}
