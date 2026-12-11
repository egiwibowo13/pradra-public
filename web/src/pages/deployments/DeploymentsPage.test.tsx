import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { DeploymentsPage } from './DeploymentsPage'

const CAP_ID = '00000000-0000-0000-0000-0000000000c1'
const SOL_ID = '00000000-0000-0000-0000-0000000000b1'
const MODEL_ID = '00000000-0000-0000-0000-0000000000a1'

const deployment: components['schemas']['Deployment'] = {
  id: '00000000-0000-0000-0000-0000000000d1',
  workspace_id: 'ws1',
  capability_id: CAP_ID,
  model_version_id: MODEL_ID,
  environment: 'production',
  status: 'running',
  endpoint: `/api/v1/predict/${CAP_ID}`,
  runtime_config: {},
  created_at: '2026-07-06T00:00:00Z',
  updated_at: '2026-07-06T00:00:00Z',
}

const page = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function seedWorkspace() {
  useContextStore.setState({
    organizationId: 'o1',
    organizationName: 'Org',
    workspaceId: 'ws1',
    workspaceName: 'WS',
  })
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <DeploymentsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  useContextStore.setState({
    organizationId: null,
    organizationName: null,
    workspaceId: null,
    workspaceName: null,
  })
  vi.unstubAllGlobals()
})

describe('DeploymentsPage', () => {
  it('lists deployments with status and endpoint', async () => {
    seedAuth()
    seedWorkspace()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [deployment], page })),
    )
    renderPage()

    // Await the row (the endpoint only renders once data loads; "running"
    // also exists as a filter option, so it can't prove the row rendered).
    expect(await screen.findByText(`/api/v1/predict/${CAP_ID}`)).toBeInTheDocument()
    expect(screen.getAllByText('running').length).toBeGreaterThan(0)
  })

  it('creates a deployment from a production model', async () => {
    seedAuth()
    seedWorkspace()
    const user = userEvent.setup()
    let postedBody: Record<string, unknown> | null = null
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      if (req.method === 'POST' && path === '/api/v1/deployments') {
        postedBody = JSON.parse(await req.text()) as Record<string, unknown>
        return jsonResponse({ data: deployment }, 201)
      }
      if (path === '/api/v1/ai-solutions') {
        return jsonResponse({ data: [{ id: SOL_ID, name: 'Fraud' }], page })
      }
      if (path === `/api/v1/ai-solutions/${SOL_ID}/capabilities`) {
        return jsonResponse({ data: [{ id: CAP_ID, name: 'Score' }], page })
      }
      if (path === '/api/v1/models') {
        return jsonResponse({
          data: [{ id: MODEL_ID, name: 'churn', version: 2 }],
          page,
        })
      }
      return jsonResponse({ data: [deployment], page })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'New deployment' }))
    await selectOption(user, await screen.findByLabelText(/Solution/), 'Fraud')
    // Capability options load after a solution is picked.
    await selectOption(user, screen.getByLabelText(/Capability/), 'Score')
    await selectOption(user, await screen.findByLabelText(/Model version/), 'churn v2')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => {
      expect(postedBody).toEqual({
        capability_id: CAP_ID,
        model_version_id: MODEL_ID,
        environment: 'production',
      })
    })
  })
})
