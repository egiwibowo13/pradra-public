import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth } from '../../test/helpers'
import { VerifyEmailPage } from './VerifyEmailPage'

function renderVerify(initial: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initial]}>
        <Routes>
          <Route path="/verify-email" element={<VerifyEmailPage />} />
          <Route path="/login" element={<div>Sign in page</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('VerifyEmailPage', () => {
  it('verifies a valid token and offers to continue to sign in', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(null, { status: 204 })),
    )
    renderVerify('/verify-email?token=good-token')

    expect(await screen.findByText(/your email is verified/i)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /continue to sign in/i })).toBeInTheDocument()
  })

  it('shows an invalid-link state with a resend form for a bad token', async () => {
    const user = userEvent.setup()
    let resendCalled = false
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (url.includes('/auth/verify-email')) {
          return jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'bad token' } }, 401)
        }
        if (url.includes('/auth/resend-verification')) {
          resendCalled = true
          return jsonResponse({ message: 'ok' }, 202)
        }
        throw new Error(`unexpected fetch: ${url}`)
      }),
    )
    renderVerify('/verify-email?token=expired')

    expect(await screen.findByText(/invalid or has expired/i)).toBeInTheDocument()

    await user.type(screen.getByLabelText(/resend the verification link/i), 'again@example.com')
    await user.click(screen.getByRole('button', { name: /send new link/i }))
    expect(await screen.findByText(/a new link has been sent/i)).toBeInTheDocument()
    expect(resendCalled).toBe(true)
  })

  it('shows a missing-token state when no token is present', async () => {
    renderVerify('/verify-email')
    expect(await screen.findByText(/missing its token/i)).toBeInTheDocument()
  })
})
