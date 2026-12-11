import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse } from '../../test/helpers'
import { RetrainingSection } from './RetrainingSection'

type RetrainingRun = components['schemas']['RetrainingRun']
type RetrainingPolicy = components['schemas']['RetrainingPolicy']

const CAP_ID = '00000000-0000-0000-0000-0000000000c1'
const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const POLICY = `/api/v1/capabilities/${CAP_ID}/retraining-policy`
const RUNS = `/api/v1/capabilities/${CAP_ID}/retraining-runs`

function run(overrides: Partial<RetrainingRun> = {}): RetrainingRun {
  return {
    id: 'run-1',
    workspace_id: WS_ID,
    capability_id: CAP_ID,
    trigger: 'drift',
    status: 'awaiting_approval',
    created_at: '2026-07-10T00:00:00Z',
    updated_at: '2026-07-10T00:00:00Z',
    reason: 'candidate passed the gate; awaiting owner approval',
    acceptance_check: {
      passed: true,
      checks: [{ metric: 'f1', operator: '>=', threshold: 0.8, actual: 0.91, passed: true }],
    },
    ...overrides,
  }
}

function policy(overrides: Partial<RetrainingPolicy> = {}): RetrainingPolicy {
  return {
    id: 'p1',
    workspace_id: WS_ID,
    capability_id: CAP_ID,
    enabled: true,
    schedule_enabled: false,
    drift_enabled: true,
    drift_threshold: 0.25,
    min_interval_seconds: 86400,
    max_auto_promotions: 2,
    approval_mode: 'approval_required',
    created_at: '2026-07-10T00:00:00Z',
    updated_at: '2026-07-10T00:00:00Z',
    ...overrides,
  }
}

const emptyRuns = { data: [], page: { number: 1, size: 10, total_pages: 0, total_items: 0 } }

function runsPage(rows: RetrainingRun[]) {
  return { data: rows, page: { number: 1, size: 10, total_pages: 1, total_items: rows.length } }
}

interface Call {
  path: string
  method: string
  body?: unknown
}
let calls: Call[] = []

function stubFetch(handler: (path: string, method: string, body?: unknown) => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = input as Request
      const path = new URL(typeof input === 'string' ? input : req.url, 'http://localhost').pathname
      const method = (typeof input === 'string' ? init?.method : req.method) ?? 'GET'
      let body: unknown
      const raw = typeof input === 'string' ? (init?.body as string) : await req.clone().text()
      if (raw) {
        try {
          body = JSON.parse(raw)
        } catch {
          body = raw
        }
      }
      calls.push({ path, method, body })
      return handler(path, method, body)
    }),
  )
}

function renderSection() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <RetrainingSection capabilityId={CAP_ID} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  calls = []
  useContextStore.setState({
    organizationId: 'org-1',
    organizationName: 'Org',
    workspaceId: WS_ID,
    workspaceName: 'WS',
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RetrainingSection', () => {
  it('treats a missing policy as "not configured yet", not an error', async () => {
    stubFetch((path) => {
      if (path === POLICY) return jsonResponse({ error: { code: 'NOT_FOUND' } }, 404)
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText(/no policy yet/i)).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    // Manual retraining stays available for an unconfigured capability.
    expect(screen.getByRole('button', { name: /retrain now/i })).toBeInTheDocument()
  })

  it('hydrates the form from the policy in human units, never raw seconds', async () => {
    stubFetch((path) => {
      if (path === POLICY)
        return jsonResponse({
          data: policy({ schedule_enabled: true, schedule_interval_seconds: 604800 }),
        })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    const schedule = (await screen.findByLabelText('Schedule interval')) as HTMLInputElement
    await waitFor(() => expect(schedule.value).toBe('7'))
    expect(screen.getByLabelText('Schedule unit')).toHaveTextContent('days')

    const cooldown = screen.getByLabelText('Cooldown') as HTMLInputElement
    expect(cooldown.value).toBe('1')
    expect(screen.getByLabelText('Cooldown unit')).toHaveTextContent('days')
    // 86400 must never appear on screen.
    expect(screen.queryByDisplayValue('86400')).not.toBeInTheDocument()
  })

  // The exact bug that was fixed in the backend, guarded from the client side.
  it('sends max_auto_promotions: 0 rather than dropping the falsy value', async () => {
    stubFetch((path, method) => {
      if (path === POLICY && method === 'PUT') return jsonResponse({ data: policy({ max_auto_promotions: 0 }) })
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    // Wait for the policy to hydrate the form. Typing before it lands would be
    // overwritten by react-hook-form's `values` re-sync — which is why the
    // component does not render the form until the query settles.
    const budget = (await screen.findByLabelText('Max automatic promotions')) as HTMLInputElement
    await waitFor(() => expect(budget.value).toBe('2'))
    // fireEvent.change replaces the value outright; userEvent.clear+type is
    // fiddly on a number input.
    fireEvent.change(budget, { target: { value: '0' } })
    expect(budget.value).toBe('0')
    await userEvent.click(screen.getByRole('button', { name: /save policy/i }))

    await waitFor(() => {
      const put = calls.find((c) => c.path === POLICY && c.method === 'PUT')
      expect(put).toBeDefined()
      expect((put!.body as Record<string, unknown>).max_auto_promotions).toBe(0)
    })
  })

  // The cooldown is guarded in three layers: `min={1}` on the input (which the
  // browser — and jsdom — enforces before submit), the Zod schema, and the
  // server's 422. The first layer is what a user actually meets, so that is
  // what this asserts; the Zod message is covered directly in policy.test.ts.
  it('refuses a cooldown below the floor before it reaches the server', async () => {
    stubFetch((path) => {
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    const cooldown = (await screen.findByLabelText('Cooldown')) as HTMLInputElement
    await waitFor(() => expect(cooldown.value).toBe('1'))
    fireEvent.change(cooldown, { target: { value: '0' } })
    await userEvent.click(screen.getByRole('button', { name: /save policy/i }))

    await new Promise((r) => setTimeout(r, 50))
    expect(cooldown.checkValidity()).toBe(false)
    expect(calls.some((c) => c.method === 'PUT')).toBe(false)
  })

  it('warns that a zero budget disarms automatic promotion', async () => {
    stubFetch((path) => {
      if (path === POLICY)
        return jsonResponse({ data: policy({ approval_mode: 'automatic', max_auto_promotions: 0 }) })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText(/no candidate is promoted automatically/i)).toBeInTheDocument()
  })

  // Approving changes the production model version. It must show the evidence.
  it('requires confirmation to approve, and shows the acceptance check first', async () => {
    stubFetch((path, method) => {
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === '/api/v1/retraining-runs/run-1/approve' && method === 'POST')
        return jsonResponse({ data: run({ status: 'promoted' }) })
      if (path === RUNS) return jsonResponse(runsPage([run()]))
      return jsonResponse({ data: [] })
    })
    renderSection()

    await userEvent.click(await screen.findByRole('button', { name: /^approve$/i }))

    const dialog = await screen.findByRole('dialog')
    // The owner sees which rule passed and by how much, plus the comparison
    // reason — not just a button.
    expect(within(dialog).getByText('f1 >= 0.8 (actual 0.91)')).toBeInTheDocument()
    expect(within(dialog).getByText(/awaiting owner approval/i)).toBeInTheDocument()
    // Not yet promoted: the click opened a dialog, it did not act.
    expect(calls.some((c) => c.path.endsWith('/approve'))).toBe(false)

    await userEvent.click(within(dialog).getByRole('button', { name: /promote to production/i }))
    await waitFor(() =>
      expect(calls.some((c) => c.path === '/api/v1/retraining-runs/run-1/approve')).toBe(true),
    )
  })

  it('surfaces a re-checked gate failure at approval time as a real outcome', async () => {
    stubFetch((path, method) => {
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === '/api/v1/retraining-runs/run-1/approve' && method === 'POST')
        return jsonResponse(
          { error: { code: 'VALIDATION_FAILED', message: 'approval blocked: f1 0.90 < 0.95' } },
          422,
        )
      if (path === RUNS) return jsonResponse(runsPage([run()]))
      return jsonResponse({ data: [] })
    })
    renderSection()

    await userEvent.click(await screen.findByRole('button', { name: /^approve$/i }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: /promote to production/i }))

    await waitFor(() =>
      expect(calls.some((c) => c.path.endsWith('/approve'))).toBe(true),
    )
    // The dialog closes and the run list is refetched; nothing crashes.
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('offers approve/reject only for a candidate awaiting approval', async () => {
    stubFetch((path) => {
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === RUNS)
        return jsonResponse(
          runsPage([run({ id: 'r-promoted', status: 'promoted' }), run({ id: 'r-parked' })]),
        )
      return jsonResponse({ data: [] })
    })
    renderSection()

    const table = await screen.findByRole('table')
    const rows = within(table).getAllByRole('row').slice(1)
    expect(within(rows[0]).queryByRole('button', { name: /^approve$/i })).not.toBeInTheDocument()
    expect(within(rows[1]).getByRole('button', { name: /^approve$/i })).toBeInTheDocument()
  })

  it('renders a rejected run without the failure styling reserved for pipeline errors', async () => {
    stubFetch((path) => {
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === RUNS)
        return jsonResponse(
          runsPage([
            run({
              id: 'r-rejected',
              status: 'rejected',
              reason: "candidate f1 0.85 is worse than the active model's 0.95",
            }),
          ]),
        )
      return jsonResponse({ data: [] })
    })
    renderSection()

    const badge = await screen.findByText('rejected')
    // Warning, not danger: the safety controls worked, production was untouched.
    expect(badge.dataset.kind).toBe('warning')
    expect(badge.dataset.kind).not.toBe('danger')
    expect(screen.getByText(/worse than the active model/i)).toBeInTheDocument()
  })

  it('offers to skip the cooldown when the trigger conflicts, and only then', async () => {
    stubFetch((path, method) => {
      if (path === POLICY) return jsonResponse({ data: policy() })
      if (path === RUNS && method === 'POST')
        return jsonResponse(
          { error: { code: 'CONFLICT', message: 'cooldown active: 3h remaining of the 24h minimum interval' } },
          409,
        )
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    await userEvent.click(await screen.findByRole('button', { name: /retrain now/i }))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText(/skips the cooldown/i)).toBeInTheDocument()

    await userEvent.click(within(dialog).getByRole('button', { name: /skip cooldown and retrain/i }))
    await waitFor(() => {
      const forced = calls.filter((c) => c.path === RUNS && c.method === 'POST')
      expect(forced).toHaveLength(2)
      expect((forced[0].body as Record<string, unknown>).force).toBe(false)
      expect((forced[1].body as Record<string, unknown>).force).toBe(true)
    })
  })
})
