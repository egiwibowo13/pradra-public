import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { BudgetsPage } from './BudgetsPage'

const ORG_ID = '00000000-0000-0000-0000-00000000o1'
const WS_ID = '00000000-0000-0000-0000-0000000000w1'
const CAP_ID = '00000000-0000-0000-0000-0000000000c1'

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/budgets']}>
        <BudgetsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  useContextStore.setState({ organizationId: null, workspaceId: null })
  vi.unstubAllGlobals()
})

describe('BudgetsPage', () => {
  it('prompts to select an org when none is active', () => {
    renderPage()
    expect(screen.getByText(/Select an organization/)).toBeInTheDocument()
  })

  it('renders the org budget and capability budgets with spend', async () => {
    seedAuth()
    useContextStore.setState({ organizationId: ORG_ID, workspaceId: WS_ID })
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const path = new URL((input as Request).url, 'http://localhost').pathname
        if (path === `/api/v1/organizations/${ORG_ID}/generative-budgets`) {
          return jsonResponse({
            data: [
              {
                id: 'b-org',
                scope: 'org',
                org_id: ORG_ID,
                period: 'monthly',
                limit_usd: 100,
                enabled: true,
                created_at: '2026-07-01T00:00:00Z',
                updated_at: '2026-07-01T00:00:00Z',
              },
              {
                id: 'b-cap',
                scope: 'capability',
                capability_id: CAP_ID,
                period: 'monthly',
                limit_usd: 10,
                enabled: true,
                created_at: '2026-07-01T00:00:00Z',
                updated_at: '2026-07-01T00:00:00Z',
              },
            ],
          })
        }
        if (path === `/api/v1/workspaces/${WS_ID}/generative-capabilities`) {
          return jsonResponse({ data: [{ id: CAP_ID, name: 'Summarizer' }] })
        }
        if (path === `/api/v1/organizations/${ORG_ID}/generative-budgets/spend/${CAP_ID}`) {
          return jsonResponse({
            data: {
              capability: { scope: 'capability', scope_id: CAP_ID, period_start: '2026-07-01T00:00:00Z', tokens: 500, cost_usd: 5 },
              org: { scope: 'org', scope_id: ORG_ID, period_start: '2026-07-01T00:00:00Z', tokens: 500, cost_usd: 5 },
            },
          })
        }
        return jsonResponse({ data: [] })
      }),
    )

    renderPage()

    expect(await screen.findByText('Summarizer')).toBeInTheDocument()
    expect(screen.getByText('$100.0000')).toBeInTheDocument() // org limit
    expect(await screen.findByText('$5.0000')).toBeInTheDocument() // org spend this period
  })
})
