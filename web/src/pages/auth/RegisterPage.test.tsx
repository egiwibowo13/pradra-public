import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, testUser } from '../../test/helpers'
import { RegisterPage } from './RegisterPage'

const testOrg = {
  id: 'org-1',
  name: 'Acme Inc',
  slug: 'acme-inc',
  status: 'active',
  config: {},
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const testWorkspace = {
  id: 'ws-1',
  organization_id: 'org-1',
  name: 'Default',
  slug: 'default',
  status: 'active',
  config: {},
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function renderRegister() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/register']}>
        <Routes>
          <Route path="/register" element={<RegisterPage />} />
          <Route
            path="/administration/organizations/:orgId"
            element={<div>Org detail page</div>}
          />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  useContextStore.getState().clear()
  vi.unstubAllGlobals()
})

describe('RegisterPage', () => {
  it('registers and shows a "check your email" state without establishing a session (P-019)', async () => {
    const user = userEvent.setup()
    let loginCalled = false
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : input.toString()
      if (url.includes('/auth/providers')) {
        return jsonResponse({ data: { google: { enabled: false } } })
      }
      if (url.includes('/auth/register')) {
        return jsonResponse({ data: testUser, organization: testOrg, workspace: testWorkspace }, 201)
      }
      if (url.includes('/auth/login')) {
        loginCalled = true
        throw new Error('register must not auto-login (P-019)')
      }
      throw new Error(`unexpected fetch: ${url}`)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderRegister()

    await user.type(screen.getByLabelText(/Email/), 'dev@example.com')
    await user.type(screen.getByLabelText(/Password/), 'password123')
    await user.type(screen.getByLabelText(/Organization name/), 'Acme Inc')
    await user.click(screen.getByRole('button', { name: 'Create account' }))

    expect(await screen.findByText('Check your email')).toBeInTheDocument()
    expect(screen.getByText('dev@example.com')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Resend verification email/ })).toBeInTheDocument()
    // No session, no org context, no auto-login round trip.
    expect(loginCalled).toBe(false)
    expect(useAuthStore.getState().accessToken).toBeNull()
    expect(useContextStore.getState().organizationId).toBeNull()
  })

  it('auto-slugifies the organization name until the slug is hand-edited', async () => {
    const user = userEvent.setup()
    renderRegister()

    await user.type(screen.getByLabelText(/Organization name/), 'Acme Wonder Corp')
    expect(screen.getByLabelText(/Organization slug/)).toHaveValue('acme-wonder-corp')

    await user.clear(screen.getByLabelText(/Organization slug/))
    await user.type(screen.getByLabelText(/Organization slug/), 'custom-slug')
    await user.type(screen.getByLabelText(/Organization name/), '!')

    expect(screen.getByLabelText(/Organization slug/)).toHaveValue('custom-slug')
  })

  it('shows a server error on slug conflict without navigating away', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse({ error: { code: 'CONFLICT', message: 'slug already exists' } }, 409),
      ),
    )
    renderRegister()

    await user.type(screen.getByLabelText(/Email/), 'dev@example.com')
    await user.type(screen.getByLabelText(/Password/), 'password123')
    await user.type(screen.getByLabelText(/Organization name/), 'Acme Inc')
    await user.click(screen.getByRole('button', { name: 'Create account' }))

    expect(await screen.findByText('slug already exists')).toBeInTheDocument()
    expect(useAuthStore.getState().accessToken).toBeNull()
    expect(useContextStore.getState().organizationId).toBeNull()
  })
})
