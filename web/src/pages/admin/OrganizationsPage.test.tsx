import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { OrganizationsPage } from './OrganizationsPage'

const org: components['schemas']['Organization'] = {
  id: '00000000-0000-0000-0000-0000000000o1',
  name: 'Acme Corp',
  slug: 'acme-corp',
  status: 'active',
  config: {},
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>
        <OrganizationsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('OrganizationsPage', () => {
  it('lists organizations', async () => {
    seedAuth()
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => jsonResponse({ data: [org], page: pageMeta })),
    )
    renderPage()

    expect(await screen.findByText('Acme Corp')).toBeInTheDocument()
    expect(screen.getByText('acme-corp')).toBeInTheDocument()
    expect(screen.getByText('active')).toBeInTheDocument()
  })

  it('validates the slug and creates an organization', async () => {
    seedAuth()
    const user = userEvent.setup()
    const posted: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        if (req.method === 'POST') {
          posted.push(await req.json())
          return jsonResponse({ data: { ...org, name: 'New Org', slug: 'new-org' } }, 201)
        }
        if (req.url.includes('/me/permissions')) {
          return jsonResponse({ allowed: true })
        }
        return jsonResponse({ data: [org], page: pageMeta })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Create organization' }))
    await user.type(screen.getByLabelText(/Name/), 'New Org')
    await user.type(screen.getByLabelText(/Slug/), 'Bad Slug!')
    await user.tab()
    expect(await screen.findByText(/Lowercase letters/)).toBeInTheDocument()

    await user.clear(screen.getByLabelText(/Slug/))
    await user.type(screen.getByLabelText(/Slug/), 'new-org')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(posted).toEqual([{ name: 'New Org', slug: 'new-org' }]))
  })
})
