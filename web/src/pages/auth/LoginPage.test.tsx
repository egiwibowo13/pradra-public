import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import { jsonResponse, resetAuth, testUser } from '../../test/helpers'
import { LoginPage } from './LoginPage'

function renderLogin() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/login']}>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/dashboard" element={<div>Dashboard home</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('LoginPage', () => {
  it('shows a validation error for an invalid email', async () => {
    const user = userEvent.setup()
    renderLogin()

    await user.type(screen.getByLabelText(/Email/), 'not-an-email')
    await user.click(screen.getByLabelText(/Password/)) // blur email
    await user.tab()

    expect(await screen.findByText('Enter a valid email address')).toBeInTheDocument()
  })

  it('logs in and redirects to the app', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn(async () =>
      jsonResponse({
        access_token: 'access-1',
        refresh_token: 'refresh-1',
        token_type: 'Bearer',
        expires_in: 900,
        user: testUser,
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderLogin()

    await user.type(screen.getByLabelText(/Email/), 'dev@example.com')
    await user.type(screen.getByLabelText(/Password/), 'password123')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByText('Dashboard home')).toBeInTheDocument()
    expect(useAuthStore.getState().accessToken).toBe('access-1')
    expect(useAuthStore.getState().user?.email).toBe(testUser.email)
  })

  it('offers to resend the verification link when the email is unverified (P-019)', async () => {
    const user = userEvent.setup()
    let resendCalled = false
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : input.toString()
      if (url.includes('/auth/login')) {
        return jsonResponse(
          { error: { code: 'EMAIL_UNVERIFIED', message: 'email not verified' } },
          403,
        )
      }
      if (url.includes('/auth/resend-verification')) {
        resendCalled = true
        return jsonResponse({ message: 'ok' }, 202)
      }
      throw new Error(`unexpected fetch: ${url}`)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderLogin()

    await user.type(screen.getByLabelText(/Email/), 'pending@example.com')
    await user.type(screen.getByLabelText(/Password/), 'password123')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByText(/isn.t verified yet/i)).toBeInTheDocument()
    expect(screen.getByText('pending@example.com')).toBeInTheDocument()
    // Still no session established.
    expect(useAuthStore.getState().accessToken).toBeNull()

    await user.click(screen.getByRole('button', { name: /Resend verification email/ }))
    expect(await screen.findByText(/a new link is on its way/i)).toBeInTheDocument()
    expect(resendCalled).toBe(true)
  })

  it('shows a server error on invalid credentials', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'invalid credentials' } }, 401),
      ),
    )
    renderLogin()

    await user.type(screen.getByLabelText(/Email/), 'dev@example.com')
    await user.type(screen.getByLabelText(/Password/), 'wrong-password')
    await user.click(screen.getByRole('button', { name: 'Sign in' }))

    expect(await screen.findByText('Invalid email or password')).toBeInTheDocument()
    expect(useAuthStore.getState().accessToken).toBeNull()
  })
})
