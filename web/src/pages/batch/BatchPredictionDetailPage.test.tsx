import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import type { components } from '../../api/schema'
import { BatchPredictionDetailPage } from './BatchPredictionDetailPage'

type BatchJob = components['schemas']['BatchPredictionJob']

const JOB_ID = '00000000-0000-0000-0000-0000000000b1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'
const DEP_ID = '00000000-0000-0000-0000-0000000000d1'

function job(overrides: Partial<BatchJob> = {}): BatchJob {
  return {
    id: JOB_ID,
    workspace_id: '00000000-0000-0000-0000-0000000000w1',
    capability_id: CAP_ID,
    deployment_id: DEP_ID,
    status: 'succeeded',
    input_format: 'jsonl',
    reference_time: '2026-07-10T09:00:00Z',
    total_rows: 100,
    processed_rows: 100,
    failed_rows: 0,
    created_at: '2026-07-10T09:00:00Z',
    updated_at: '2026-07-10T09:05:00Z',
    ...overrides,
  }
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/batch-predictions/${JOB_ID}`]}>
        <Routes>
          <Route path="/batch-predictions/:jobId" element={<BatchPredictionDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubJob(j: BatchJob, extra?: (path: string, req: Request) => Response | undefined) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      const custom = extra?.(path, req)
      if (custom) return custom
      if (path === `/api/v1/batch-predictions/${JOB_ID}`) return jsonResponse({ data: j })
      return jsonResponse({ data: [] })
    }),
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('BatchPredictionDetailPage', () => {
  it('shows status, a progress fraction, and the download action', async () => {
    seedAuth()
    stubJob(job())
    renderPage()

    expect(await screen.findByText('succeeded')).toBeInTheDocument()
    expect(screen.getByText('100 / 100 rows')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Download results' })).toBeInTheDocument()
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '100')
  })

  // total_rows is 0 for a file input until the worker has read it, so a
  // percentage bar would sit at 0% for the whole run.
  it('shows a running count and no progress bar when the total is unknown', async () => {
    seedAuth()
    stubJob(job({ status: 'running', input_format: 'csv', total_rows: 0, processed_rows: 4200 }))
    renderPage()

    expect(await screen.findByText('4,200 rows')).toBeInTheDocument()
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
    expect(screen.getByText(/Total row count is known once/)).toBeInTheDocument()
  })

  // A succeeded job with failed rows is the trap: the result file is half
  // errors, and nothing in the status says so.
  it('warns about failed rows on an otherwise succeeded job', async () => {
    seedAuth()
    stubJob(job({ failed_rows: 3 }))
    renderPage()

    expect(await screen.findByText('succeeded')).toBeInTheDocument()
    expect(screen.getByText(/3 of 100 rows could not be scored/)).toBeInTheDocument()
  })

  it('still offers the download on a failed job, where the errors live', async () => {
    seedAuth()
    stubJob(job({ status: 'failed', failed_rows: 100, error: 'all 100 rows failed' }))
    renderPage()

    expect(await screen.findByText('failed')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent('all 100 rows failed')
    expect(screen.getByRole('button', { name: 'Download results' })).toBeInTheDocument()
  })

  it('hides download and shows cancel while the job is running', async () => {
    seedAuth()
    stubJob(job({ status: 'running' }))
    renderPage()

    expect(await screen.findByText('running')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Download results' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Cancel job' })).toBeInTheDocument()
  })

  it('opens the presigned URL when download is clicked', async () => {
    seedAuth()
    const user = userEvent.setup()
    const open = vi.fn()
    vi.stubGlobal('open', open)
    stubJob(job(), (path) =>
      path === `/api/v1/batch-predictions/${JOB_ID}/download`
        ? jsonResponse({
            data: {
              url: 'https://storage.example/results.csv',
              expires_at: '2026-07-10T09:15:00Z',
            },
          })
        : undefined,
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Download results' }))

    expect(open).toHaveBeenCalledWith(
      'https://storage.example/results.csv',
      '_blank',
      'noopener,noreferrer',
    )
  })

  it('does not cancel until the confirmation dialog is accepted', async () => {
    seedAuth()
    const user = userEvent.setup()
    let cancelCalls = 0
    // The stub carries state: after the cancel POST, the refetch triggered by
    // invalidateQueries must see the new status, as the real API would.
    let current = job({ status: 'running' })
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const path = new URL(req.url, 'http://localhost').pathname
        if (req.method === 'POST' && path === `/api/v1/batch-predictions/${JOB_ID}/cancel`) {
          cancelCalls++
          current = job({ status: 'cancelled' })
          return jsonResponse({ data: current })
        }
        if (path === `/api/v1/batch-predictions/${JOB_ID}`) return jsonResponse({ data: current })
        return jsonResponse({ data: [] })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Cancel job' }))
    // Destructive action: opening the dialog must not fire the request (docs/27).
    expect(await screen.findByText(/stops after the chunk/)).toBeInTheDocument()
    expect(cancelCalls).toBe(0)

    await user.click(screen.getByRole('button', { name: 'Confirm cancel' }))
    expect(await screen.findByText('cancelled')).toBeInTheDocument()
    expect(cancelCalls).toBe(1)
  })

  it('renders an error state when the job cannot be loaded', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ error: { code: 'NOT_FOUND' } }, 404)),
    )
    renderPage()

    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to load batch job.')
  })
})
