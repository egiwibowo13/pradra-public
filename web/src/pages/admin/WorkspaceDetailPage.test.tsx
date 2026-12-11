import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { jsonResponse, resetAuth, seedAuth, selectOption } from '../../test/helpers'
import { WorkspaceDetailPage } from './WorkspaceDetailPage'

const orgID = '00000000-0000-0000-0000-0000000000a1'
const wsID = '00000000-0000-0000-0000-0000000000b1'
const userID = '00000000-0000-0000-0000-0000000000c1'
const roleID = '00000000-0000-0000-0000-0000000000d1'

const workspace: components['schemas']['Workspace'] = {
  id: wsID,
  organization_id: orgID,
  name: 'Data Team',
  slug: 'data-team',
  status: 'active',
  config: {},
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const member: components['schemas']['WorkspaceMember'] = {
  id: '00000000-0000-0000-0000-0000000000e1',
  workspace_id: wsID,
  user_id: userID,
  role_id: roleID,
  status: 'active',
  created_at: '2026-07-01T00:00:00Z',
  updated_at: '2026-07-01T00:00:00Z',
}

const roles: components['schemas']['Role'][] = [
  {
    id: roleID,
    name: 'workspace_member',
    scope: 'workspace',
    is_custom: false,
    description: 'Workspace member',
    created_at: '2026-07-01T00:00:00Z',
  },
  {
    id: '00000000-0000-0000-0000-0000000000d2',
    name: 'org_admin',
    scope: 'organization',
    is_custom: false,
    description: 'Organization admin',
    created_at: '2026-07-01T00:00:00Z',
  },
]

interface Recorded {
  method: string
  path: string
  body?: unknown
}

function stubApi(overrides?: { onMemberPost?: () => Response }): { calls: Recorded[] } {
  const calls: Recorded[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: Request | string) => {
      const req = input as Request
      const path = new URL(req.url, 'http://localhost').pathname
      const rec: Recorded = { method: req.method, path }
      if (req.method === 'POST') rec.body = await req.json().catch(() => undefined)
      calls.push(rec)

      if (path === `/api/v1/workspaces/${wsID}` && req.method === 'GET')
        return jsonResponse({ data: workspace })
      if (path === `/api/v1/workspaces/${wsID}/members` && req.method === 'GET')
        return jsonResponse({ data: [member] })
      if (path === `/api/v1/workspaces/${wsID}/members` && req.method === 'POST')
        return overrides?.onMemberPost?.() ?? jsonResponse({ data: member }, 201)
      if (path === `/api/v1/workspaces/${wsID}/members/${userID}` && req.method === 'DELETE')
        return new Response(null, { status: 204 })
      if (path === '/api/v1/roles') return jsonResponse({ data: roles })
      if (path === `/api/v1/users/${userID}/roles` && req.method === 'POST')
        return new Response(null, { status: 204 })
      return jsonResponse({ error: { code: 'NOT_FOUND', message: `no stub for ${path}` } }, 404)
    }),
  )
  return { calls }
}

function renderPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/administration/workspaces/${wsID}`]}>
        <Routes>
          <Route path="/administration/workspaces/:wsId" element={<WorkspaceDetailPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  resetAuth()
  vi.unstubAllGlobals()
})

describe('WorkspaceDetailPage', () => {
  it('renders the workspace with its members and resolved role name', async () => {
    seedAuth()
    stubApi()
    renderPage()

    expect(await screen.findByRole('heading', { name: 'Data Team' })).toBeInTheDocument()
    expect(await screen.findByText(userID)).toBeInTheDocument()
    expect(await screen.findByText('workspace_member')).toBeInTheDocument()
  })

  it('adds a member with a workspace role', async () => {
    seedAuth()
    const user = userEvent.setup()
    const { calls } = stubApi()
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Add member' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText(/User ID/), userID)
    await selectOption(user, within(dialog).getByLabelText(/Member role/), 'workspace_member')
    await user.click(within(dialog).getByRole('button', { name: 'Add member' }))

    await waitFor(() => {
      const post = calls.find(
        (c) => c.method === 'POST' && c.path === `/api/v1/workspaces/${wsID}/members`,
      )
      expect(post?.body).toEqual({ user_id: userID, role_id: roleID })
    })
  })

  it('removes a member after confirmation', async () => {
    seedAuth()
    const user = userEvent.setup()
    const { calls } = stubApi()
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Remove' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Remove' }))

    await waitFor(() => {
      expect(
        calls.some(
          (c) => c.method === 'DELETE' && c.path === `/api/v1/workspaces/${wsID}/members/${userID}`,
        ),
      ).toBe(true)
    })
  })

  it('assigns a scoped role via the RBAC endpoint', async () => {
    seedAuth()
    const user = userEvent.setup()
    const { calls } = stubApi()
    renderPage()

    await user.click(await screen.findByRole('button', { name: 'Assign role' }))
    const dialog = await screen.findByRole('dialog')
    await selectOption(user, within(dialog).getByLabelText(/Role/), /workspace_member \(workspace\)/)
    await user.click(within(dialog).getByRole('button', { name: 'Assign' }))

    await waitFor(() => {
      const post = calls.find(
        (c) => c.method === 'POST' && c.path === `/api/v1/users/${userID}/roles`,
      )
      expect(post?.body).toEqual({ role_id: roleID, scope_type: 'workspace', scope_id: wsID })
    })
  })
})
