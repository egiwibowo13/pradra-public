import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { DatasetDetailPage } from './DatasetDetailPage'

const dataset: components['schemas']['Dataset'] = {
  id: '00000000-0000-0000-0000-0000000000d1',
  workspace_id: '00000000-0000-0000-0000-000000000ws1',
  name: 'churn-2026',
  description: 'Customer churn training data',
  source: 'upload',
  status: 'validated',
  format: 'csv',
  size_bytes: 2048,
  row_count: 100,
  schema_snapshot: [
    { name: 'age', type: 'number' },
    { name: 'plan', type: 'string' },
  ],
  statistics: {
    row_count: 100,
    column_count: 2,
    duplicate_row_count: 3,
    duplicate_ratio: 0.03,
    columns: [
      {
        name: 'age',
        type: 'number',
        count: 100,
        missing_count: 5,
        missing_ratio: 0.05,
        distinct_count: 40,
        min: 18,
        max: 80,
        mean: 42.5,
        std: 12.1,
      },
      {
        name: 'plan',
        type: 'string',
        count: 100,
        missing_count: 0,
        missing_ratio: 0,
        distinct_count: 3,
        top_values: [
          { value: 'basic', count: 60 },
          { value: 'pro', count: 40 },
        ],
      },
    ],
  },
  validation: { passed: true, issues: [] },
  version: 1,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const version: components['schemas']['DatasetVersion'] = {
  id: '00000000-0000-0000-0000-0000000000v1',
  dataset_id: dataset.id,
  version_number: 1,
  storage_key: 'datasets/x/v1.csv',
  schema_snapshot: dataset.schema_snapshot,
  row_count: 100,
  size_bytes: 2048,
  created_at: '2026-07-02T00:00:00Z',
}

const featureSet: components['schemas']['FeatureSet'] = {
  id: '00000000-0000-0000-0000-0000000000f1',
  dataset_version_id: version.id,
  name: 'churn-features',
  features: [{ column: 'age', role: 'numerical' }],
  target_column: 'churned',
  problem_type: 'classification',
  status: 'draft',
  version: 1,
  created_at: '2026-07-03T00:00:00Z',
  updated_at: '2026-07-03T00:00:00Z',
}

const pageMeta = { number: 1, size: 20, total_pages: 1, total_items: 1 }

function stubFetch(overrides?: { dataset?: components['schemas']['Dataset'] }) {
  const posted: Array<{ url: string; body: unknown }> = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const url = new URL(req.url, 'http://localhost')
      if (req.method === 'POST') {
        const body = req.body ? ((await req.json()) as unknown) : null
        posted.push({ url: url.pathname, body })
        if (url.pathname.endsWith('/feature-sets')) {
          return jsonResponse({ data: featureSet }, 201)
        }
        if (url.pathname.endsWith('/versions')) {
          return jsonResponse({ data: version }, 201)
        }
        return jsonResponse({ data: overrides?.dataset ?? dataset })
      }
      if (url.pathname.endsWith('/versions')) {
        return jsonResponse({ data: [version], page: pageMeta })
      }
      if (url.pathname.endsWith('/feature-sets')) {
        return jsonResponse({ data: [featureSet], page: pageMeta })
      }
      return jsonResponse({ data: overrides?.dataset ?? dataset })
    }),
  )
  return posted
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/datasets/${dataset.id}`]}>
        <DatasetDetailPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('DatasetDetailPage', () => {
  it('renders overview, statistics, validation, versions, and feature sets', async () => {
    seedAuth()
    stubFetch()
    renderPage()

    expect(await screen.findByText('churn-2026')).toBeInTheDocument()
    // overview tiles from statistics
    expect(screen.getByText('Duplicate rows')).toBeInTheDocument()
    expect(screen.getByText('3 (3.0%)')).toBeInTheDocument()
    // column stats table
    expect(screen.getByText('Missing values by column')).toBeInTheDocument()
    expect(await screen.findByText('age')).toBeInTheDocument()
    // validation passed banner
    expect(screen.getByText('All quality checks passed.')).toBeInTheDocument()
    // versions table (v1 also appears in the feature sets table)
    expect((await screen.findAllByText('v1')).length).toBeGreaterThan(0)
    // feature sets table
    expect(await screen.findByText('churn-features')).toBeInTheDocument()
  })

  it('shows validation issues when the report failed', async () => {
    seedAuth()
    stubFetch({
      dataset: {
        ...dataset,
        status: 'failed',
        validation: {
          passed: false,
          issues: [{ check: 'duplicate_columns', column: 'plan', message: 'column appears twice' }],
        },
      },
    })
    renderPage()

    expect(await screen.findByText('Validation found 1 issue(s).')).toBeInTheDocument()
    expect(screen.getByText('column appears twice')).toBeInTheDocument()
    // failed datasets can be re-validated
    expect(screen.getByRole('button', { name: 'Run validation' })).toBeInTheDocument()
  })

  it('creates a feature set against a frozen version', async () => {
    seedAuth()
    const user = userEvent.setup()
    const posted = stubFetch()
    renderPage()

    await screen.findByText('churn-2026')
    await user.click(await screen.findByRole('button', { name: 'Create feature set' }))
    await user.type(screen.getByLabelText(/Name/), 'my-features')
    await selectOption(user, screen.getByLabelText(/Dataset version/), /v1 — 100 rows/)
    await user.click(screen.getByRole('button', { name: 'Create' }))

    await waitFor(() => {
      expect(posted.some((p) => p.url.endsWith('/feature-sets'))).toBe(true)
    })
    const req = posted.find((p) => p.url.endsWith('/feature-sets'))?.body as {
      name: string
      dataset_version_id: string
    }
    expect(req.name).toBe('my-features')
    expect(req.dataset_version_id).toBe(version.id)
  })
})
