import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { RequirePermission } from './RequirePermission'

function renderGuard() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <RequirePermission action="manage" resource="subscription_plan">
          <p>Plan catalog</p>
        </RequirePermission>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('RequirePermission', () => {
  it('renders the guarded page for a permitted user', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ allowed: true })),
    )
    renderGuard()
    expect(await screen.findByText('Plan catalog')).toBeInTheDocument()
  })

  it('shows a 403 state instead of the page when the permission is missing', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ allowed: false })),
    )
    renderGuard()
    expect(await screen.findByText('403')).toBeInTheDocument()
    expect(screen.queryByText('Plan catalog')).not.toBeInTheDocument()
  })

  it('never flashes the guarded page while the check is in flight', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ allowed: false })),
    )
    renderGuard()
    // Nothing at all is rendered before the answer arrives.
    expect(screen.queryByText('Plan catalog')).not.toBeInTheDocument()
    expect(screen.queryByText('403')).not.toBeInTheDocument()
    await waitFor(() => expect(screen.getByText('403')).toBeInTheDocument())
  })
})
