import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { AgentToolsPage } from './AgentToolsPage'

const ORG_ID = '00000000-0000-0000-0000-0000000000o1'
const POOL_ID = '00000000-0000-0000-0000-0000000000p1'
const SECRET_ID = '00000000-0000-0000-0000-0000000000s1'

const pool = {
  id: POOL_ID,
  org_id: ORG_ID,
  name: 'orders-api',
  status: 'active',
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const secret = {
  id: SECRET_ID,
  org_id: ORG_ID,
  name: 'orders-webhook-signing',
  type: 'opaque',
  hint: { last4: '9f2a' },
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function tool(overrides: Record<string, unknown>) {
  return {
    id: 't1',
    org_id: ORG_ID,
    name: 'lookup_order',
    side_effect_class: 'read_only',
    cost_weight: 1,
    backing: 'native',
    backing_ref: { kind: 'dataset_stats' },
    status: 'enabled',
    managed_by: 'console',
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    ...overrides,
  }
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/agent-tools']}>
        <AgentToolsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function stubFetch(
  handler: (path: string, req: Request) => Response | undefined,
): { bodies: Record<string, unknown>[] } {
  const bodies: Record<string, unknown>[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      if (req.method === 'POST' || req.method === 'PUT') {
        bodies.push(JSON.parse(await req.clone().text()) as Record<string, unknown>)
      }
      return handler(path, req) ?? jsonResponse({ data: [] })
    }),
  )
  return { bodies }
}

function baseHandler(tools: unknown[]) {
  return (path: string, req: Request): Response | undefined => {
    if (path === `/api/v1/organizations/${ORG_ID}/agent-tools`) {
      if (req.method === 'POST') return jsonResponse({ data: tool({}) }, 201)
      return jsonResponse({ data: tools })
    }
    if (path === `/api/v1/organizations/${ORG_ID}/tool-worker-pools`) {
      return jsonResponse({ data: [pool] })
    }
    if (path === `/api/v1/organizations/${ORG_ID}/secrets`) {
      return jsonResponse({ data: [secret] })
    }
    return undefined
  }
}

async function openExternalForm(user: ReturnType<typeof userEvent.setup>, transport: RegExp) {
  await user.click(await screen.findByRole('button', { name: 'New tool' }))
  await user.type(screen.getByLabelText('Name'), 'lookup_order')
  await selectOption(user, screen.getByLabelText('Backing'), /External/)
  await selectOption(user, screen.getByLabelText('Transport'), transport)
}

afterEach(() => {
  resetAuth()
  useContextStore.setState({ organizationId: null, workspaceId: null })
  vi.unstubAllGlobals()
})

describe('AgentToolsPage', () => {
  it('prompts to select an org when none is active', () => {
    renderPage()
    expect(screen.getByText(/Select an organization/)).toBeInTheDocument()
  })

  // The question P-208 exists to answer is "why wasn't tool X offered?". The
  // table has to show the routing, AND state that not offered ≠ not allowed —
  // without that sentence an operator reads an empty Routing cell as a revoked
  // permission.
  it('shows each tool routing and says that not offered is not the same as not allowed', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch(
      baseHandler([
        tool({
          id: 't1',
          name: 'refund_order',
          routing: { keywords: ['refund', 'money back'], patterns: ['\\bORD-\\d+\\b'], priority: 5 },
        }),
        tool({ id: 't2', name: 'stats' }),
        tool({ id: 't3', name: 'catch_all', routing: { fallback: true } }),
      ]),
    )

    renderPage()

    expect(await screen.findByText('2 kw · 1 re · p5')).toBeInTheDocument()
    // No routing is a real configuration — the tool competes on its name.
    expect(screen.getByText('name only')).toBeInTheDocument()
    expect(screen.getByText('fallback')).toBeInTheDocument()
    expect(screen.getByText(/still callable by name/)).toBeInTheDocument()
  })

  it('saves the routing metadata the operator typed', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    const { bodies } = stubFetch(baseHandler([]))
    const user = userEvent.setup()

    renderPage()
    await user.click(await screen.findByRole('button', { name: 'New tool' }))
    await user.type(screen.getByLabelText('Name'), 'refund_order')
    await user.type(screen.getByLabelText('Keywords'), 'refund,money back,')
    await user.type(screen.getByLabelText(/Patterns/), '\\bORD-\\d+\\b,')
    await user.clear(screen.getByLabelText('Priority'))
    await user.type(screen.getByLabelText('Priority'), '5')
    await user.click(screen.getByRole('switch', { name: /fallback/i }))
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(bodies.length).toBe(1))
    expect(bodies[0]).toMatchObject({
      name: 'refund_order',
      routing: {
        keywords: ['refund', 'money back'],
        patterns: ['\\bORD-\\d+\\b'],
        priority: 5,
        fallback: true,
      },
    })
  })

  // The server reports a bad regex per index. Anything less specific leaves
  // the operator re-reading every pattern by eye to find the broken one.
  it('puts an invalid regular expression on the pattern chip the server rejected', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch((path, req) => {
      if (path === `/api/v1/organizations/${ORG_ID}/agent-tools` && req.method === 'POST') {
        return jsonResponse(
          {
            error: {
              code: 'VALIDATION_FAILED',
              message: 'validation failed',
              request_id: 'req_1',
              details: [
                {
                  field: 'routing.patterns[1]',
                  issue: 'invalid regular expression: missing closing )',
                },
              ],
            },
          },
          422,
        )
      }
      return baseHandler([])(path, req)
    })
    const user = userEvent.setup()

    renderPage()
    await user.click(await screen.findByRole('button', { name: 'New tool' }))
    await user.type(screen.getByLabelText('Name'), 'refund_order')
    await user.type(screen.getByLabelText(/Patterns/), '\\bok\\b,(unclosed,')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    const alert = await screen.findByText(/invalid regular expression: missing closing \)/)
    // Named: it points at the second chip, not at the field as a whole.
    expect(alert.textContent).toContain('(unclosed')
  })

  it('shows where each tool executes, and by what transport', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch(
      baseHandler([
        tool({ id: 't1', name: 'stats', backing: 'native' }),
        tool({
          id: 't2',
          name: 'lookup_order',
          backing: 'external',
          backing_ref: { transport: 'worker', pool: 'orders-api' },
          managed_by: 'sdk',
        }),
        tool({
          id: 't3',
          name: 'refund_order',
          backing: 'external',
          backing_ref: { transport: 'webhook', url: 'https://api.example.com/hook' },
        }),
      ]),
    )

    renderPage()

    expect(await screen.findByText('Worker pool · orders-api')).toBeInTheDocument()
    expect(screen.getByText('Webhook · https://api.example.com/hook')).toBeInTheDocument()
    expect(screen.getByText('managed by worker')).toBeInTheDocument()
  })

  // Fence D2: an sdk-registered tool's definition belongs to the worker
  // manifest. A console save would be overwritten on the next registration —
  // and, since the console upsert carries no managed_by, would silently demote
  // the row to a console tool first. It still OPENS, read-only: its routing is
  // exactly what someone asking "why wasn't my tool offered" needs to read.
  it('opens a worker-managed tool read-only, with no way to save it', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    const { bodies } = stubFetch(
      baseHandler([
        tool({
          id: 't2',
          name: 'lookup_order',
          backing: 'external',
          backing_ref: { transport: 'worker', pool: 'orders-api' },
          managed_by: 'sdk',
          routing: { keywords: ['refund'], patterns: ['\\bORD-\\d+\\b'], priority: 5 },
        }),
      ]),
    )
    const user = userEvent.setup()

    renderPage()

    // Not "Edit" — the label itself says the console does not own this row.
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: 'View' }))

    expect(await screen.findByText(/Managed by a worker manifest/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
    // The routing it was registered with is readable.
    expect(screen.getByText('refund')).toBeInTheDocument()
    expect(screen.getByText('\\bORD-\\d+\\b')).toBeInTheDocument()
    expect(screen.getByLabelText('Name')).toBeDisabled()
    expect(bodies.length).toBe(0)
  })

  it('builds a worker backing_ref from the pool picked out of the closed list', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    const { bodies } = stubFetch(baseHandler([]))
    const user = userEvent.setup()

    renderPage()
    await openExternalForm(user, /Worker/)
    await selectOption(user, screen.getByLabelText('Worker pool'), 'orders-api')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(bodies.length).toBe(1))
    expect(bodies[0]).toMatchObject({
      name: 'lookup_order',
      backing: 'external',
      backing_ref: { transport: 'worker', pool: 'orders-api' },
    })
  })

  it('builds a webhook backing_ref with the picked signing secret and timeout', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    const { bodies } = stubFetch(baseHandler([]))
    const user = userEvent.setup()

    renderPage()
    await openExternalForm(user, /Webhook/)
    await user.type(screen.getByLabelText('Endpoint URL'), 'https://api.example.com/pradra/tools')
    await selectOption(user, screen.getByRole('combobox', { name: /signing secret/i }), /orders-webhook-signing/)
    await user.type(screen.getByLabelText(/Timeout/), '45')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(bodies.length).toBe(1))
    expect(bodies[0]).toMatchObject({
      backing: 'external',
      backing_ref: {
        transport: 'webhook',
        url: 'https://api.example.com/pradra/tools',
        secret_id: SECRET_ID,
        timeout_seconds: 45,
      },
    })
  })

  it('blocks a non-https webhook URL before any request is sent', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    const { bodies } = stubFetch(baseHandler([]))
    const user = userEvent.setup()

    renderPage()
    await openExternalForm(user, /Webhook/)
    await user.type(screen.getByLabelText('Endpoint URL'), 'http://api.example.com/hook')
    await selectOption(user, screen.getByRole('combobox', { name: /signing secret/i }), /orders-webhook-signing/)

    expect(screen.getByRole('button', { name: 'Create' })).toBeDisabled()
    expect(bodies.length).toBe(0)
  })

  // A private/loopback/metadata address is refused by the server. It has to
  // land on the field, not as "something went wrong".
  it("shows the server's 422 for a refused webhook URL on the URL field", async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: null })
    stubFetch((path, req) => {
      if (path === `/api/v1/organizations/${ORG_ID}/agent-tools` && req.method === 'POST') {
        return jsonResponse(
          {
            error: {
              code: 'VALIDATION_FAILED',
              message: 'backing_ref.url must not resolve to a private or loopback address',
              request_id: 'req_1',
            },
          },
          422,
        )
      }
      return baseHandler([])(path, req)
    })
    const user = userEvent.setup()

    renderPage()
    await openExternalForm(user, /Webhook/)
    await user.type(screen.getByLabelText('Endpoint URL'), 'https://10.0.0.5/hook')
    await selectOption(user, screen.getByRole('combobox', { name: /signing secret/i }), /orders-webhook-signing/)
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(
      await screen.findByText('backing_ref.url must not resolve to a private or loopback address'),
    ).toBeInTheDocument()
  })
})
