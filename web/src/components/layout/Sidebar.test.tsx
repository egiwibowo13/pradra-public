import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { Sidebar } from './Sidebar'

// Every permission-gated nav entry, with the scope_id the check must carry.
const GATED = [
  { label: 'Subscription plans', action: 'manage', resource: 'subscription_plan', scoped: false },
  { label: 'Users', action: 'read', resource: 'user', scoped: false },
  { label: 'Secrets', action: 'manage', resource: 'secrets', scoped: true },
  { label: 'Plugins', action: 'manage', resource: 'plugin', scoped: true },
]

function stubPermissions(allowed: boolean, seen: string[] = []) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const url = typeof input === 'string' ? input : input.url
      seen.push(url)
      return jsonResponse({ allowed })
    }),
  )
}

async function renderSidebar() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  // Mount inside act so the permission checks that fire on mount resolve
  // within it — otherwise each GatedNavItem updates after the test body.
  await act(async () => {
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          <Sidebar />
        </MemoryRouter>
      </QueryClientProvider>,
    )
  })
}

afterEach(() => {
  // Unmount BEFORE clearing the stores: clearing the context while a
  // GatedNavItem is still mounted pushes a zustand update through React
  // outside act() (the same ordering trap App.test.tsx documents for auth).
  cleanup()
  resetAuth()
  useContextStore.getState().clear()
  vi.unstubAllGlobals()
})

describe('Sidebar permission gating', () => {
  it('hides every admin-only entry from a user holding no permissions', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1' })
    const seen: string[] = []
    stubPermissions(false, seen)
    await renderSidebar()

    // An ungated entry proves the nav rendered at all.
    expect(await screen.findByRole('link', { name: 'Solutions' })).toBeInTheDocument()
    // Let every check settle first, so this asserts the entries stay hidden
    // after the answer rather than only before it arrives.
    await waitFor(() => expect(seen.length).toBeGreaterThanOrEqual(GATED.length))
    for (const g of GATED) {
      expect(screen.queryByRole('link', { name: g.label })).not.toBeInTheDocument()
    }
  })

  it('shows them to an admin, checking each at the right scope', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1' })
    const seen: string[] = []
    stubPermissions(true, seen)
    await renderSidebar()

    for (const g of GATED) {
      expect(await screen.findByRole('link', { name: g.label })).toBeInTheDocument()
    }
    await waitFor(() => expect(seen.length).toBeGreaterThanOrEqual(GATED.length))
    for (const g of GATED) {
      const call = seen.find((u) => u.includes(`action=${g.action}&resource=${g.resource}`))
      expect(call, `no permission check for ${g.action}:${g.resource}`).toBeDefined()
      // An org-scoped grant is only found when the check carries the org id; a
      // platform-scoped route must NOT send one, or the backend's nil resolver
      // and this check would disagree.
      expect(call!.includes('scope_id=org-1')).toBe(g.scoped)
    }
  })

  it('hides org-scoped entries while no organization is selected', async () => {
    seedAuth()
    const seen: string[] = []
    stubPermissions(true, seen)
    await renderSidebar()

    // The platform-scoped entries still resolve; the org-scoped ones are not
    // even requested, because there is no organization to check against.
    expect(await screen.findByRole('link', { name: 'Subscription plans' })).toBeInTheDocument()
    expect(await screen.findByRole('link', { name: 'Users' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Secrets' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Plugins' })).not.toBeInTheDocument()
    expect(seen.some((u) => u.includes('resource=secrets'))).toBe(false)
  })
})
