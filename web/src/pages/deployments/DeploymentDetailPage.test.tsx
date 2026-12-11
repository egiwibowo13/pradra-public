import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { DeploymentDetailPage } from './DeploymentDetailPage'

const DEP_ID = '00000000-0000-0000-0000-0000000000d1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'

const deployment: components['schemas']['Deployment'] = {
  id: DEP_ID,
  workspace_id: 'ws1',
  capability_id: CAP_ID,
  model_version_id: '00000000-0000-0000-0000-0000000000a1',
  environment: 'production',
  status: 'running',
  endpoint: `/api/v1/predict/${CAP_ID}`,
  runtime_config: {},
  created_at: '2026-07-06T00:00:00Z',
  updated_at: '2026-07-06T00:00:00Z',
}

const historyEvent = {
  id: '00000000-0000-0000-0000-0000000000e9',
  deployment_id: DEP_ID,
  capability_id: CAP_ID,
  status: 'succeeded',
  latency_ms: 12,
  inputs: {},
  outputs: { score: 0.9 },
  created_at: '2026-07-06T01:00:00Z',
}

const page = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function getHandler(path: string): Response {
  if (path === `/api/v1/deployments/${DEP_ID}`) return jsonResponse({ data: deployment })
  if (path === `/api/v1/deployments/${DEP_ID}/health`) {
    return jsonResponse({ data: { healthy: true, status: 'running' } })
  }
  if (path === `/api/v1/deployments/${DEP_ID}/history`) {
    return jsonResponse({ data: [historyEvent], page })
  }
  if (path === `/api/v1/deployments/${DEP_ID}/metrics`) {
    return jsonResponse({
      error: { code: 'MONITORING_UNAVAILABLE', message: 'not configured', request_id: 'req_1' },
    }, 503)
  }
  if (path === `/api/v1/deployments/${DEP_ID}/alerts`) {
    return jsonResponse({
      error: { code: 'MONITORING_UNAVAILABLE', message: 'not configured', request_id: 'req_1' },
    }, 503)
  }
  return jsonResponse({ data: [] })
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/deployments/${DEP_ID}`]}>
        <Routes>
          <Route path="/deployments/:deploymentId" element={<DeploymentDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('DeploymentDetailPage', () => {
  it('shows the endpoint, health, and prediction history', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) =>
        getHandler(new URL((input as Request).url, 'http://localhost').pathname),
      ),
    )
    renderPage()

    expect(await screen.findByText(`/api/v1/predict/${CAP_ID}`)).toBeInTheDocument()
    expect(await screen.findByText(/healthy/)).toBeInTheDocument()
    expect(await screen.findByText('12 ms')).toBeInTheDocument()
  })

  it('runs a prediction from the playground and shows the response + latency', async () => {
    seedAuth()
    const user = userEvent.setup()
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      if (req.method === 'POST' && path === `/api/v1/predict/${CAP_ID}`) {
        return jsonResponse({ data: { capability_id: CAP_ID, outputs: { score: 0.92 } } })
      }
      return getHandler(path)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Run prediction' }))

    // Response panel renders the shaped output and a latency line.
    expect(await screen.findByText(/"score": 0.92/)).toBeInTheDocument()
    expect(screen.getByText(/Latency:/)).toBeInTheDocument()
  })
})
