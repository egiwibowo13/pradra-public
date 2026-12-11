import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth } from '../../../test/helpers'
import { ConfigTab } from './ConfigTab'

const CAP_ID = '00000000-0000-0000-0000-0000000000c1'

function config(overrides: Record<string, unknown> = {}) {
  return {
    capability_id: CAP_ID,
    max_steps: 10,
    max_wall_time_seconds: 300,
    allow_reversible_write: false,
    approval_ttl_seconds: 86400,
    memory_enabled: false,
    active: false,
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    ...overrides,
  }
}

function renderTab() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <ConfigTab capabilityId={CAP_ID} />
    </QueryClientProvider>,
  )
}

function stubFetch(cfg: Record<string, unknown>): { bodies: Record<string, unknown>[] } {
  const bodies: Record<string, unknown>[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      if (req.method === 'PUT') {
        bodies.push(JSON.parse(await req.clone().text()) as Record<string, unknown>)
      }
      return jsonResponse({ data: cfg })
    }),
  )
  return { bodies }
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('ConfigTab tool budget', () => {
  // The costly misreading: 0 is not "no tools", it is "never set, so the
  // platform default applies". A capability shipped before P-206 has 0 stored,
  // and rendering that as a cap would describe every existing agent as muted.
  it('renders 0 as the platform default, never as "no tools"', async () => {
    seedAuth()
    stubFetch(config({ max_tools_per_turn: 0 }))

    renderTab()

    const field = await screen.findByLabelText('Tools offered per run')
    expect(field).toHaveValue(0)
    expect(screen.getByText(/0 = platform default \(5 tools\)/)).toBeInTheDocument()
    expect(screen.getByText(/not "no tools"/)).toBeInTheDocument()
  })

  it('describes an explicit budget as the number of tools that reach the model', async () => {
    seedAuth()
    stubFetch(config({ max_tools_per_turn: 8 }))

    renderTab()

    await waitFor(() =>
      expect(screen.getByLabelText('Tools offered per run')).toHaveValue(8),
    )
    expect(screen.getByText(/8 scored tools reach the model each run/)).toBeInTheDocument()
    // Being unlisted is an omission, not a revoked permission.
    expect(screen.getByText(/still callable by name/)).toBeInTheDocument()
  })

  it('saves the budget as a number the server stores', async () => {
    seedAuth()
    const { bodies } = stubFetch(config({ max_tools_per_turn: 0 }))
    const user = userEvent.setup()

    renderTab()

    const field = await screen.findByLabelText('Tools offered per run')
    await user.clear(field)
    await user.type(field, '8')
    await user.click(screen.getByRole('button', { name: /Save guardrails/ }))

    await waitFor(() => expect(bodies.length).toBe(1))
    expect(bodies[0]).toMatchObject({ max_tools_per_turn: 8 })
  })
})
