import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { resetAuth } from '../../test/helpers'
import { ResetPasswordPage } from './ResetPasswordPage'

function renderPage(path = '/reset-password?token=abc123') {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/reset-password" element={<ResetPasswordPage />} />
        <Route path="/login" element={<div>Login page</div>} />
        <Route path="/forgot-password" element={<div>Forgot password page</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('ResetPasswordPage', () => {
  it('shows a missing-token message when no token is in the URL', () => {
    renderPage('/reset-password')
    expect(screen.getByText(/missing its token/)).toBeInTheDocument()
  })

  it('validates password confirmation match', async () => {
    const user = userEvent.setup()
    renderPage()

    await user.type(screen.getByLabelText(/New password/), 'newpassword1')
    await user.type(screen.getByLabelText(/Confirm password/), 'different1')
    await user.click(screen.getByRole('button', { name: 'Reset password' }))

    expect(await screen.findByText('Passwords do not match')).toBeInTheDocument()
  })

  it('resets the password and shows the success state', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn(async () => new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await user.type(screen.getByLabelText(/New password/), 'newpassword1')
    await user.type(screen.getByLabelText(/Confirm password/), 'newpassword1')
    await user.click(screen.getByRole('button', { name: 'Reset password' }))

    expect(await screen.findByText(/All other sessions have been signed out/)).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('shows a server error for an invalid/expired token', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => new Response(JSON.stringify({ error: { message: 'bad' } }), { status: 401 })),
    )
    renderPage()

    await user.type(screen.getByLabelText(/New password/), 'newpassword1')
    await user.type(screen.getByLabelText(/Confirm password/), 'newpassword1')
    await user.click(screen.getByRole('button', { name: 'Reset password' }))

    expect(await screen.findByText(/reset link is invalid or has expired/)).toBeInTheDocument()
  })
})
