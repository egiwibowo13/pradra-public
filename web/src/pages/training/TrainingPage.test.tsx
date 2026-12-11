import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { ExperimentComparePage } from './ExperimentComparePage'
import { ExperimentDetailPage } from './ExperimentDetailPage'
import { TrainingPage } from './TrainingPage'

const workspaceId = '00000000-0000-0000-0000-000000000ws1'

const job: components['schemas']['TrainingJob'] = {
  id: '00000000-0000-0000-0000-0000000000j1',
  workspace_id: workspaceId,
  feature_set_version_id: '00000000-0000-0000-0000-0000000000v1',
  algorithm: 'logistic_regression',
  hyperparams: { C: 1.0 },
  status: 'succeeded',
  result: {},
  attempt: 1,
  max_attempts: 1,
  created_at: '2026-07-08T00:00:00Z',
  updated_at: '2026-07-08T00:05:00Z',
  started_at: '2026-07-08T00:00:10Z',
  finished_at: '2026-07-08T00:04:40Z',
}

const experiment: components['schemas']['Experiment'] = {
  id: '00000000-0000-0000-0000-0000000000e1',
  workspace_id: workspaceId,
  job_id: job.id,
  feature_set_version_id: job.feature_set_version_id,
  algorithm: 'logistic_regression',
  params: { C: 1.0, max_iter: 1000 },
  metrics: { accuracy: 0.9231, f1: 0.9105 },
  status: 'succeeded',
  logs_ref: 'runs/e1/logs.txt',
  artifact_ref: 'runs/e1/model.joblib',
  created_at: '2026-07-08T00:00:10Z',
  updated_at: '2026-07-08T00:04:40Z',
  ended_at: '2026-07-08T00:04:40Z',
}

const experimentB: components['schemas']['Experiment'] = {
  ...experiment,
  id: '00000000-0000-0000-0000-0000000000e2',
  params: { C: 0.5, max_iter: 1000 },
  metrics: { accuracy: 0.9017, f1: 0.8899 },
}

const dataset = {
  id: '00000000-0000-0000-0000-0000000000d1',
  workspace_id: workspaceId,
  name: 'churn-2026',
  source: 'upload',
  status: 'validated',
  format: 'csv',
  size_bytes: 2048,
  row_count: 100,
  schema_snapshot: [],
  statistics: {},
  validation: {},
  version: 1,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const featureSet = {
  id: '00000000-0000-0000-0000-0000000000f1',
  dataset_version_id: '00000000-0000-0000-0000-0000000000v1',
  name: 'churn-features',
  features: [],
  target_column: 'churned',
  problem_type: 'classification',
  status: 'active',
  version: 1,
  created_at: '2026-07-03T00:00:00Z',
  updated_at: '2026-07-03T00:00:00Z',
}

const fsVersion = {
  id: '00000000-0000-0000-0000-0000000000v9',
  feature_set_id: featureSet.id,
  version_number: 1,
  dataset_version_id: featureSet.dataset_version_id,
  storage_key: 'fs/v1/f.csv',
  row_count: 100,
  size_bytes: 1024,
  config_snapshot: {},
  created_at: '2026-07-04T00:00:00Z',
}

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function stubFetch() {
  const posted: Array<{ url: string; body: unknown }> = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const url = new URL(req.url, 'http://localhost')
      const path = url.pathname
      if (req.method === 'POST') {
        const body = req.body ? ((await req.json()) as unknown) : null
        posted.push({ url: path, body })
        return jsonResponse({ data: job }, 201)
      }
      if (path === '/api/v1/jobs') return jsonResponse({ data: [job], page: pageMeta })
      if (path === '/api/v1/experiments') {
        return jsonResponse({ data: [experiment, experimentB], page: pageMeta })
      }
      if (path === '/api/v1/experiments/compare') {
        return jsonResponse({
          data: {
            a: experiment,
            b: experimentB,
            param_diff: [{ field: 'C', a: 1.0, b: 0.5 }],
            metric_diff: [{ field: 'accuracy', a: 0.9231, b: 0.9017 }],
          },
        })
      }
      if (path === `/api/v1/experiments/${experiment.id}`) {
        return jsonResponse({ data: experiment })
      }
      if (path === '/api/v1/datasets') return jsonResponse({ data: [dataset], page: pageMeta })
      if (path.endsWith('/feature-sets')) {
        return jsonResponse({ data: [featureSet], page: pageMeta })
      }
      if (path.endsWith('/versions')) {
        return jsonResponse({ data: [fsVersion], page: pageMeta })
      }
      return jsonResponse({ error: { message: `unexpected path ${path}` } }, 404)
    }),
  )
  return posted
}

function renderAt(initialEntry: string) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[initialEntry]}>
        <Routes>
          <Route path="/training" element={<TrainingPage />} />
          <Route path="/training/experiments/:experimentId" element={<ExperimentDetailPage />} />
          <Route path="/training/compare" element={<ExperimentComparePage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function seedContext() {
  useContextStore.setState({
    organizationId: 'org1',
    organizationName: 'Org',
    workspaceId,
    workspaceName: 'WS',
  })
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

describe('TrainingPage', () => {
  it('renders jobs and experiments', async () => {
    seedAuth()
    seedContext()
    stubFetch()
    renderAt('/training')

    expect(await screen.findAllByText('logistic_regression')).not.toHaveLength(0)
    expect(screen.getAllByText('succeeded').length).toBeGreaterThan(0)
    expect(await screen.findByText('accuracy: 0.9231')).toBeInTheDocument()
  })

  it('submits a training job through the cascading selects', async () => {
    seedAuth()
    seedContext()
    const user = userEvent.setup()
    const posted = stubFetch()
    renderAt('/training')

    await user.click(await screen.findByRole('button', { name: 'Submit training job' }))
    await selectOption(user, await screen.findByLabelText('Dataset'), 'churn-2026')
    await selectOption(user, await screen.findByLabelText('Feature set'), 'churn-features')
    await selectOption(user, await screen.findByLabelText('Feature set version'), /v1 — 100 rows/)
    await user.click(screen.getByRole('button', { name: 'Submit job' }))

    await waitFor(() => {
      expect(posted.some((p) => p.url === '/api/v1/jobs')).toBe(true)
    })
    const body = posted.find((p) => p.url === '/api/v1/jobs')?.body as {
      workspace_id: string
      feature_set_version_id: string
      algorithm: string
      hyperparams: Record<string, unknown>
    }
    expect(body.workspace_id).toBe(workspaceId)
    expect(body.feature_set_version_id).toBe(fsVersion.id)
    expect(body.algorithm).toBe('logistic_regression')
    expect(body.hyperparams).toEqual({ C: 1.0, max_iter: 1000 })
  })
})

describe('ExperimentDetailPage', () => {
  it('shows params, metrics, and artifact refs', async () => {
    seedAuth()
    seedContext()
    stubFetch()
    renderAt(`/training/experiments/${experiment.id}`)

    expect(await screen.findByText('logistic_regression')).toBeInTheDocument()
    expect(screen.getByText('max_iter')).toBeInTheDocument()
    expect(screen.getByText('accuracy')).toBeInTheDocument()
    expect(screen.getByText('runs/e1/model.joblib')).toBeInTheDocument()
  })
})

describe('ExperimentComparePage', () => {
  it('shows param and metric differences for two runs', async () => {
    seedAuth()
    seedContext()
    stubFetch()
    renderAt(`/training/compare?a=${experiment.id}&b=${experimentB.id}`)

    expect(await screen.findByText('Param differences')).toBeInTheDocument()
    expect(screen.getByText('C')).toBeInTheDocument()
    expect(screen.getByText('0.5')).toBeInTheDocument()
    expect(screen.getByText('accuracy')).toBeInTheDocument()
    expect(screen.getByText('0.9017')).toBeInTheDocument()
  })
})
