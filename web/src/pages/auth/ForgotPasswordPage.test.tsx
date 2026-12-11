import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth } from '../../test/helpers'
import { ForgotPasswordPage } from './ForgotPasswordPage'

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/forgot-password']}>
      <Routes>
        <Route path="/forgot-password" element={<ForgotPasswordPage />} />
        <Route path="/login" element={<div>Login page</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('ForgotPasswordPage', () => {
  it('shows a validation error for an invalid email', async () => {
    const user = userEvent.setup()
    renderPage()

    await user.type(screen.getByLabelText(/Email/), 'not-an-email')
    await user.tab()

    expect(await screen.findByText('Enter a valid email address')).toBeInTheDocument()
  })

  it('shows the generic confirmation after submit', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn(async () => jsonResponse({ message: 'ok' }, 202))
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await user.type(screen.getByLabelText(/Email/), 'someone@example.com')
    await user.click(screen.getByRole('button', { name: 'Send reset link' }))

    expect(
      await screen.findByText(/If an account exists for that email/),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
