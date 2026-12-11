import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { ModelsPage } from './ModelsPage'

const model: components['schemas']['Model'] = {
  id: '00000000-0000-0000-0000-0000000000a1',
  workspace_id: 'ws1',
  name: 'churn-classifier',
  version: 3,
  stage: 'candidate',
  experiment_id: '00000000-0000-0000-0000-0000000000e1',
  feature_set_version_id: '00000000-0000-0000-0000-0000000000f1',
  algorithm: 'logistic_regression',
  artifact_ref: 's3://artifacts/churn/3',
  created_at: '2026-07-05T00:00:00Z',
  updated_at: '2026-07-05T00:00:00Z',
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
        <ModelsPage />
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

describe('ModelsPage', () => {
  it('lists registered model versions', async () => {
    seedAuth()
    seedWorkspace()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [model], page })),
    )
    renderPage()

    expect(await screen.findByText('churn-classifier')).toBeInTheDocument()
    expect(screen.getByText('v3')).toBeInTheDocument()
    expect(screen.getByText('logistic_regression')).toBeInTheDocument()
    // Stage badge renders (the same word also appears in the filter dropdown).
    expect(screen.getAllByText('candidate').length).toBeGreaterThan(0)
  })

  it('registers a candidate model from a succeeded experiment', async () => {
    seedAuth()
    seedWorkspace()
    const user = userEvent.setup()
    let postedBody: Record<string, unknown> | null = null
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      if (req.method === 'POST' && path === '/api/v1/models') {
        postedBody = JSON.parse(await req.text()) as Record<string, unknown>
        return jsonResponse({ data: { ...model, name: 'new-model', version: 1 } }, 201)
      }
      if (path === '/api/v1/experiments') {
        return jsonResponse({
          data: [
            {
              id: '00000000-0000-0000-0000-0000000000e1',
              algorithm: 'logistic_regression',
              status: 'succeeded',
              created_at: '2026-07-04T00:00:00Z',
            },
          ],
          page,
        })
      }
      return jsonResponse({ data: [model], page })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Register candidate' }))
    await user.type(screen.getByLabelText(/Name/), 'new-model')
    await selectOption(user, await screen.findByLabelText(/Experiment/), /logistic_regression/)
    await user.click(screen.getByRole('button', { name: 'Register' }))

    await waitFor(() => {
      expect(postedBody).toEqual({
        workspace_id: 'ws1',
        name: 'new-model',
        experiment_id: '00000000-0000-0000-0000-0000000000e1',
      })
    })
  })
})
