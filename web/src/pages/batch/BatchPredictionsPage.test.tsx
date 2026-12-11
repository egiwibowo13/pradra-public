import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { BatchPredictionsPage } from './BatchPredictionsPage'

type BatchJob = components['schemas']['BatchPredictionJob']

const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'

const page = { number: 1, size: 20, total_pages: 1, total_items: 2 }

function job(overrides: Partial<BatchJob> = {}): BatchJob {
  return {
    id: '00000000-0000-0000-0000-0000000000b1',
    workspace_id: WS_ID,
    capability_id: CAP_ID,
    deployment_id: '00000000-0000-0000-0000-0000000000d1',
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
      <MemoryRouter initialEntries={['/batch-predictions']}>
        <Routes>
          <Route path="/batch-predictions" element={<BatchPredictionsPage />} />
          <Route path="/batch-predictions/:jobId" element={<p>job detail</p>} />
          <Route path="/solutions" element={<p>solutions</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
})

afterEach(() => {
  resetAuth()
  useContextStore.setState({ organizationId: null, workspaceId: null })
  vi.unstubAllGlobals()
})

describe('BatchPredictionsPage', () => {
  it('lists jobs with status and row counts', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse({
          data: [
            job(),
            job({
              id: '00000000-0000-0000-0000-0000000000b2',
              status: 'running',
              total_rows: 0,
              processed_rows: 500,
            }),
          ],
          page,
        }),
      ),
    )
    renderPage()

    // Wait on a row cell, not on the status text: "succeeded" also appears as
    // an <option> in the filter, so matching it proves nothing about the table.
    expect(await screen.findByText('100 / 100 rows')).toBeInTheDocument()
    // A file job's total is unknown until it has been read.
    expect(screen.getByText('500 rows')).toBeInTheDocument()

    const table = screen.getByRole('table')
    expect(within(table).getByText('succeeded')).toBeInTheDocument()
    expect(within(table).getByText('running')).toBeInTheDocument()
  })

  it('surfaces failed rows on a succeeded job', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [job({ failed_rows: 7 })], page })),
    )
    renderPage()

    const table = await screen.findByRole('table')
    expect(within(table).getByText('7')).toBeInTheDocument()
  })

  it('renders an empty state', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [], page: { ...page, total_items: 0 } })),
    )
    renderPage()

    expect(await screen.findByText('No batch jobs yet')).toBeInTheDocument()
  })

  it('filters by status', async () => {
    seedAuth()
    const fetchMock = vi.fn(async (_input: Request | string) =>
      jsonResponse({ data: [job()], page }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderPage()

    await screen.findByText('succeeded')
    await selectOption(user, screen.getByLabelText('Status'), 'failed')

    const urls = fetchMock.mock.calls.map(([req]) => (req as Request).url)
    expect(urls.some((u) => u.includes('status=failed'))).toBe(true)
  })

  it('asks for a workspace when none is selected', () => {
    seedAuth()
    useContextStore.setState({ organizationId: null, workspaceId: null })
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [], page })),
    )
    renderPage()

    expect(screen.getByText(/Select an organization and workspace/)).toBeInTheDocument()
  })
})
