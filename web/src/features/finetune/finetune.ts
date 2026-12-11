import { api, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'

export type FineTuneConsent = components['schemas']['FineTuneConsent']
export type FineTuneConsentRequest = components['schemas']['FineTuneConsentRequest']
export type FineTuneJob = components['schemas']['FineTuneJob']
export type FineTuneJobRequest = components['schemas']['FineTuneJobRequest']
export type FineTuneJobStatus = components['schemas']['FineTuneJobStatus']
export type FineTunePath = components['schemas']['FineTunePath']
export type ModelAdapterProvider = components['schemas']['ModelAdapterProvider']

export const STATUS_LABELS: Record<FineTuneJobStatus, string> = {
  pending: 'Pending',
  running: 'Running',
  succeeded: 'Succeeded',
  failed: 'Failed',
  cancelled: 'Cancelled',
}

// Providers that require a data-upload consent (the closed ones). The self-hosted
// path never needs consent — its data never leaves the platform.
export const CONSENT_PROVIDERS: ModelAdapterProvider[] = ['anthropic', 'openai']

const TERMINAL: ReadonlySet<FineTuneJobStatus> = new Set<FineTuneJobStatus>([
  'succeeded',
  'failed',
  'cancelled',
])

export function isJobTerminal(status: FineTuneJobStatus): boolean {
  return TERMINAL.has(status)
}

/** Poll while any job is still moving; stop once all are terminal. */
export function listPollInterval(jobs: FineTuneJob[] | undefined): number | false {
  if (!jobs) return false
  return jobs.some((j) => j.status === 'pending' || j.status === 'running') ? 3000 : false
}

// --- API calls ----------------------------------------------------------------

export async function listConsents(orgId: string): Promise<FineTuneConsent[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/finetune/consents', {
    params: { path: { id: orgId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load consents'))
  return data.data
}

export async function grantConsent(
  orgId: string,
  body: FineTuneConsentRequest,
): Promise<FineTuneConsent> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/finetune/consents', {
    params: { path: { id: orgId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to grant consent'))
  return data.data
}

export async function revokeConsent(
  orgId: string,
  provider: ModelAdapterProvider,
): Promise<void> {
  const { error } = await api.DELETE(
    '/api/v1/organizations/{id}/finetune/consents/{provider}',
    { params: { path: { id: orgId, provider } } },
  )
  if (error) throw new Error(errorMessage(error, 'Failed to revoke consent'))
}

export async function listJobs(orgId: string, capabilityId: string): Promise<FineTuneJob[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/finetune/jobs', {
    params: { path: { id: orgId }, query: { capability_id: capabilityId, page_size: 100 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load fine-tune jobs'))
  return data.data
}

export async function submitJob(orgId: string, body: FineTuneJobRequest): Promise<FineTuneJob> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/finetune/jobs', {
    params: { path: { id: orgId } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to submit fine-tune job'))
  return data.data
}
