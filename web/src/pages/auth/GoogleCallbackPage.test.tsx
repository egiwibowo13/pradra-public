import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import { jsonResponse, resetAuth, testUser } from '../../test/helpers'
import { GoogleCallbackPage } from './GoogleCallbackPage'

function renderCallback(search: string) {
  return render(
    <MemoryRouter initialEntries={[`/auth/google/callback${search}`]}>
      <Routes>
        <Route path="/auth/google/callback" element={<GoogleCallbackPage />} />
        <Route path="/dashboard" element={<div>Dashboard home</div>} />
        <Route path="/login" element={<div>Login page</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('GoogleCallbackPage', () => {
  it('exchanges code+state and lands on the dashboard', async () => {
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

    renderCallback('?code=abc&state=xyz')

    expect(await screen.findByText('Dashboard home')).toBeInTheDocument()
    expect(useAuthStore.getState().accessToken).toBe('access-1')
  })

  it('shows an error and a link back when the callback is rejected', async () => {
    const fetchMock = vi.fn(async () =>
      jsonResponse({ error: { code: 'UNAUTHORIZED', message: 'google sign-in failed' } }, 401),
    )
    vi.stubGlobal('fetch', fetchMock)

    renderCallback('?code=abc&state=xyz')

    expect(await screen.findByText(/Google sign-in failed/i)).toBeInTheDocument()
    expect(screen.getByText('Back to sign in')).toBeInTheDocument()
    expect(useAuthStore.getState().accessToken).toBeNull()
  })

  it('rejects a callback missing code/state without calling the API', async () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)

    renderCallback('?state=only-state')

    expect(await screen.findByText(/missing information/i)).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
