import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { CreateGenerativeWizard } from './CreateGenerativeWizard'

const WS = '00000000-0000-0000-0000-0000000000w1'
const CREATE = `/api/v1/workspaces/${WS}/generative-capabilities`

type Body = Record<string, unknown>

function stubFetch(onCreate: (body: Body) => void) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = input as Request
      const url = typeof input === 'string' ? input : req.url
      const path = new URL(url, 'http://localhost').pathname
      const method = (typeof input === 'string' ? init?.method : req.method) ?? 'GET'
      if (path === '/api/v1/ai-solutions') return jsonResponse({ data: [] })
      if (path === CREATE && method === 'POST') {
        // openapi-fetch passes a Request with the JSON body; read it off there.
        const text =
          typeof input === 'string'
            ? ((init?.body as string) ?? '{}')
            : await req.clone().text()
        const parsed = JSON.parse(text || '{}')
        onCreate(parsed)
        return jsonResponse({ data: { id: 'cap-new', ...parsed } }, 201)
      }
      return jsonResponse({ data: {} })
    }),
  )
}

function renderWizard(onCreated: (id: string) => void) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <CreateGenerativeWizard open onOpenChange={() => {}} workspaceId={WS} onCreated={onCreated} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  resetAuth()
})

describe('CreateGenerativeWizard', () => {
  it('creates a generative capability auto-attached to the system solution', async () => {
    seedAuth()
    let sentBody: Body | null = null
    stubFetch((b) => {
      sentBody = b
    })
    const onCreated = vi.fn()
    renderWizard(onCreated)
    const user = userEvent.setup()

    // Step 1: name + type.
    await user.type(screen.getByLabelText('Name'), 'Ticket Summarizer')
    await selectOption(user, screen.getByLabelText('Type'), 'Summarization')
    await user.click(screen.getByRole('button', { name: 'Next' }))

    // Step 2: input fields, then create.
    const inputs = await screen.findByLabelText(/Input fields/)
    await user.clear(inputs)
    await user.type(inputs, 'ticket_body')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => expect(onCreated).toHaveBeenCalledWith('cap-new'))
    expect(sentBody).toMatchObject({
      name: 'Ticket Summarizer',
      type: 'summarization',
      input_fields: ['ticket_body'],
    })
    // Auto path: no solution_id — the backend attaches the system solution.
    expect(sentBody).not.toHaveProperty('solution_id')
  })
})
