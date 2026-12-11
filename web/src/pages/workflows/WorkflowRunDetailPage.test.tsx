import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useToastStore } from '../../stores/toast'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { WorkflowRunDetailPage } from './WorkflowRunDetailPage'

type WorkflowRun = components['schemas']['WorkflowRun']

const RUN_ID = '00000000-0000-0000-0000-0000000000r1'
const STEP_ID = '00000000-0000-0000-0000-0000000000s1'

function run(over: Partial<WorkflowRun> = {}): WorkflowRun {
  return {
    id: RUN_ID,
    workflow_id: '00000000-0000-0000-0000-0000000000f1',
    workflow_version_id: 'v1',
    workspace_id: 'ws-1',
    trigger: 'api',
    status: 'awaiting_approval',
    input: {},
    snapshot: { definition: { start: 'score', steps: [] } },
    created_at: '2026-07-01T00:00:00Z',
    updated_at: '2026-07-01T00:00:00Z',
    steps: [
      {
        id: STEP_ID,
        run_id: RUN_ID,
        step_key: 'gate',
        step_type: 'approval',
        status: 'awaiting_approval',
        attempt: 1,
        idempotency_key: 'k1',
        expires_at: '2026-07-08T00:00:00Z',
        created_at: '2026-07-01T00:00:00Z',
        updated_at: '2026-07-01T00:00:00Z',
      },
    ],
    ...over,
  }
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/workflow-runs/${RUN_ID}`]}>
        <Routes>
          <Route path="/workflow-runs/:runId" element={<WorkflowRunDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  useToastStore.setState({ toasts: [] })
  vi.unstubAllGlobals()
})

describe('WorkflowRunDetailPage', () => {
  it('shows Approve/Reject on a parked step and approves it', async () => {
    seedAuth()
    const fetchMock = vi.fn(async (input: Request | string) => {
      const req = input as Request
      const url = typeof input === 'string' ? input : req.url
      if (url.includes('/approve')) {
        return jsonResponse({ data: { id: STEP_ID, status: 'succeeded' } })
      }
      return jsonResponse({ data: run() })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    const approve = await screen.findByRole('button', { name: 'Approve' })
    expect(screen.getByRole('button', { name: 'Reject' })).toBeInTheDocument()
    // The TTL is surfaced so the reviewer knows when it lapses (trap #5).
    expect(screen.getByText(/expires/i)).toBeInTheDocument()

    await userEvent.click(approve)

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        expect.objectContaining({ url: expect.stringContaining(`/workflow-step-runs/${STEP_ID}/approve`) }),
      ),
    )
    await waitFor(() =>
      expect(useToastStore.getState().toasts.some((t) => t.variant === 'success')).toBe(true),
    )
  })

  it('surfaces a 409 when the guard no longer holds (trap #4)', async () => {
    seedAuth()
    const fetchMock = vi.fn(async (input: Request | string) => {
      const url = typeof input === 'string' ? input : (input as Request).url
      if (url.includes('/approve')) {
        return jsonResponse(
          { error: { code: 'CONFLICT', message: 'guard no longer holds', request_id: 'req_1' } },
          409,
        )
      }
      return jsonResponse({ data: run() })
    })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()

    await userEvent.click(await screen.findByRole('button', { name: 'Approve' }))

    await waitFor(() => {
      const errs = useToastStore.getState().toasts.filter((t) => t.variant === 'error')
      expect(errs.some((t) => t.description === 'guard no longer holds')).toBe(true)
    })
  })
})
