import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../test/helpers'
import { TokensPage } from './TokensPage'

const existingToken: components['schemas']['APIToken'] = {
  id: '00000000-0000-0000-0000-00000000000a',
  user_id: '00000000-0000-0000-0000-000000000001',
  name: 'ci-pipeline',
  prefix: 'aif_ab12cd34',
  scopes: ['read'],
  status: 'active',
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function renderTokens() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <TokensPage />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('TokensPage', () => {
  it('lists existing tokens', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [existingToken] })),
    )
    renderTokens()

    expect(await screen.findByText('ci-pipeline')).toBeInTheDocument()
    expect(screen.getByText('aif_ab12cd34…')).toBeInTheDocument()
    expect(screen.getByText('active')).toBeInTheDocument()
  })

  it('creates a token and shows the plaintext once', async () => {
    seedAuth()
    const user = userEvent.setup()
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      if (req.method === 'POST') {
        return jsonResponse(
          {
            plaintext: 'aif_ab12cd34.deadbeefdeadbeefdeadbeefdeadbeef',
            token: {
              ...existingToken,
              id: '00000000-0000-0000-0000-00000000000b',
              name: 'new-token',
            },
          },
          201,
        )
      }
      return jsonResponse({ data: [existingToken] })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderTokens()

    await user.click(await screen.findByRole('button', { name: 'Create token' }))
    await user.type(screen.getByLabelText(/Name/), 'new-token')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(
      await screen.findByText('aif_ab12cd34.deadbeefdeadbeefdeadbeefdeadbeef'),
    ).toBeInTheDocument()
  })

  it('revokes a token after confirmation', async () => {
    seedAuth()
    const user = userEvent.setup()
    const deleted: string[] = []
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      if (req.method === 'DELETE') {
        deleted.push(new URL(req.url, 'http://localhost').pathname)
        return new Response(null, { status: 204 })
      }
      return jsonResponse({ data: [existingToken] })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderTokens()

    await user.click(await screen.findByRole('button', { name: 'Revoke' }))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/Revoke token “ci-pipeline”\?/)).toBeInTheDocument()
    await user.click(within(dialog).getByRole('button', { name: 'Revoke' }))

    await waitFor(() => expect(deleted).toEqual([`/api/v1/me/tokens/${existingToken.id}`]))
  })
})
