import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { WorkflowDetailPage } from './WorkflowDetailPage'

type Workflow = components['schemas']['Workflow']

const ID = '00000000-0000-0000-0000-0000000000f1'

function workflow(over: Partial<Workflow> = {}): Workflow {
  return {
    id: ID,
    workspace_id: 'ws-1',
    name: 'onboard-asset',
    status: 'active',
    schedule_enabled: false,
    current_version: {
      id: 'v1',
      workflow_id: ID,
      version: 2,
      definition: {
        start: 'score',
        steps: [
          { key: 'score', type: 'capability', next: 'gate' },
          { key: 'gate', type: 'approval', ttl_seconds: 86400 },
        ],
      },
      validation_status: 'valid',
      created_at: '2026-07-01T00:00:00Z',
    },
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    ...over,
  }
}

function routeFetch(wf: Workflow) {
  return vi.fn(async (input: Request | string) => {
    const url = typeof input === 'string' ? input : input.url
    if (url.includes('/runs')) return jsonResponse({ data: [], page: { number: 1, size: 20, total_pages: 0, total_items: 0 } })
    return jsonResponse({ data: wf })
  })
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/workflows/${ID}`]}>
        <Routes>
          <Route path="/workflows/:workflowId" element={<WorkflowDetailPage />} />
          <Route path="/workflows/:workflowId/edit" element={<p>editor</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('WorkflowDetailPage', () => {
  it('shows the definition and an enabled Run now for a valid version', async () => {
    seedAuth()
    vi.stubGlobal('fetch', routeFetch(workflow()))
    renderPage()

    expect(await screen.findByRole('heading', { name: 'onboard-asset' })).toBeInTheDocument()
    // Steps render with their start marker and edges.
    expect(screen.getByText('score')).toBeInTheDocument()
    expect(screen.getByText('start')).toBeInTheDocument()
    const runBtn = screen.getByRole('button', { name: 'Run now' })
    expect(runBtn).toBeEnabled()
  })

  it('blocks running an invalid version and prompts to re-save (trap #2)', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      routeFetch(
        workflow({
          current_version: {
            id: 'v1',
            workflow_id: ID,
            version: 2,
            definition: { start: 'score', steps: [{ key: 'score', type: 'capability' }] },
            validation_status: 'invalid',
            validation_errors: [{ step: 'score', field: 'inputs.temp', issue: 'required contract input "temp" is not mapped' }],
            created_at: '2026-07-01T00:00:00Z',
          },
        }),
      ),
    )
    renderPage()

    expect(await screen.findByText('This definition is invalid and cannot run.')).toBeInTheDocument()
    expect(screen.getByText(/required contract input/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Run now' })).toBeDisabled()
  })

  it('hides Run now entirely for an archived workflow (trap #12)', async () => {
    seedAuth()
    vi.stubGlobal('fetch', routeFetch(workflow({ status: 'archived' })))
    renderPage()

    await screen.findByRole('heading', { name: 'onboard-asset' })
    expect(screen.queryByRole('button', { name: 'Run now' })).not.toBeInTheDocument()
  })
})
