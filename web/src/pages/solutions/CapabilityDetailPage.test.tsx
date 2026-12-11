import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { CapabilityDetailPage } from './CapabilityDetailPage'

const capability: components['schemas']['Capability'] = {
  id: '00000000-0000-0000-0000-00000000c001',
  solution_id: '00000000-0000-0000-0000-00000000s001',
  name: 'Predictive Maintenance',
  type: 'classification',
  input_schema: { inputs: [{ name: 'age', type: 'number', required: true }] },
  output_schema: { outputs: [{ name: 'failure_probability', type: 'number' }] },
  acceptance_criteria: { rules: [{ metric: 'accuracy', operator: '>=', threshold: 0.8 }] },
  status: 'draft',
  version: 1,
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter
        initialEntries={[`/solutions/${capability.solution_id}/capabilities/${capability.id}`]}
      >
        <CapabilityDetailPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

// The page now embeds RetrainingSection, which fetches a policy and a run list.
// A catch-all stub that answers every GET with the capability would hand the
// runs table an object where it expects a page envelope.
function retrainingResponse(path: string): Response | null {
  if (path.endsWith('/retraining-policy')) return jsonResponse({ error: { code: 'NOT_FOUND' } }, 404)
  if (path.endsWith('/retraining-runs'))
    return jsonResponse({ data: [], page: { number: 1, size: 10, total_pages: 0, total_items: 0 } })
  return null
}

describe('CapabilityDetailPage', () => {
  it('renders the capability with a stepper and content tabs', async () => {
    seedAuth()
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const retraining = retrainingResponse(new URL(req.url, 'http://localhost').pathname)
        if (retraining) return retraining
        return jsonResponse({ data: capability })
      }),
    )
    renderPage()

    expect(await screen.findByRole('heading', { name: 'Predictive Maintenance' })).toBeInTheDocument()
    expect(screen.getByText('draft')).toBeInTheDocument()
    // The stage is derived, not a button — guidance points at the real work,
    // and Retire is the one deliberate action.
    expect(screen.getByText(/Next:/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retire' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Advance to/ })).not.toBeInTheDocument()

    // The input contract lives under the Contract tab.
    await user.click(screen.getByRole('tab', { name: 'Contract' }))
    expect(await screen.findByText(/age/)).toBeInTheDocument()

    // The acceptance rule lives under the Acceptance tab, rendered read-only.
    await user.click(screen.getByRole('tab', { name: 'Acceptance' }))
    expect(await screen.findByText(/accuracy\s*>=\s*0\.8/)).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Metric' })).not.toBeInTheDocument()
  })

  it('retires the capability via the transition endpoint', async () => {
    seedAuth()
    const user = userEvent.setup()
    const posted: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const path = new URL(req.url, 'http://localhost').pathname
        const retraining = retrainingResponse(path)
        if (retraining) return retraining
        if (req.method === 'POST' && path.endsWith('/transition')) {
          posted.push(await req.json())
          return jsonResponse({ data: { ...capability, status: 'retired' } })
        }
        return jsonResponse({ data: capability })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Retire' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Retire' }))
    await waitFor(() => expect(posted).toHaveLength(1))
    expect(posted[0]).toEqual({ status: 'retired' })
  })

  it('saves valid contracts', async () => {
    seedAuth()
    const user = userEvent.setup()
    const patched: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const retraining = retrainingResponse(new URL(req.url, 'http://localhost').pathname)
        if (retraining) return retraining
        if (req.method === 'PATCH') {
          patched.push(await req.json())
          return jsonResponse({ data: capability })
        }
        return jsonResponse({ data: capability })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('tab', { name: 'Contract' }))
    await user.click(await screen.findByRole('button', { name: 'Edit contracts' }))
    await user.click(await screen.findByRole('button', { name: 'Save contracts' }))
    await waitFor(() => expect(patched).toHaveLength(1))
    expect(patched[0]).toEqual(
      expect.objectContaining({
        input_schema: { inputs: [{ name: 'age', type: 'number', required: true }] },
        output_schema: { outputs: [{ name: 'failure_probability', type: 'number' }] },
      }),
    )
  })

  it('blocks contract save on invalid JSON', async () => {
    seedAuth()
    const user = userEvent.setup()
    let patched = false
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const retraining = retrainingResponse(new URL(req.url, 'http://localhost').pathname)
        if (retraining) return retraining
        if (req.method === 'PATCH') {
          patched = true
          return jsonResponse({ data: capability })
        }
        return jsonResponse({ data: { ...capability, input_schema: {} } })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('tab', { name: 'Contract' }))
    await user.click(await screen.findByRole('button', { name: 'Edit contracts' }))
    const inputEditor = await screen.findByLabelText(/input_schema/i)
    fireEvent.change(inputEditor, { target: { value: '{ not valid json' } })
    await user.click(screen.getByRole('button', { name: 'Save contracts' }))

    expect(screen.getByRole('alert')).toBeInTheDocument()
    expect(patched).toBe(false)
  })

  it('saves acceptance criteria', async () => {
    seedAuth()
    const user = userEvent.setup()
    const patched: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: Request | string) => {
        const req = input as Request
        const retraining = retrainingResponse(new URL(req.url, 'http://localhost').pathname)
        if (retraining) return retraining
        if (req.method === 'PATCH') {
          patched.push(await req.json())
          return jsonResponse({ data: capability })
        }
        return jsonResponse({ data: capability })
      }),
    )
    renderPage()

    await user.click(await screen.findByRole('tab', { name: 'Acceptance' }))
    await user.click(await screen.findByRole('button', { name: 'Edit acceptance criteria' }))
    await user.click(await screen.findByRole('button', { name: 'Save criteria' }))
    await waitFor(() => expect(patched).toHaveLength(1))
    expect(patched[0]).toEqual(
      expect.objectContaining({
        acceptance_criteria: { rules: [{ metric: 'accuracy', operator: '>=', threshold: 0.8 }] },
      }),
    )
  })
})
