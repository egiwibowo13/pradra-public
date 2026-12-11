import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { BatchSection } from './BatchSection'

type BatchJob = components['schemas']['BatchPredictionJob']

const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'

function job(overrides: Partial<BatchJob> = {}): BatchJob {
  return {
    id: '00000000-0000-0000-0000-0000000000b1',
    workspace_id: WS_ID,
    capability_id: CAP_ID,
    deployment_id: '00000000-0000-0000-0000-0000000000d1',
    status: 'succeeded',
    input_format: 'csv',
    reference_time: '2026-07-10T09:00:00Z',
    total_rows: 500,
    processed_rows: 500,
    failed_rows: 0,
    created_at: '2026-07-10T09:00:00Z',
    updated_at: '2026-07-10T09:05:00Z',
    ...overrides,
  }
}

function renderSection() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <BatchSection workspaceId={WS_ID} capabilityId={CAP_ID} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('BatchSection', () => {
  it('lists the capability’s recent jobs and links to the full list', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [job()] })),
    )
    renderSection()

    expect(await screen.findByText('500 / 500 rows')).toBeInTheDocument()
    expect(screen.getByText('succeeded')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'View all batch jobs' })).toHaveAttribute(
      'href',
      '/batch-predictions',
    )
  })

  // Scoped to this deployment's capability, not the whole workspace.
  it('queries only this capability', async () => {
    seedAuth()
    const fetchMock = vi.fn(async (_input: Request | string) => jsonResponse({ data: [] }))
    vi.stubGlobal('fetch', fetchMock)
    renderSection()

    expect(await screen.findByText('No batch jobs yet.')).toBeInTheDocument()
    const url = (fetchMock.mock.calls[0][0] as Request).url
    expect(url).toContain(`capability_id=${CAP_ID}`)
    expect(url).toContain(`workspace_id=${WS_ID}`)
  })

  it('flags failed rows on a succeeded job', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [job({ failed_rows: 4 })] })),
    )
    renderSection()

    expect(await screen.findByText('4 failed')).toBeInTheDocument()
  })

  it('renders an error state when the list cannot be loaded', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ error: { code: 'INTERNAL' } }, 500)),
    )
    renderSection()

    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to load batch jobs.')
  })
})
