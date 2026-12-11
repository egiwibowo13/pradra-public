import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useContextStore } from '../../stores/context'
import { jsonResponse, resetAuth, seedAuth } from '../../test/helpers'
import { WorkflowEditorPage } from './WorkflowEditorPage'

const WS_ID = '00000000-0000-0000-0000-0000000000w1'

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/workflows/new']}>
        <Routes>
          <Route path="/workflows/new" element={<WorkflowEditorPage />} />
          <Route path="/workflows/:workflowId" element={<p>detail</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  useContextStore.setState({ organizationId: 'org-1', workspaceId: WS_ID })
  seedAuth()
  // Empty solutions/connectors — the pickers just render no options.
  vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ data: [] })))
})

afterEach(() => {
  resetAuth()
  useContextStore.setState({ organizationId: null, workspaceId: null })
  vi.unstubAllGlobals()
})

describe('WorkflowEditorPage', () => {
  it('adds a step and blocks saving without a name (client-side meta check)', async () => {
    renderPage()

    expect(await screen.findByRole('heading', { name: 'New workflow' })).toBeInTheDocument()

    // Add a step so only the missing name is left to fail on.
    await userEvent.click(screen.getByRole('button', { name: /Add step/ }))
    expect(screen.getByPlaceholderText('step key')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Create workflow' }))
    expect(await screen.findByText('Name is required.')).toBeInTheDocument()
  })

  it('has no credential field on an external action step (trap #10)', async () => {
    renderPage()
    await screen.findByRole('heading', { name: 'New workflow' })

    await userEvent.click(screen.getByRole('button', { name: /Add step/ }))
    // Switching the step type to external action must never reveal a
    // password/token/secret input — only a connector picker.
    const typeTrigger = screen.getByRole('combobox', { name: 'Step type' })
    await userEvent.click(typeTrigger)
    await userEvent.click(await screen.findByRole('option', { name: 'External action' }))

    expect(screen.getByText('Connector')).toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/password/i)).not.toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/token/i)).not.toBeInTheDocument()
    expect(screen.queryByPlaceholderText(/secret/i)).not.toBeInTheDocument()
  })
})
