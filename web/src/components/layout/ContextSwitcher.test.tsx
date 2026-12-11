import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { ContextSwitcher } from './ContextSwitcher'

const orgs = [
  { id: 'org-2', name: 'Second Org', slug: 'second-org', status: 'active', config: {}, created_at: '2026-07-02T00:00:00Z', updated_at: '2026-07-02T00:00:00Z' },
  { id: 'org-1', name: 'First Org', slug: 'first-org', status: 'active', config: {}, created_at: '2026-07-01T00:00:00Z', updated_at: '2026-07-01T00:00:00Z' },
]
const workspaces = [
  { id: 'ws-2', organization_id: 'org-2', name: 'Second WS', slug: 'second-ws', status: 'active', config: {}, created_at: '2026-07-02T00:00:00Z', updated_at: '2026-07-02T00:00:00Z' },
]
const pageMeta = { number: 1, size: 50, total_pages: 1, total_items: 2 }
const emptyPage = { number: 1, size: 50, total_pages: 0, total_items: 0 }

// Branches by path so the org list and workspace list never leak into each
// other (the auto-select effects would otherwise treat one for the other).
function stubOrgsAndWorkspaces(wsBody: unknown = { data: [], page: emptyPage }) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const path = new URL((input as Request).url, 'http://localhost').pathname
      if (path === '/api/v1/me/organizations') return jsonResponse({ data: orgs, page: pageMeta })
      if (path === '/api/v1/workspaces') return jsonResponse(wsBody)
      return jsonResponse({ error: { code: 'NOT_FOUND', message: 'nope' } }, 404)
    }),
  )
}

function renderSwitcher() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <ContextSwitcher />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  useContextStore.getState().clear()
  vi.unstubAllGlobals()
})

describe('ContextSwitcher', () => {
  it('auto-selects the topmost org when nothing is selected yet', async () => {
    seedAuth()
    stubOrgsAndWorkspaces()
    renderSwitcher()

    expect(await screen.findByText('Second Org')).toBeInTheDocument()
    expect(useContextStore.getState().organizationId).toBe('org-2')
    expect(useContextStore.getState().workspaceId).toBe('')
  })

  it('does not override an already-selected org', async () => {
    seedAuth()
    useContextStore.getState().setContext({
      organizationId: 'org-1',
      organizationName: 'First Org',
      workspaceId: 'ws-1',
      workspaceName: 'WS One',
    })
    stubOrgsAndWorkspaces()
    renderSwitcher()

    expect(await screen.findByText('First Org')).toBeInTheDocument()
    expect(useContextStore.getState().organizationId).toBe('org-1')
  })

  it('auto-selects the topmost workspace once an org is selected', async () => {
    seedAuth()
    stubOrgsAndWorkspaces({ data: workspaces, page: pageMeta })
    renderSwitcher()

    expect(await screen.findByText('Second Org')).toBeInTheDocument()
    expect(await screen.findByText('Second WS')).toBeInTheDocument()
    expect(useContextStore.getState().workspaceId).toBe('ws-2')
  })

  it('does not override an already-selected workspace', async () => {
    seedAuth()
    useContextStore.getState().setContext({
      organizationId: 'org-2',
      organizationName: 'Second Org',
      workspaceId: 'ws-manual',
      workspaceName: 'Manually Picked',
    })
    stubOrgsAndWorkspaces({ data: workspaces, page: pageMeta })
    renderSwitcher()

    expect(await screen.findByText('Manually Picked')).toBeInTheDocument()
    expect(useContextStore.getState().workspaceId).toBe('ws-manual')
  })
})
