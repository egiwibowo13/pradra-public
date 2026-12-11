import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { ModelDetailPage } from './ModelDetailPage'

const MODEL_ID = '00000000-0000-0000-0000-0000000000a1'
const EVAL_ID = '00000000-0000-0000-0000-0000000000b1'

const model: components['schemas']['Model'] = {
  id: MODEL_ID,
  workspace_id: 'ws1',
  name: 'churn-classifier',
  version: 3,
  stage: 'candidate',
  experiment_id: '00000000-0000-0000-0000-0000000000e1',
  feature_set_version_id: '00000000-0000-0000-0000-0000000000f1',
  algorithm: 'logistic_regression',
  artifact_ref: 's3://artifacts/churn/3',
  created_at: '2026-07-05T00:00:00Z',
  updated_at: '2026-07-05T00:00:00Z',
}

const evaluation = {
  id: EVAL_ID,
  workspace_id: 'ws1',
  model_id: MODEL_ID,
  status: 'succeeded',
  split: { train_ratio: 0.7, validation_ratio: 0.1, test_ratio: 0.2, seed: 42 },
  report: {},
  created_at: '2026-07-06T00:00:00Z',
  updated_at: '2026-07-06T00:00:00Z',
}

const report = {
  problem_type: 'classification',
  target_column: 'churn',
  test_row_count: 100,
  metrics: { accuracy: 0.93, precision: 0.92, recall: 0.88, f1: 0.9, roc_auc: 0.95 },
  confusion_matrix: [
    [40, 5],
    [3, 52],
  ],
  labels: ['no', 'yes'],
}

const promotion = {
  id: 'p1',
  model_id: MODEL_ID,
  workspace_id: 'ws1',
  action: 'publish',
  from_stage: 'candidate',
  to_stage: 'staging',
  detail: {},
  created_at: '2026-07-06T01:00:00Z',
}

function seedWorkspace() {
  useContextStore.setState({
    organizationId: 'o1',
    organizationName: 'Org',
    workspaceId: 'ws1',
    workspaceName: 'WS',
  })
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/models/${MODEL_ID}`]}>
        <Routes>
          <Route path="/models/:modelId" element={<ModelDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

// Default GET routing shared by the tests; POST handlers are layered per test.
function getHandler(path: string): Response {
  if (path === `/api/v1/models/${MODEL_ID}`) return jsonResponse({ data: model })
  if (path === `/api/v1/models/${MODEL_ID}/promotions`) return jsonResponse({ data: [promotion] })
  if (path === '/api/v1/evaluations') return jsonResponse({ data: [evaluation], page: {} })
  if (path === `/api/v1/evaluations/${EVAL_ID}/report`) return jsonResponse({ data: report })
  return jsonResponse({ data: [] })
}

afterEach(() => {
  resetAuth()
  useContextStore.setState({
    organizationId: null,
    organizationName: null,
    workspaceId: null,
    workspaceName: null,
  })
  vi.unstubAllGlobals()
})

describe('ModelDetailPage', () => {
  it('renders the model, its evaluations and promotion history', async () => {
    seedAuth()
    seedWorkspace()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) =>
        getHandler(new URL((input as Request).url, 'http://localhost').pathname),
      ),
    )
    renderPage()

    expect(await screen.findByRole('heading', { name: /churn-classifier/ })).toBeInTheDocument()
    // Evaluation row + promotion row both render.
    expect(await screen.findByText(EVAL_ID.slice(0, 8))).toBeInTheDocument()
    expect(screen.getByText('publish')).toBeInTheDocument()
  })

  it('opens an evaluation report with metrics and a confusion matrix', async () => {
    seedAuth()
    seedWorkspace()
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) =>
        getHandler(new URL((input as Request).url, 'http://localhost').pathname),
      ),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'View report' }))

    expect(await screen.findByText('Confusion matrix')).toBeInTheDocument()
    // Metric tile value rendered.
    expect(screen.getByText('0.93')).toBeInTheDocument()
    // Diagonal confusion cell.
    expect(screen.getByText('52')).toBeInTheDocument()
  })

  it('publishes the model via the registry action', async () => {
    seedAuth()
    seedWorkspace()
    const user = userEvent.setup()
    let published = false
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      if (req.method === 'POST' && path === `/api/v1/models/${MODEL_ID}/publish`) {
        published = true
        return jsonResponse({ data: { model: { ...model, stage: 'staging' } } })
      }
      return getHandler(path)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Publish' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Publish' }))

    await waitFor(() => expect(published).toBe(true))
  })
})
