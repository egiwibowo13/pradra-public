import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '../../test/helpers'
import { MonitoringPage } from './MonitoringPage'

const alert = {
  fingerprint: 'abc123',
  name: 'PredictionHighErrorRate',
  severity: 'critical',
  deployment_id: '00000000-0000-0000-0000-0000000000d1',
  state: 'active',
  summary: 'error rate above threshold',
  starts_at: '2026-07-09T09:50:00Z',
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/monitoring']}>
        <Routes>
          <Route path="/monitoring" element={<MonitoringPage />} />
          <Route path="/deployments/:deploymentId" element={<div>deployment detail page</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MonitoringPage', () => {
  it('lists active alerts and navigates to the deployment on row click', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [alert] })))
    const user = userEvent.setup()
    renderPage()

    expect(await screen.findByText('PredictionHighErrorRate')).toBeInTheDocument()
    expect(screen.getByText('critical')).toBeInTheDocument()

    await user.click(screen.getByText('PredictionHighErrorRate'))
    expect(await screen.findByText('deployment detail page')).toBeInTheDocument()
  })

  it('shows an empty state when there are no active alerts', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [] })))
    renderPage()

    expect(await screen.findByText('No active alerts')).toBeInTheDocument()
  })

  it('shows a not-configured notice on 503', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse(
          { error: { code: 'MONITORING_UNAVAILABLE', message: 'not configured', request_id: 'r1' } },
          503,
        ),
      ),
    )
    renderPage()

    expect(await screen.findByText(/Alerting isn't configured/)).toBeInTheDocument()
  })
})
