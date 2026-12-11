import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { useAuthStore } from '../../stores/auth'

export type KnowledgeSource = components['schemas']['KnowledgeSource']
export type KnowledgeSourceRequest = components['schemas']['KnowledgeSourceRequest']
export type KnowledgeSourceStatus = components['schemas']['KnowledgeSourceStatus']
export type PIIFinding = components['schemas']['PIIFinding']
export type RetrievalConfig = components['schemas']['RetrievalConfig']
export type RetrievalBindRequest = components['schemas']['RetrievalBindRequest']

export const STATUS_LABELS: Record<KnowledgeSourceStatus, string> = {
  draft: 'Draft',
  ingesting: 'Ingesting',
  ready: 'Ready',
  flagged: 'Flagged',
  failed: 'Failed',
}

/** File types the ingest endpoint accepts. Anything else is refused with a 422. */
export const ACCEPTED_INGEST_TYPES = '.txt,.md,.csv,.pdf'

/**
 * Why a source is flagged. `flagged` covers two different situations and they
 * need different handling: PII is a human decision to accept, an unreadable PDF
 * is not (acknowledging it would mark garbage as fit to serve).
 */
export function flaggedReason(s: KnowledgeSource): string | null {
  if (s.status !== 'flagged') return null
  if (s.pii_flagged) {
    const found = s.pii_findings?.map((f) => `${f.kind}×${f.count}`).join(', ')
    return found ? `PII detected: ${found}` : 'PII detected'
  }
  return s.last_error || 'Flagged during ingest'
}

/** Only a PII flag can be acknowledged; see flaggedReason. */
export function canAcknowledge(s: KnowledgeSource): boolean {
  return s.status === 'flagged' && !!s.pii_flagged
}

// A source is only usable for retrieval once ingested and any PII flag cleared.
export function isRetrievable(s: KnowledgeSource): boolean {
  return s.status === 'ready' && s.version > 0
}

// --- Ingest polling (same shape as connector/batch/retraining) ----------------

const TERMINAL: ReadonlySet<KnowledgeSourceStatus> = new Set<KnowledgeSourceStatus>([
  'ready',
  'flagged',
  'failed',
])

export function isIngestTerminal(status: KnowledgeSourceStatus): boolean {
  return TERMINAL.has(status)
}

/** Poll while any source is mid-ingest; stop once none are moving. */
export function listPollInterval(sources: KnowledgeSource[] | undefined): number | false {
  if (!sources) return false
  return sources.some((s) => s.status === 'ingesting') ? 3000 : false
}

export function sourcePollInterval(status: KnowledgeSourceStatus | undefined): number | false {
  if (!status || isIngestTerminal(status)) return false
  return 3000
}

// --- API calls ----------------------------------------------------------------

export async function listSources(workspaceId: string): Promise<KnowledgeSource[]> {
  const { data, error } = await api.GET('/api/v1/knowledge-sources', {
    params: { query: { workspace_id: workspaceId, page_size: 100 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load knowledge sources'))
  return data.data
}

export async function createSource(body: KnowledgeSourceRequest): Promise<KnowledgeSource> {
  const { data, error } = await api.POST('/api/v1/knowledge-sources', { body })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to create knowledge source'))
  return data.data
}

export async function ingestSource(id: string, content: string): Promise<KnowledgeSource> {
  const { data, error } = await api.POST('/api/v1/knowledge-sources/{id}/ingest', {
    params: { path: { id } },
    body: { content },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to start ingest'))
  return data.data
}

/**
 * Upload a file to ingest. Multipart is not comfortably typed by openapi-fetch
 * (the generated body is a JSON object with a binary string field), so the
 * FormData is posted directly with the bearer token, as
 * `features/datasets/upload.ts` and `features/batch/submit.ts` already do.
 *
 * The Content-Type header is deliberately NOT set: the browser adds it with the
 * multipart boundary, and setting it by hand omits the boundary.
 *
 * The request carries no object key — the server names the object itself under
 * the workspace's prefix (P-081).
 */
export async function ingestSourceFile(id: string, file: File): Promise<KnowledgeSource> {
  const form = new FormData()
  form.append('file', file)
  const token = useAuthStore.getState().accessToken
  const res = await fetch(`/api/v1/knowledge-sources/${encodeURIComponent(id)}/ingest`, {
    method: 'POST',
    headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    body: form,
  })
  const body = (await res.json().catch(() => null)) as {
    data?: KnowledgeSource
    error?: { message?: string }
  } | null
  if (!res.ok || !body?.data) {
    throw new Error(body?.error?.message || 'Failed to upload file for ingest')
  }
  return body.data
}

export async function acknowledgeSource(id: string): Promise<KnowledgeSource> {
  const { data, error } = await api.POST('/api/v1/knowledge-sources/{id}/acknowledge', {
    params: { path: { id } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to acknowledge'))
  return data.data
}

export async function deleteSource(id: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/knowledge-sources/{id}', {
    params: { path: { id } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete source'))
}

export async function getRetrievalConfig(capabilityId: string): Promise<RetrievalConfig | null> {
  const { data, response } = await api.GET('/api/v1/capabilities/{id}/retrieval', {
    params: { path: { id: capabilityId } },
  })
  if (response?.status === 404) return null // not bound yet — not an error
  if (!data) throw new Error('Failed to load retrieval binding')
  return data.data
}

export async function bindRetrieval(
  capabilityId: string,
  body: RetrievalBindRequest,
): Promise<RetrievalConfig> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/retrieval', {
    params: { path: { id: capabilityId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to bind retrieval'))
  return data.data
}

export async function unbindRetrieval(capabilityId: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/capabilities/{id}/retrieval', {
    params: { path: { id: capabilityId } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to unbind retrieval'))
}
