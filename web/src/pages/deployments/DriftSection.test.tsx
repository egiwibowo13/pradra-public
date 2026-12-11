import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse } from '../../test/helpers'
import { DriftSection } from './DriftSection'

type DriftRun = components['schemas']['DriftRun']

const DEP_ID = '00000000-0000-0000-0000-0000000000d1'
const LATEST = `/api/v1/deployments/${DEP_ID}/drift`
const RUNS = `/api/v1/deployments/${DEP_ID}/drift-runs`

function run(overrides: Partial<DriftRun> = {}): DriftRun {
  return {
    id: 'run-1',
    workspace_id: 'w1',
    deployment_id: DEP_ID,
    model_id: 'm1',
    status: 'succeeded',
    window_start: '2026-07-10T00:00:00Z',
    window_end: '2026-07-11T00:00:00Z',
    sample_count: 200,
    dataset_drift_score: 26.532358,
    severity: 'high',
    features: [
      { name: 'age', kind: 'numeric', psi: 12.433856, kl: 2.302481, severity: 'high' },
      { name: 'city', kind: 'categorical', psi: 26.532358, kl: 13.815472, severity: 'high' },
    ],
    created_at: '2026-07-11T00:00:00Z',
    ...overrides,
  }
}

const emptyRuns = { data: [], page: { number: 1, size: 10, total_pages: 0, total_items: 0 } }

function stubFetch(handler: (path: string, method: string) => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = input as Request
      const path = new URL(typeof input === 'string' ? input : req.url, 'http://localhost').pathname
      const method = (typeof input === 'string' ? init?.method : req.method) ?? 'GET'
      return handler(path, method)
    }),
  )
}

/**
 * The stat tiles are a <dl> of <dt>/<dd>, so a score is only meaningful in the
 * context of its label — the same number appears in three places on this page.
 */
async function findStatTile(label: string): Promise<HTMLElement> {
  const dt = await screen.findByText(label)
  const tile = dt.closest('div')
  if (!tile) throw new Error(`no tile wrapping ${label}`)
  return tile
}

function renderSection() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <DriftSection deploymentId={DEP_ID} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DriftSection', () => {
  it('shows the worst-feature score, labels it as the max, and sorts features worst-first', async () => {
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ data: run() })
      if (path === RUNS) return jsonResponse({ ...emptyRuns, data: [run()], page: { ...emptyRuns.page, total_items: 1 } })
      return jsonResponse({ data: [] })
    })
    renderSection()

    // Scope to the stat tile: 26.53 also appears in the feature table and the
    // history row, so a bare findByText proves nothing about the headline.
    const tile = await findStatTile('Worst-feature drift (PSI)')
    expect(within(tile).getByText('26.53')).toBeInTheDocument()
    // The headline is the MAX, not the mean — say so, or a reader concludes the
    // opposite of what the number means.
    expect(within(tile).getByText(/max across features, not the mean/i)).toBeInTheDocument()

    const table = screen.getAllByRole('table')[0]
    const rows = within(table).getAllByRole('row').slice(1) // drop the header
    expect(within(rows[0]).getByText('city')).toBeInTheDocument()
    expect(within(rows[1]).getByText('age')).toBeInTheDocument()
  })

  // The trap this whole section exists to avoid.
  it('never shows a score for a skipped run, even though the payload carries 0', async () => {
    const skipped = run({ status: 'skipped', dataset_drift_score: 0, sample_count: 5, features: [] })
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ data: skipped })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText('No drift score')).toBeInTheDocument()
    expect(screen.getByText(/not enough evidence/i)).toBeInTheDocument()
    expect(screen.getByText(/5 predictions/)).toBeInTheDocument()
    // No stat tile, no 0.0000 masquerading as "healthy".
    expect(screen.queryByText('0.0000')).not.toBeInTheDocument()
    expect(screen.queryByText(/max across features/i)).not.toBeInTheDocument()
  })

  it('reports model drift as "Not measured" when the capability has no target column', async () => {
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ data: run() }) // prediction_drift_score absent
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText('Not measured')).toBeInTheDocument()
    expect(screen.getByText(/no target column/i)).toBeInTheDocument()
  })

  it('renders a measured model-drift score of zero as a number, not as "Not measured"', async () => {
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ data: run({ prediction_drift_score: 0 }) })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText(/predictions vs training target/i)).toBeInTheDocument()
    expect(screen.queryByText('Not measured')).not.toBeInTheDocument()
  })

  // 404 means never evaluated — different from "evaluated, no drift".
  it('treats a 404 as never-evaluated, not as an error', async () => {
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ error: { code: 'NOT_FOUND' } }, 404)
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText(/never been evaluated/i)).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /evaluate drift now/i })).toBeInTheDocument()
  })

  // 503 is a disabled feature (no object storage), not a failure.
  it('treats a 503 as unconfigured and hides the trigger and history', async () => {
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ error: { code: 'MONITORING_UNAVAILABLE' } }, 503)
      if (path === RUNS) return jsonResponse({ error: {} }, 503)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText(/isn't configured for this environment/i)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /evaluate drift now/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('evaluates on demand and refreshes the latest run', async () => {
    let latest = run({ status: 'skipped', dataset_drift_score: 0, sample_count: 5, features: [] })
    let posted = 0
    stubFetch((path, method) => {
      if (path === RUNS && method === 'POST') {
        posted++
        latest = run() // the evaluation found drift
        return jsonResponse({ data: latest }, 201)
      }
      if (path === LATEST) return jsonResponse({ data: latest })
      if (path === RUNS) return jsonResponse(emptyRuns)
      return jsonResponse({ data: [] })
    })
    renderSection()

    expect(await screen.findByText('No drift score')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /evaluate drift now/i }))

    await waitFor(() => expect(posted).toBe(1))
    // The invalidated query re-reads /drift and now finds a scored run.
    const tile = await findStatTile('Worst-feature drift (PSI)')
    expect(within(tile).getByText('26.53')).toBeInTheDocument()
    expect(screen.queryByText('No drift score')).not.toBeInTheDocument()
  })

  it('shows a dash instead of a score for non-succeeded runs in the history', async () => {
    stubFetch((path) => {
      if (path === LATEST) return jsonResponse({ error: {} }, 404)
      if (path === RUNS)
        return jsonResponse({
          data: [run({ id: 'r-skip', status: 'skipped', dataset_drift_score: 0, sample_count: 3 })],
          page: { number: 1, size: 10, total_pages: 1, total_items: 1 },
        })
      return jsonResponse({ data: [] })
    })
    renderSection()

    const table = await screen.findByRole('table')
    const row = within(table).getAllByRole('row')[1]
    expect(within(row).getByText('skipped')).toBeInTheDocument()
    expect(within(row).getAllByText('—')).toHaveLength(2) // score + severity
    expect(within(row).queryByText('0.0000')).not.toBeInTheDocument()
  })
})
