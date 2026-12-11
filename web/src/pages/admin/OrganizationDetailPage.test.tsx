import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { OrganizationDetailPage } from './OrganizationDetailPage'

const orgID = '00000000-0000-0000-0000-0000000000a1'

const org: components['schemas']['Organization'] = {
  id: orgID,
  name: 'Acme Corp',
  slug: 'acme-corp',
  status: 'active',
  config: {},
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const workspace: components['schemas']['Workspace'] = {
  id: '00000000-0000-0000-0000-0000000000b1',
  organization_id: orgID,
  name: 'Data Team',
  slug: 'data-team',
  status: 'active',
  config: {},
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/administration/organizations/${orgID}`]}>
        <Routes>
          <Route path="/administration/organizations/:orgId" element={<OrganizationDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('OrganizationDetailPage', () => {
  it('renders the organization with its workspaces', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const path = new URL((input as Request).url, 'http://localhost').pathname
        if (path === '/api/v1/me/permissions') return jsonResponse({ allowed: true })
        if (path === `/api/v1/organizations/${orgID}`) return jsonResponse({ data: org })
        if (path === '/api/v1/workspaces')
          return jsonResponse({ data: [workspace], page: pageMeta })
        return jsonResponse({ error: { code: 'NOT_FOUND', message: 'nope' } }, 404)
      }),
    )
    renderPage()

    expect(await screen.findByRole('heading', { name: 'Acme Corp' })).toBeInTheDocument()
    expect(await screen.findByText('Data Team')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Suspend' })).toBeInTheDocument()
  })

  it('suspends an active organization', async () => {
    seedAuth()
    const user = userEvent.setup()
    const actions: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const path = new URL(req.url, 'http://localhost').pathname
        if (req.method === 'POST' && path === `/api/v1/organizations/${orgID}/suspend`) {
          actions.push('suspend')
          return jsonResponse({ data: { ...org, status: 'suspended' } })
        }
        if (path === '/api/v1/me/permissions') return jsonResponse({ allowed: true })
        if (path === `/api/v1/organizations/${orgID}`) return jsonResponse({ data: org })
        if (path === '/api/v1/workspaces') return jsonResponse({ data: [], page: pageMeta })
        return jsonResponse({ error: { code: 'NOT_FOUND', message: 'nope' } }, 404)
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Suspend' }))
    await waitFor(() => expect(actions).toEqual(['suspend']))
  })
})
