import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { useContextStore } from '../../stores/context'
import { SolutionsPage } from './SolutionsPage'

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

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function seedContext() {
  useContextStore.getState().setContext({
    organizationId: '00000000-0000-0000-0000-0000000000o1',
    organizationName: 'Acme',
    workspaceId: solution.workspace_id,
    workspaceName: 'Data Team',
  })
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <SolutionsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  useContextStore.getState().clear()
  vi.unstubAllGlobals()
})

describe('SolutionsPage', () => {
  it('prompts for context when no workspace is selected', () => {
    seedAuth()
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [] })))
    renderPage()
    expect(screen.getByText(/Select an organization and workspace/i)).toBeInTheDocument()
  })

  it('lists solutions for the active workspace', async () => {
    seedAuth()
    seedContext()
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      const url = new URL(req.url, 'http://localhost')
      expect(url.searchParams.get('workspace_id')).toBe(solution.workspace_id)
      return jsonResponse({ data: [solution], page: pageMeta })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    expect(await screen.findByText('Asset Intelligence')).toBeInTheDocument()
    expect(screen.getByText('Manufacturing')).toBeInTheDocument()
    expect(screen.getByText('draft')).toBeInTheDocument()
  })

  it('creates a solution with workspace_id', async () => {
    seedAuth()
    seedContext()
    const user = userEvent.setup()
    const posted: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        if (req.method === 'POST') {
          posted.push(await req.json())
          return jsonResponse({ data: { ...solution, name: 'New Solution' } }, 201)
        }
        return jsonResponse({ data: [solution], page: pageMeta })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Create solution' }))
    await user.type(screen.getByLabelText(/Name/), 'New Solution')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => {
      expect(posted).toEqual([
        expect.objectContaining({
          workspace_id: solution.workspace_id,
          name: 'New Solution',
        }),
      ])
    })
  })
})
