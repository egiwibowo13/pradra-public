import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { ToolWorkersPage } from './ToolWorkersPage'

const ORG_ID = '00000000-0000-0000-0000-0000000000o1'
const POOL_ID = '00000000-0000-0000-0000-0000000000p1'

const pool = {
  id: POOL_ID,
  org_id: ORG_ID,
  name: 'orders-api',
  description: 'The storefront backend',
  status: 'active',
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/tool-workers']}>
        <ToolWorkersPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubFetch(handler: (path: string, init: Request) => Response | undefined) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      return handler(path, req) ?? jsonResponse({ data: [] })
    }),
  )
}

afterEach(() => {
  resetAuth()
  useContextStore.setState({ organizationId: null, workspaceId: null })
  vi.unstubAllGlobals()
})

describe('ToolWorkersPage', () => {
  it('prompts to select an org when none is active', () => {
    renderPage()
    expect(screen.getByText(/Select an organization/)).toBeInTheDocument()
  })

  // A pool is created BEFORE any worker connects — that is the whole point of
  // the page. Zero workers must read as the normal starting state, never as a
  // failure.
  it('shows a pool with no connected workers neutrally', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch((path) => {
      if (path === `/api/v1/organizations/${ORG_ID}/tool-worker-pools`) {
        return jsonResponse({ data: [pool] })
      }
      return undefined
    })

    renderPage()

    expect(await screen.findByText('orders-api')).toBeInTheDocument()
    expect(screen.getByText('None connected')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    await userEvent.click(screen.getByText('orders-api'))
    expect(await screen.findByText(/No worker has connected yet/)).toBeInTheDocument()
  })

  it('lists connected worker instances with their tools and heartbeat', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch((path) => {
      if (path === `/api/v1/organizations/${ORG_ID}/tool-worker-pools`) {
        return jsonResponse({ data: [pool] })
      }
      if (path === `/api/v1/organizations/${ORG_ID}/tool-worker-pools/${POOL_ID}/workers`) {
        return jsonResponse({
          data: [
            {
              id: 'w1',
              pool_id: POOL_ID,
              instance_id: 'orders-api-7f9c',
              sdk_version: '1.2.0',
              tool_names: ['lookup_order', 'refund_order'],
              last_seen_at: new Date().toISOString(),
              created_at: '2026-07-01T00:00:00Z',
            },
          ],
        })
      }
      return undefined
    })

    renderPage()

    expect(await screen.findByText('orders-api')).toBeInTheDocument()
    await userEvent.click(screen.getByText('orders-api'))
    expect(await screen.findByText('orders-api-7f9c')).toBeInTheDocument()
    expect(screen.getByText(/lookup_order, refund_order/)).toBeInTheDocument()
  })

  // The 409 carries the reason the operator acts on. Replacing it with a
  // generic "failed to delete" throws away the only useful part.
  it('surfaces the server reason when deleting a pool still in use, keeping the pool', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch((path, req) => {
      if (path === `/api/v1/organizations/${ORG_ID}/tool-worker-pools`) {
        return jsonResponse({ data: [pool] })
      }
      if (path === `/api/v1/organizations/${ORG_ID}/tool-worker-pools/${POOL_ID}` && req.method === 'DELETE') {
        return jsonResponse(
          {
            error: {
              code: 'CONFLICT',
              message: 'worker pool still has registered tools; remove them first',
              request_id: 'req_1',
            },
          },
          409,
        )
      }
      return undefined
    })

    renderPage()

    expect(await screen.findByText('orders-api')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))

    expect(
      await screen.findByText('worker pool still has registered tools; remove them first'),
    ).toBeInTheDocument()
    // Still listed: the guard refused, nothing was removed.
    expect(screen.getByText('orders-api')).toBeInTheDocument()
  })
})
