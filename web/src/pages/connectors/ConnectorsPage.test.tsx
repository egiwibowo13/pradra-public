import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { ConnectorsPage } from './ConnectorsPage'

type Connector = components['schemas']['Connector']

const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const page = { number: 1, size: 20, total_pages: 1, total_items: 2 }

function connector(over: Partial<Connector> = {}): Connector {
  return {
    id: '00000000-0000-0000-0000-0000000000c1',
    workspace_id: WS_ID,
    name: 'prod-db',
    type: 'postgres',
    config: { host: 'db', database: 'sales', table: 'customers' },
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

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/connectors']}>
        <Routes>
          <Route path="/connectors" element={<ConnectorsPage />} />
          <Route path="/connectors/:connectorId" element={<p>connector detail</p>} />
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

describe('ConnectorsPage', () => {
  it('lists connectors with human schedule and last-sync status', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse({
          data: [
            connector({ last_sync_status: 'succeeded', last_sync_at: '2026-07-10T00:00:00Z' }),
            connector({
              id: '00000000-0000-0000-0000-0000000000c2',
              name: 'manual-bucket',
              type: 's3',
              enabled: false,
              schedule_interval_seconds: null,
            }),
          ],
          page,
        }),
      ),
    )
    renderPage()

    const table = await screen.findByRole('table')
    // "7 days" reads back from 604800 seconds.
    expect(within(table).getByText('Every 7 days')).toBeInTheDocument()
    // A disabled connector shows Manual, not an error.
    expect(within(table).getByText('Manual')).toBeInTheDocument()
    expect(within(table).getByText('succeeded')).toBeInTheDocument()
  })

  it('renders an empty state', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [], page: { ...page, total_items: 0 } })),
    )
    renderPage()

    expect(await screen.findByText('No connectors yet')).toBeInTheDocument()
  })
})
