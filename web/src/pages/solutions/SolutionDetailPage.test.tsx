import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { SolutionDetailPage } from './SolutionDetailPage'

const solution: components['schemas']['Solution'] = {
  id: '00000000-0000-0000-0000-00000000s001',
  workspace_id: '00000000-0000-0000-0000-000000000ws1',
  name: 'Asset Intelligence',
  description: 'Reduce unplanned downtime',
  business_domain: 'Manufacturing',
  status: 'draft',
  metadata: {},
  version: 1,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const capability: components['schemas']['Capability'] = {
  id: '00000000-0000-0000-0000-00000000c001',
  solution_id: solution.id,
  name: 'Predictive Maintenance',
  type: 'classification',
  input_schema: { inputs: [] },
  output_schema: { outputs: [] },
  status: 'draft',
  version: 1,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function renderPage(solutionId = solution.id) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/solutions/${solutionId}`]}>
        <SolutionDetailPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('SolutionDetailPage', () => {
  it('renders the solution and its capabilities', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const url = new URL(req.url, 'http://localhost')
        if (url.pathname.endsWith('/capabilities')) {
          return jsonResponse({ data: [capability], page: pageMeta })
        }
        return jsonResponse({ data: solution })
      }),
    )
    renderPage()

    expect(await screen.findByRole('heading', { name: 'Asset Intelligence' })).toBeInTheDocument()
    expect(screen.getAllByText('draft').length).toBeGreaterThan(0)
    expect(await screen.findByText('Predictive Maintenance')).toBeInTheDocument()
    // draft → Activate is the only lifecycle action available
    expect(screen.getByRole('button', { name: 'Activate' })).toBeInTheDocument()
  })

  it('creates a capability under the solution', async () => {
    seedAuth()
    const user = userEvent.setup()
    const posted: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        if (req.method === 'POST') {
          posted.push(await req.json())
          return jsonResponse({ data: { ...capability, name: 'Failure Prediction' } }, 201)
        }
        const url = new URL(req.url, 'http://localhost')
        if (url.pathname.endsWith('/capabilities')) {
          return jsonResponse({ data: [capability], page: pageMeta })
        }
        return jsonResponse({ data: solution })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Create capability' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText(/Name/), 'Failure Prediction')
    await user.click(within(dialog).getByRole('button', { name: 'Create' }))

    await waitFor(() =>
      expect(posted).toEqual([
        expect.objectContaining({ name: 'Failure Prediction', type: 'classification' }),
      ]),
    )
  })

  it('triggers the activate lifecycle action', async () => {
    seedAuth()
    const user = userEvent.setup()
    const actions: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const url = new URL(req.url, 'http://localhost')
        if (url.pathname.endsWith('/activate')) {
          actions.push('activate')
          return jsonResponse({ data: { ...solution, status: 'active' } })
        }
        if (url.pathname.endsWith('/capabilities')) {
          return jsonResponse({ data: [], page: pageMeta })
        }
        return jsonResponse({ data: solution })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Activate' }))
    await waitFor(() => expect(actions).toEqual(['activate']))
  })
})
