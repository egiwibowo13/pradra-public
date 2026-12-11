import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse } from '../../test/helpers'
import { MonitoringSection } from './MonitoringSection'

const DEP_ID = '00000000-0000-0000-0000-0000000000d1'

const metrics = {
  deployment_id: DEP_ID,
  window: '1h0m0s',
  request_rate: 4.2,
  error_rate: 0.015,
  latency_p50_ms: 42,
  latency_p95_ms: 120,
  latency_p99_ms: 250,
  series: [
    { timestamp: '2026-07-09T10:00:00Z', request_rate: 4, error_rate: 0.01, latency_p95_ms: 110 },
    { timestamp: '2026-07-09T10:00:30Z', request_rate: 4.2, error_rate: 0.015, latency_p95_ms: 120 },
  ],
  grafana_url: 'http://grafana.local/d/aiforge-prediction-ops?var-deployment=' + DEP_ID,
}

const alert = {
  fingerprint: 'abc123',
  name: 'PredictionHighErrorRate',
  severity: 'critical',
  deployment_id: DEP_ID,
  state: 'active',
  summary: 'error rate above threshold',
  starts_at: '2026-07-09T09:50:00Z',
}

function renderSection() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MonitoringSection deploymentId={DEP_ID} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MonitoringSection', () => {
  it('renders stat tiles, chart data, the Grafana link, and active alerts', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const path = new URL((input as Request).url, 'http://localhost').pathname
        if (path === `/api/v1/deployments/${DEP_ID}/metrics`) return jsonResponse({ data: metrics })
        if (path === `/api/v1/deployments/${DEP_ID}/alerts`) return jsonResponse({ data: [alert] })
        return jsonResponse({ data: [] })
      }),
    )
    renderSection()

    expect(await screen.findByText('4.20 req/s')).toBeInTheDocument()
    expect(screen.getByText('1.50%')).toBeInTheDocument()
    expect(screen.getByText('120 ms')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Open in Grafana/ })).toHaveAttribute(
      'href',
      metrics.grafana_url,
    )
    expect(await screen.findByText('PredictionHighErrorRate')).toBeInTheDocument()
    expect(screen.getByText('critical')).toBeInTheDocument()
  })

  it('shows a not-configured notice, not an error, on 503', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse(
          { error: { code: 'MONITORING_UNAVAILABLE', message: 'not configured', request_id: 'r1' } },
          503,
        ),
      ),
    )
    renderSection()

    expect(await screen.findByText(/Metrics isn't configured/)).toBeInTheDocument()
    expect(await screen.findByText(/Alerting isn't configured/)).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('shows no active alerts when the list is empty', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const path = new URL((input as Request).url, 'http://localhost').pathname
        if (path === `/api/v1/deployments/${DEP_ID}/metrics`) return jsonResponse({ data: metrics })
        return jsonResponse({ data: [] })
      }),
    )
    renderSection()

    expect(await screen.findByText('No active alerts.')).toBeInTheDocument()
  })
})
