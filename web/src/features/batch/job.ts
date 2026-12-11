import { api } from '../../api/client'
import type { components } from '../../api/schema'

export type BatchJob = components['schemas']['BatchPredictionJob']
export type BatchStatus = components['schemas']['BatchPredictionStatus']

export const BATCH_STATUSES: BatchStatus[] = [
  'queued',
  'running',
  'succeeded',
  'failed',
  'cancelled',
]

const TERMINAL: ReadonlySet<BatchStatus> = new Set<BatchStatus>([
  'succeeded',
  'failed',
  'cancelled',
])

export function isTerminal(status: BatchStatus): boolean {
  return TERMINAL.has(status)
}

/** Poll a job while it is still moving; stop once it reaches a terminal state. */
export function pollInterval(status: BatchStatus | undefined): number | false {
  if (!status || isTerminal(status)) return false
  return 3000
}

// A file input's row count is unknown until the worker has read it, so the
// server reports total_rows = 0 until the job finishes. A percentage would sit
// at 0% for the whole run, which reads as "stuck" rather than "unknown" — show
// a running count instead, and only show a fraction when the total is real.
export function progressLabel(job: Pick<BatchJob, 'total_rows' | 'processed_rows'>): string {
  const processed = job.processed_rows.toLocaleString()
  if (job.total_rows > 0) {
    return `${processed} / ${job.total_rows.toLocaleString()} rows`
  }
  return `${processed} rows`
}

/** Percent complete, or null when the total is not yet known. */
export function progressPercent(
  job: Pick<BatchJob, 'total_rows' | 'processed_rows'>,
): number | null {
  if (job.total_rows <= 0) return null
  return Math.min(100, Math.round((job.processed_rows / job.total_rows) * 100))
}

// A succeeded job may still carry failed rows: a record that fails contract
// validation gets an `error` cell in the result file while the rest of its
// chunk is scored (P-081). Surfacing that is the difference between downloading
// a clean file and downloading a half-broken one without noticing.
export function hasRowFailures(job: Pick<BatchJob, 'failed_rows'>): boolean {
  return job.failed_rows > 0
}

// Even a failed job publishes its result file — a job whose every row failed is
// reported `failed`, and the file is where the per-row reasons are. Offer the
// download whenever the server produced one.
export function canDownload(job: Pick<BatchJob, 'status'>): boolean {
  return job.status === 'succeeded' || job.status === 'failed'
}

export function canCancel(job: Pick<BatchJob, 'status'>): boolean {
  return job.status === 'queued' || job.status === 'running'
}

export async function fetchBatchJob(jobId: string): Promise<BatchJob> {
  const { data, error } = await api.GET('/api/v1/batch-predictions/{id}', {
    params: { path: { id: jobId } },
  })
  if (error || !data) throw new Error('Failed to load batch job')
  return data.data
}

/**
 * Ask the API for a presigned link and hand it to the browser.
 *
 * The link's host comes from the server's storage endpoint. Under Docker
 * Compose that is `http://minio:9000` — an internal service name the browser
 * cannot resolve — so a download that 200s here can still fail to open in a
 * dev container. Point AIFORGE_STORAGE_ENDPOINT at a browser-reachable host
 * (e.g. http://localhost:9000) for local development.
 */
export async function fetchDownloadUrl(jobId: string): Promise<string> {
  const { data, error } = await api.GET('/api/v1/batch-predictions/{id}/download', {
    params: { path: { id: jobId } },
  })
  if (error || !data) throw new Error('No result file is available for this job')
  return data.data.url
}
