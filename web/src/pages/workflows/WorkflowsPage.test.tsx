import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { WorkflowsPage } from './WorkflowsPage'

type Workflow = components['schemas']['Workflow']

const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const page = { number: 1, size: 20, total_pages: 1, total_items: 2 }

function workflow(over: Partial<Workflow> = {}): Workflow {
  return {
    id: '00000000-0000-0000-0000-0000000000f1',
    workspace_id: WS_ID,
    name: 'onboard-asset',
    status: 'active',
    schedule_enabled: true,
    schedule_interval_seconds: 604800,
    current_version: {
      id: 'v1',
      workflow_id: '00000000-0000-0000-0000-0000000000f1',
      version: 3,
      definition: { start: 's', steps: [] },
      validation_status: 'valid',
      created_at: '2026-07-01T00:00:00Z',
    },
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    ...over,
  }
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/workflows']}>
        <Routes>
          <Route path="/workflows" element={<WorkflowsPage />} />
          <Route path="/workflows/:workflowId" element={<p>workflow detail</p>} />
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

describe('WorkflowsPage', () => {
  it('lists workflows with human schedule and version validation status', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse({
          data: [
            workflow(),
            workflow({
              id: '00000000-0000-0000-0000-0000000000f2',
              name: 'drifted',
              schedule_enabled: false,
              schedule_interval_seconds: null,
              current_version: {
                id: 'v2',
                workflow_id: '00000000-0000-0000-0000-0000000000f2',
                version: 1,
                definition: { start: 's', steps: [] },
                validation_status: 'invalid',
                created_at: '2026-07-01T00:00:00Z',
              },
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
    // A disabled schedule reads "Manual only", not an error.
    expect(within(table).getByText('Manual only')).toBeInTheDocument()
    // A drifted definition surfaces as an invalid badge in the list.
    expect(within(table).getByText('invalid')).toBeInTheDocument()
    expect(within(table).getByText('valid')).toBeInTheDocument()
  })

  it('renders an empty state', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [], page: { ...page, total_items: 0 } })),
    )
    renderPage()

    expect(await screen.findByText('No workflows yet')).toBeInTheDocument()
  })
})
