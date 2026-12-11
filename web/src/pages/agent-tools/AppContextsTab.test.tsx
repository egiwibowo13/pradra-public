import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { AppContextsTab } from './AppContextsTab'

const ORG_ID = '00000000-0000-0000-0000-0000000000o1'

const descriptor = {
  id: 'd1',
  org_id: ORG_ID,
  context_type: 'order_detail',
  scope: 'entity',
  pinned_tools: ['refund_order'],
  prefetch_tool: 'get_order',
  prefetch_args: { order_id: '$context_id' },
  digest_fields: [
    { path: 'status', label: 'Status' },
    { path: 'eta', label: 'ETA' },
  ],
  digest_max_chars: 800,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function renderTab() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <AppContextsTab orgId={ORG_ID} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('AppContextsTab', () => {
  // The prefetch argument mapping is the one place the calling product's own
  // $context_id meets a tool argument — if it is not shown, nothing in the
  // console explains how a screen becomes a prompt.
  it('shows a descriptor whole, including the prefetch argument mapping', async () => {
    seedAuth()
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [descriptor] })))

    renderTab()

    expect(await screen.findByText('order_detail')).toBeInTheDocument()
    expect(screen.getByText('entity (one record)')).toBeInTheDocument()
    expect(screen.getByText('refund_order')).toBeInTheDocument()
    expect(screen.getByText('get_order(order_id ← $context_id)')).toBeInTheDocument()
    expect(screen.getByText('Status, ETA (≤800 chars)')).toBeInTheDocument()
  })

  // Read-only is the point: a console edit would be overwritten by the next
  // deploy's handshake, which is the least believable failure there is.
  it('offers no edit, states why, and warns that a removal comes back on the next deploy', async () => {
    seedAuth()
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [descriptor] })))
    const user = userEvent.setup()

    renderTab()

    expect(await screen.findByText('order_detail')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument()
    expect(screen.getByText(/registered by the SDK on every deploy/)).toBeInTheDocument()
    // The prefetch runs through the same Dispatch() as a model-issued call.
    expect(screen.getByText(/read_only/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText(/next SDK deploy registers it again/)).toBeInTheDocument()
  })

  it('renders an empty registry as a normal state, not an error', async () => {
    seedAuth()
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [] })))

    renderTab()

    expect(await screen.findByText('No app contexts registered')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
