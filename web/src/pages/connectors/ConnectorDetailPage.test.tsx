import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { ConnectorDetailPage } from './ConnectorDetailPage'

type Connector = components['schemas']['Connector']
type ConnectorSync = components['schemas']['ConnectorSync']

const C_ID = '00000000-0000-0000-0000-0000000000c1'

function connector(over: Partial<Connector> = {}): Connector {
  return {
    id: C_ID,
    workspace_id: '00000000-0000-0000-0000-0000000000w1',
    name: 'prod-db',
    type: 'postgres',
    config: { host: 'db', port: 5432, database: 'sales', schema: 'public', table: 'customers' },
    has_secret: true,
    dataset_name: 'sales-data',
    enabled: true,
    schedule_interval_seconds: 604800,
    status: 'active',
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    ...over,
  }
}

function sync(over: Partial<ConnectorSync> = {}): ConnectorSync {
  return {
    id: '00000000-0000-0000-0000-0000000000s1',
    connector_id: C_ID,
    workspace_id: '00000000-0000-0000-0000-0000000000w1',
    trigger: 'manual',
    status: 'succeeded',
    row_count: 1200,
    created_at: '2026-07-10T00:00:00Z',
    updated_at: '2026-07-10T00:05:00Z',
    ...over,
  }
}

// Routes fetch by pathname + method so the two queries on the page get
// independent bodies.
function mockFetch(routes: { connector: Connector; syncs: ConnectorSync[] }) {
  return vi.fn(async (input: Request | string) => {
    const req = typeof input === 'string' ? { url: input, method: 'GET' } : input
    const path = new URL(req.url, 'http://localhost').pathname
    if (path.endsWith('/syncs')) return jsonResponse({ data: routes.syncs, page: { number: 1, size: 20, total_pages: 1, total_items: routes.syncs.length } })
    return jsonResponse({ data: routes.connector })
  })
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/connectors/${C_ID}`]}>
        <Routes>
          <Route path="/connectors/:connectorId" element={<ConnectorDetailPage />} />
          <Route path="/datasets/:datasetId" element={<p>dataset page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => seedAuth())
afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('ConnectorDetailPage', () => {
  it('shows config, a stored credential, and the schedule', async () => {
    vi.stubGlobal('fetch', mockFetch({ connector: connector(), syncs: [sync()] }))
    renderPage()

    // Dataset name shows in both the pipeline flow and the details panel.
    expect((await screen.findAllByText(/sales-data/)).length).toBeGreaterThan(0)
    expect(screen.getByText('Stored')).toBeInTheDocument()
    expect(screen.getByText('Every 7 days')).toBeInTheDocument()
  })

  it('links to the dataset only once a family exists (trap #7)', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ connector: connector({ target_dataset_id: null }), syncs: [] }),
    )
    const { unmount } = renderPage()
    expect((await screen.findAllByText(/created on first sync/)).length).toBeGreaterThan(0)
    unmount()

    vi.stubGlobal(
      'fetch',
      mockFetch({
        connector: connector({ target_dataset_id: '00000000-0000-0000-0000-0000000000d1' }),
        syncs: [sync()],
      }),
    )
    renderPage()
    const link = await screen.findByRole('link', { name: 'sales-data' })
    expect(link).toHaveAttribute('href', '/datasets/00000000-0000-0000-0000-0000000000d1')
  })

  it('disables Sync now while a sync is in flight (trap #6)', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({ connector: connector(), syncs: [sync({ status: 'running' })] }),
    )
    renderPage()

    const btn = await screen.findByRole('button', { name: 'Sync running…' })
    expect(btn).toBeDisabled()
  })

  it('renders a failed sync error but keeps the connector active (trap #5)', async () => {
    vi.stubGlobal(
      'fetch',
      mockFetch({
        connector: connector({ status: 'active' }),
        syncs: [sync({ status: 'failed', error: 'connection refused', row_count: 0 })],
      }),
    )
    renderPage()

    const history = await screen.findByRole('region', { name: 'Sync history' })
    expect(within(history).getByText('failed')).toBeInTheDocument()
    expect(within(history).getByText('connection refused')).toBeInTheDocument()
    // The connector's own badge is still active — one failed sync is not a
    // broken connector.
    const heading = screen.getByRole('heading', { name: 'prod-db' })
    expect(within(heading.parentElement as HTMLElement).getByText('active')).toBeInTheDocument()
  })
})
