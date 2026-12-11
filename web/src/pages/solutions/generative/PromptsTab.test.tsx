import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { jsonResponse, resetAuth, seedAuth } from '../../../test/helpers'
import { useToastStore } from '../../../stores/toast'
import { PromptsTab } from './PromptsTab'

const CAP = '00000000-0000-0000-0000-0000000000c1'
const PROMPTS = `/api/v1/capabilities/${CAP}/prompts`
const GATE = `/api/v1/capabilities/${CAP}/eval-gate`
const ACTIVATE = `/api/v1/capabilities/${CAP}/prompts/1/activate`

const versions = {
  data: [
    {
      id: 'p1',
      capability_id: CAP,
      version: 1,
      template: 'Summarize {{doc}}',
      generation_config: {},
      active: false,
      created_at: '2026-07-01T00:00:00Z',
      updated_at: '2026-07-01T00:00:00Z',
    },
  ],
  page: { number: 1, size: 100, total_pages: 1, total_items: 1 },
}

type Handler = (path: string, method: string) => Response

function stubFetch(handler: Handler): ReturnType<typeof vi.fn> {
  const fn = vi.fn(async (input: Request | string, init?: RequestInit) => {
    const req = input as Request
    const path = new URL(typeof input === 'string' ? input : req.url, 'http://localhost').pathname
    const method = (typeof input === 'string' ? init?.method : req.method) ?? 'GET'
    return handler(path, method)
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderTab() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <PromptsTab capabilityId={CAP} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  resetAuth()
  useToastStore.setState({ toasts: [] })
})

describe('PromptsTab deploy guard', () => {
  it('refuses to activate a version that has not passed its evaluation gate', async () => {
    seedAuth()
    const fetchFn = stubFetch((path, method) => {
      if (path === PROMPTS && method === 'GET') return jsonResponse(versions)
      if (path === GATE) {
        return jsonResponse({
          data: {
            passed: false,
            checks: [{ metric: 'golden_set_score', operator: '>=', threshold: 0.8, passed: false, reason: 'golden_set_score 0.40 < 0.80' }],
          },
        })
      }
      if (path === ACTIVATE) return jsonResponse({ data: versions.data[0] })
      return jsonResponse({ data: {} })
    })

    renderTab()
    const user = userEvent.setup()
    const deploy = await screen.findByRole('button', { name: /deploy/i })
    await user.click(deploy)

    // The gate was checked, and the failing reason surfaced as an error toast…
    await waitFor(() => {
      const t = useToastStore.getState().toasts
      expect(t.some((x) => x.variant === 'error' && /golden_set_score 0.40 < 0.80/.test(x.title))).toBe(
        true,
      )
    })
    // …but activation was NEVER attempted: an unevaluated prompt cannot deploy.
    const activateCalled = fetchFn.mock.calls.some(([input]) => {
      const url = typeof input === 'string' ? input : (input as Request).url
      return url.includes('/prompts/1/activate')
    })
    expect(activateCalled).toBe(false)
  })

  it('activates when the gate passes', async () => {
    seedAuth()
    const fetchFn = stubFetch((path, method) => {
      if (path === PROMPTS && method === 'GET') return jsonResponse(versions)
      if (path === GATE) return jsonResponse({ data: { passed: true, checks: [] } })
      if (path === ACTIVATE) return jsonResponse({ data: { ...versions.data[0], active: true } })
      return jsonResponse({ data: {} })
    })

    renderTab()
    const user = userEvent.setup()
    const deploy = await screen.findByRole('button', { name: /deploy/i })
    await user.click(deploy)

    await waitFor(() => {
      const activateCalled = fetchFn.mock.calls.some(([input]) => {
        const url = typeof input === 'string' ? input : (input as Request).url
        return url.includes('/prompts/1/activate')
      })
      expect(activateCalled).toBe(true)
    })
  })
})
