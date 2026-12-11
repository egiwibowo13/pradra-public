import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { FeatureSetDetailPage } from './FeatureSetDetailPage'

const datasetId = '00000000-0000-0000-0000-0000000000d1'

const version: components['schemas']['DatasetVersion'] = {
  id: '00000000-0000-0000-0000-0000000000v1',
  dataset_id: datasetId,
  version_number: 1,
  storage_key: 'datasets/x/v1.csv',
  schema_snapshot: [
    { name: 'age', type: 'number' },
    { name: 'plan', type: 'string' },
    { name: 'churned', type: 'string' },
  ],
  row_count: 100,
  size_bytes: 2048,
  created_at: '2026-07-02T00:00:00Z',
}

const featureSet: components['schemas']['FeatureSet'] = {
  id: '00000000-0000-0000-0000-0000000000f1',
  dataset_version_id: version.id,
  name: 'churn-features',
  features: [
    { column: 'age', role: 'numerical', encoding: 'none', scaling: 'standard' },
    { column: 'plan', role: 'categorical', encoding: 'one_hot', scaling: 'none' },
  ],
  target_column: 'churned',
  problem_type: 'classification',
  status: 'draft',
  version: 1,
  created_at: '2026-07-03T00:00:00Z',
  updated_at: '2026-07-03T00:00:00Z',
}

const previewPayload: components['schemas']['FeatureSetPreview'] = {
  feature_set_id: featureSet.id,
  columns: ['age', 'plan_basic', 'plan_pro'],
  rows: [
    { features: { age: 0.5, plan_basic: 1, plan_pro: 0 }, target: 'no' },
    { features: { age: -1.2, plan_basic: 0, plan_pro: 1 }, target: 'yes' },
  ],
}

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 0 }

function stubFetch() {
  const requests: Array<{ method: string; url: string; body: unknown }> = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const url = new URL(req.url, 'http://localhost')
      const path = url.pathname
      const body =
        req.method === 'PATCH' || req.method === 'PUT' ? ((await req.json()) as unknown) : null
      requests.push({ method: req.method, url: path, body })

      if (req.method === 'POST' && path.endsWith('/preview')) {
        return jsonResponse({ data: previewPayload })
      }
      if (req.method === 'PATCH') {
        return jsonResponse({ data: { ...featureSet, version: 2 } })
      }
      if (path.includes('/feature-sets/') && path.endsWith('/versions')) {
        return jsonResponse({ data: [], page: pageMeta })
      }
      if (path.includes('/versions/')) {
        return jsonResponse({ data: version })
      }
      return jsonResponse({ data: featureSet })
    }),
  )
  return requests
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/datasets/${datasetId}/feature-sets/${featureSet.id}`]}>
        <FeatureSetDetailPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('FeatureSetDetailPage', () => {
  it('renders the editor seeded from the feature set and source schema', async () => {
    seedAuth()
    stubFetch()
    renderPage()

    expect(await screen.findByText('churn-features')).toBeInTheDocument()
    // feature rows from the dataset version schema
    expect(await screen.findByLabelText('Include age')).toBeChecked()
    expect(screen.getByLabelText('Include plan')).toBeChecked()
    // target row is excluded and disabled
    expect(screen.getByLabelText('Include churned')).toBeDisabled()
    expect(screen.getByText('target')).toBeInTheDocument()
    // existing transforms preselected (shadcn Select shows the value as text)
    expect(screen.getByLabelText('Scaling for age')).toHaveTextContent('standard')
    expect(screen.getByLabelText('Encoding for plan')).toHaveTextContent('one_hot')
  })

  it('saves the definition without the target column (leakage check)', async () => {
    seedAuth()
    const user = userEvent.setup()
    const requests = stubFetch()
    renderPage()

    await screen.findByLabelText('Include age')
    await user.click(screen.getByRole('button', { name: 'Save definition' }))

    await waitFor(() => {
      expect(requests.some((r) => r.method === 'PATCH')).toBe(true)
    })
    const patch = requests.find((r) => r.method === 'PATCH')?.body as {
      features: Array<{ column: string }>
      target_column: string
    }
    expect(patch.target_column).toBe('churned')
    expect(patch.features.map((f) => f.column)).toEqual(['age', 'plan'])
  })

  it('shows transformed sample rows after preview', async () => {
    seedAuth()
    const user = userEvent.setup()
    stubFetch()
    renderPage()

    await screen.findByLabelText('Include age')
    await user.click(screen.getByRole('button', { name: 'Preview transform' }))

    expect(await screen.findByText('Transform preview')).toBeInTheDocument()
    expect(screen.getByText('plan_basic')).toBeInTheDocument()
    expect(screen.getByText('churned (target)')).toBeInTheDocument()
    expect(screen.getByText('-1.2')).toBeInTheDocument()
  })
})
