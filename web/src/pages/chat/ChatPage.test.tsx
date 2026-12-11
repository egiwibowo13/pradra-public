import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { ChatPage } from './ChatPage'

const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'
const SESSION_ID = '00000000-0000-0000-0000-00000000000s'

const capability = {
  id: CAP_ID,
  solution_id: 'sol-1',
  name: 'Support answers',
  type: 'text_generation',
  input_schema: { inputs: [{ name: 'input', type: 'text' }] },
  output_schema: {},
  status: 'deployed',
  version: 1,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const session = {
  id: SESSION_ID,
  capability_id: CAP_ID,
  org_id: 'org-1',
  workspace_id: WS_ID,
  title: 'Order 12345',
  status: 'active',
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function frame(name: string, payload: unknown): string {
  return `event: ${name}\ndata: ${JSON.stringify(payload)}\n\n`
}

function sseResponse(chunks: string[]): Response {
  const encoder = new TextEncoder()
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const c of chunks) controller.enqueue(encoder.encode(c))
      controller.close()
    },
  })
  return new Response(body, {
    status: 200,
    headers: { 'Content-Type': 'text/event-stream', 'X-Pradra-Stream-Version': '1' },
  })
}

interface Options {
  messages?: unknown[]
  stream?: () => Response
  sessionStatus?: string
}

function stubFetch(opts: Options = {}): { streamBodies: Record<string, unknown>[] } {
  const streamBodies: Record<string, unknown>[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      if (path === '/api/v1/sessions') {
        return jsonResponse({
          data: [{ ...session, status: opts.sessionStatus ?? 'active' }],
        })
      }
      if (path === `/api/v1/sessions/${SESSION_ID}/messages`) {
        return jsonResponse({ data: opts.messages ?? [] })
      }
      if (path === `/api/v1/workspaces/${WS_ID}/generative-capabilities`) {
        return jsonResponse({ data: [capability] })
      }
      if (path === '/api/v1/ai-solutions') return jsonResponse({ data: [] })
      if (path === `/api/v1/predict/${CAP_ID}/stream`) {
        streamBodies.push(JSON.parse(await req.clone().text()) as Record<string, unknown>)
        return opts.stream ? opts.stream() : sseResponse([frame('done', { status: 'succeeded' })])
      }
      return jsonResponse({ data: [] })
    }),
  )
  return { streamBodies }
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/chat/${SESSION_ID}`]}>
        <Routes>
          <Route path="/chat/:sessionId" element={<ChatPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

async function sendMessage(user: ReturnType<typeof userEvent.setup>, text: string) {
  const box = await screen.findByLabelText('Message')
  await user.type(box, text)
  await user.click(screen.getByRole('button', { name: 'Send' }))
}

afterEach(() => {
  resetAuth()
  useContextStore.setState({ organizationId: null, workspaceId: null })
  vi.unstubAllGlobals()
})

describe('ChatPage', () => {
  it('prompts to select a workspace when none is active', () => {
    renderPage()
    expect(screen.getByText(/Select a workspace/)).toBeInTheDocument()
  })

  it('streams an answer and reports usage and cost from done', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    const { streamBodies } = stubFetch({
      stream: () =>
        sseResponse([
          frame('state', { phase: 'generating' }),
          frame('delta', { text: 'It shipped ' }),
          frame('delta', { text: 'on Tuesday.' }),
          frame('done', {
            status: 'succeeded',
            usage: { input_tokens: 120, output_tokens: 8 },
            cost_usd: 0.00042,
          }),
        ]),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'Where is order 12345?')

    expect(await screen.findByText('It shipped on Tuesday.')).toBeInTheDocument()
    expect(screen.getByText('120 in / 8 out')).toBeInTheDocument()
    expect(screen.getByText('$0.000420')).toBeInTheDocument()
    // The turn goes to the STREAM endpoint, carrying the session so the
    // serving path records it — never to POST /sessions/{id}/messages.
    expect(streamBodies[0]).toMatchObject({
      inputs: { input: 'Where is order 12345?' },
      session_id: SESSION_ID,
    })
  })

  it('shows an exhausted budget as RATE_LIMITED with zero answer text', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    stubFetch({
      stream: () =>
        sseResponse([
          frame('error', {
            code: 'RATE_LIMITED',
            message: 'monthly token budget exhausted',
            request_id: 'req_1',
          }),
        ]),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'hello')

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('RATE_LIMITED: monthly token budget exhausted')
    // The gate runs before the first byte, so there is nothing to show.
    expect(screen.queryByText(/▌/)).not.toBeInTheDocument()
  })

  it('renders a content-filtered answer neutrally, not as a failure', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    stubFetch({
      stream: () =>
        sseResponse([
          frame('delta', { text: '[response withheld]' }),
          frame('done', { status: 'succeeded', content_filtered: true }),
        ]),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'hello')

    expect(await screen.findByText('[response withheld]')).toBeInTheDocument()
    expect(screen.getByText('partially withheld by the content filter')).toBeInTheDocument()
    // Neutral: a filtered answer is the safety control working.
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('closes cleanly on approval_required, showing the proposed call and no spinner', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    stubFetch({
      stream: () =>
        sseResponse([
          frame('tool_call', { tool: 'refund_order' }),
          frame('approval_required', {
            run_id: 'run-1',
            step_id: 'step-1',
            tool: 'refund_order',
            args: { order_id: 12345 },
          }),
        ]),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'refund it')

    expect(await screen.findByText('Waiting for approval')).toBeInTheDocument()
    // The approver must see exactly what will execute.
    expect(screen.getByText(/"order_id": 12345/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open the run trace' })).toHaveAttribute(
      'href',
      '/agent-runs/run-1',
    )
    expect(screen.getByRole('link', { name: 'Approval queue' })).toBeInTheDocument()
    // Parked is not "still streaming": the composer is usable again.
    expect(screen.getByRole('button', { name: 'Send' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Stop' })).not.toBeInTheDocument()
  })

  it('never shows a tool result payload — only name, outcome and duration', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    stubFetch({
      stream: () =>
        sseResponse([
          frame('tool_call', { tool: 'get_order' }),
          frame('tool_result', { tool: 'get_order', is_error: false, duration_ms: 120 }),
          frame('delta', { text: 'Shipped.' }),
          frame('done', { status: 'succeeded' }),
        ]),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'where is it')

    await screen.findByText('Shipped.')
    await userEvent.click(screen.getByRole('button', { name: /2 events/ }))
    expect(screen.getByText('tool_result get_order → ok (120ms)')).toBeInTheDocument()
    // There is deliberately no payload on the wire, so there must be nothing
    // offering to show one.
    expect(screen.queryByRole('button', { name: /view result/i })).not.toBeInTheDocument()
  })

  it('stops a running stream on demand, and says an agent run is not cancelled by it', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    // A stream that keeps the connection open until the reader is cancelled.
    let cancelled = false
    stubFetch({
      stream: () => {
        const encoder = new TextEncoder()
        const body = new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(encoder.encode(frame('delta', { text: 'thinking' })))
          },
          cancel() {
            cancelled = true
          },
        })
        return new Response(body, {
          status: 200,
          headers: { 'Content-Type': 'text/event-stream' },
        })
      },
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'long question')

    const stop = await screen.findByRole('button', { name: 'Stop' })
    await user.click(stop)

    await waitFor(() => expect(screen.getByRole('button', { name: 'Send' })).toBeInTheDocument())
    // Cancelling the READER is what unblocks a read already waiting on the
    // network; a loop that merely stops iterating would sit here forever.
    expect(cancelled).toBe(true)
    // This capability is generative, so hanging up really does end generation.
    expect(screen.getByText('Stopped. Hanging up ends the generation.')).toBeInTheDocument()
  })

  it('sends the second turn into the same session as the first', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    const { streamBodies } = stubFetch({
      stream: () => sseResponse([frame('delta', { text: 'ok' }), frame('done', { status: 'succeeded' })]),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'first')
    await screen.findByText('ok')
    await sendMessage(user, 'second')

    await waitFor(() => expect(streamBodies).toHaveLength(2))
    // Memory (P-204) is the server replaying this session's transcript; what
    // the client owes is the same session_id on every turn. Whether the model
    // then USES that history is model behaviour and needs a live provider.
    expect(streamBodies[0]).toMatchObject({ session_id: SESSION_ID })
    expect(streamBodies[1]).toMatchObject({ inputs: { input: 'second' }, session_id: SESSION_ID })
  })

  it('loads a stored transcript when the conversation opens', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    stubFetch({
      messages: [
        { id: 'm1', session_id: SESSION_ID, seq: 1, role: 'user', content: 'Where is order 12345?', created_at: 'x' },
        {
          id: 'm2',
          session_id: SESSION_ID,
          seq: 2,
          role: 'assistant',
          content: 'It shipped on Tuesday.',
          tool_digest: { get_order: '{…}', _truncated: true },
          created_at: 'x',
        },
      ],
    })

    renderPage()

    expect(await screen.findByText('It shipped on Tuesday.')).toBeInTheDocument()
    // A tool digest is what the model was SHOWN, not what it said — it is a
    // trace note, never assistant prose.
    expect(screen.getByText('tool data seen: get_order')).toBeInTheDocument()
  })

  it('refuses turns on an archived session and says why', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    stubFetch({ sessionStatus: 'archived' })

    renderPage()

    // Disabled with the reason stated, never a composer that silently vanishes.
    expect(await screen.findByText(/stays readable, but takes no further turns/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Message')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Unarchive' })).toBeInTheDocument()
  })

  it('reports a stream that never opened as an ordinary request failure', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    // A request-shape failure answers as normal HTTP BEFORE the 200 status
    // line, so it is not a mid-stream error event.
    stubFetch({
      stream: () =>
        jsonResponse(
          { error: { code: 'VALIDATION_FAILED', message: 'inputs.input is required' } },
          422,
        ),
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'hello')

    expect(await screen.findByRole('alert')).toHaveTextContent('inputs.input is required')
  })

  it('does not re-read the transcript after a turn, so live text is what stays on screen', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
    const fetchSpy = vi.fn()
    stubFetch({
      stream: () =>
        sseResponse([frame('delta', { text: 'live text' }), frame('done', { status: 'succeeded' })]),
    })
    const realFetch = globalThis.fetch as unknown as (r: Request) => Promise<Response>
    vi.stubGlobal('fetch', async (r: Request) => {
      fetchSpy(new URL(r.url, 'http://localhost').pathname)
      return realFetch(r)
    })
    const user = userEvent.setup()

    renderPage()
    await sendMessage(user, 'hi')
    await screen.findByText('live text')

    // Exactly one transcript read: the one that ran when the conversation
    // opened. Refetching would replace the concatenated deltas with the stored
    // text and hide any discrepancy between them — which is the one thing this
    // page exists to make visible.
    await waitFor(() => expect(fetchSpy).toHaveBeenCalled())
    const reads = fetchSpy.mock.calls.filter(
      (c) => c[0] === `/api/v1/sessions/${SESSION_ID}/messages`,
    )
    expect(reads).toHaveLength(1)
  })
})
