import { api, authFetch, errorMessage } from '../../api/client'
import type { components } from '../../api/schema'
import { readSSE, type SSEHandle } from './sse'

export type Session = components['schemas']['Session']
export type SessionCreate = components['schemas']['SessionCreate']
export type SessionUpdate = components['schemas']['SessionUpdate']
export type SessionStatus = components['schemas']['SessionStatus']
export type SessionMessage = components['schemas']['SessionMessage']
export type Capability = components['schemas']['Capability']

// A capability a conversation can be held with. `embedding` is excluded here
// for the same reason `session.Create` refuses it server-side: it returns a
// vector, not a turn.
export type ChatKind = 'generative' | 'agent'

export function chatKind(c: Capability): ChatKind | null {
  if (c.type === 'agent') return 'agent'
  if (c.type === 'text_generation' || c.type === 'summarization' || c.type === 'extraction') {
    return 'generative'
  }
  return null
}

// ── sessions ─────────────────────────────────────────────────────────────────

export async function listSessions(workspaceId: string): Promise<Session[]> {
  const { data, error } = await api.GET('/api/v1/sessions', {
    params: { query: { workspace_id: workspaceId, page_size: 100 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load sessions'))
  return data.data ?? []
}

// createSession deliberately sends no `principal`. The D6 blob identifies an
// end user of the CALLING PRODUCT, supplied by that product's own server; an
// operator's browser is not that, and inventing one here would put a fake
// identity on every tool dispatch the conversation makes.
export async function createSession(capabilityId: string, title?: string): Promise<Session> {
  const { data, error } = await api.POST('/api/v1/sessions', {
    body: { capability_id: capabilityId, ...(title ? { title } : {}) },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to open session'))
  return data.data
}

export async function updateSession(id: string, body: SessionUpdate): Promise<Session> {
  const { data, error } = await api.PATCH('/api/v1/sessions/{id}', {
    params: { path: { id } },
    body,
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to update session'))
  return data.data
}

export async function deleteSession(id: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/sessions/{id}', { params: { path: { id } } })
  if (error) throw new Error(errorMessage(error, 'Failed to delete session'))
}

export async function listMessages(sessionId: string): Promise<SessionMessage[]> {
  const { data, error } = await api.GET('/api/v1/sessions/{id}/messages', {
    params: { path: { id: sessionId }, query: { page_size: 200 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load transcript'))
  return data.data ?? []
}

// ── capabilities you can talk to ─────────────────────────────────────────────

// listChattableCapabilities merges the flat generative list with the agent
// capabilities found through the workspace's solutions. There is no
// workspace-wide agent list endpoint, and this plan adds none — an agent is
// reached through its solution today, so that is the path taken here.
export async function listChattableCapabilities(workspaceId: string): Promise<Capability[]> {
  const [generative, agents] = await Promise.all([
    listGenerative(workspaceId),
    listAgents(workspaceId),
  ])
  return [...generative, ...agents].filter((c) => chatKind(c) !== null)
}

async function listGenerative(workspaceId: string): Promise<Capability[]> {
  const { data, error } = await api.GET('/api/v1/workspaces/{workspace_id}/generative-capabilities', {
    params: { path: { workspace_id: workspaceId }, query: { page_size: 100 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load capabilities'))
  return data.data ?? []
}

async function listAgents(workspaceId: string): Promise<Capability[]> {
  const { data, error } = await api.GET('/api/v1/ai-solutions', {
    params: { query: { workspace_id: workspaceId, page_size: 100 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load solutions'))
  const solutions = data.data ?? []
  const perSolution = await Promise.all(
    solutions.map(async (s) => {
      const res = await api.GET('/api/v1/ai-solutions/{solution_id}/capabilities', {
        params: { path: { solution_id: s.id }, query: { page_size: 100 } },
      })
      return (res.data?.data ?? []).filter((c) => c.type === 'agent')
    }),
  )
  return perSolution.flat()
}

// Field names a single-text chat box maps onto, in preference order, when a
// capability declares more than one input field.
const PREFERRED_FIELDS = ['input', 'message', 'text', 'question', 'prompt', 'goal', 'query']

interface ContractField {
  name?: unknown
  required?: unknown
}

export function contractFields(c: Capability | undefined): { name: string; required: boolean }[] {
  const raw = (c?.input_schema as { inputs?: ContractField[] } | undefined)?.inputs
  if (!Array.isArray(raw)) return []
  return raw
    .map((f) => ({ name: String(f?.name ?? ''), required: f?.required !== false }))
    .filter((f) => f.name !== '')
}

// primaryInputField decides which contract field the chat box fills. The rule
// is stated in the UI rather than guessed silently: a chat box is one string,
// and a capability whose contract wants three is not something a composer can
// invent values for.
export function primaryInputField(c: Capability | undefined): string {
  const fields = contractFields(c)
  if (fields.length === 0) return 'input'
  if (fields.length === 1) return fields[0].name
  const preferred = fields.find((f) => PREFERRED_FIELDS.includes(f.name.toLowerCase()))
  return (preferred ?? fields[0]).name
}

// unfilledRequiredFields are the required contract fields the chat box cannot
// fill. Shown as a warning rather than hidden — otherwise the server's 422 is
// the first anyone hears of it.
export function unfilledRequiredFields(c: Capability | undefined): string[] {
  const primary = primaryInputField(c)
  return contractFields(c)
    .filter((f) => f.required && f.name !== primary)
    .map((f) => f.name)
}

// ── streaming a turn ─────────────────────────────────────────────────────────

export interface SendTurnInput {
  capabilityId: string
  kind: ChatKind
  sessionId: string
  text: string
  field: string
  signal?: AbortSignal
}

// sendTurn posts to the STREAMING endpoint, never to
// `POST /sessions/{id}/messages`.
//
// The transcript is written by the serving path itself, so a turn is recorded
// exactly once whichever URL the caller used (P-204) — which means the
// non-streaming twin buys nothing here and would throw away everything P-205
// built.
//
// Returns a handle rather than a bare iterator so the Stop button has
// something that actually interrupts a pending read (see SSEHandle.hangUp).
export async function sendTurn(input: SendTurnInput): Promise<SSEHandle> {
  const { capabilityId, kind, sessionId, text, field, signal } = input
  const url =
    kind === 'agent'
      ? `/api/v1/agents/${capabilityId}/runs/stream`
      : `/api/v1/predict/${capabilityId}/stream`
  const body =
    kind === 'agent'
      ? { goal: { [field]: text }, session_id: sessionId }
      : { inputs: { [field]: text }, session_id: sessionId }

  const request = new Request(new URL(url, window.location.origin), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
    body: JSON.stringify(body),
    signal,
  })
  const response = await authFetch(request)

  // A stream that never opened is an ordinary failed request — a request-shape
  // failure answers as normal HTTP BEFORE the 200 status line, so it must not
  // be reported as a mid-stream error event.
  if (!response.ok) {
    let envelope: unknown
    try {
      envelope = await response.json()
    } catch {
      /* a proxy 502 is not JSON */
    }
    throw new Error(errorMessage(envelope, `Request failed (${response.status})`))
  }
  if (!response.body) throw new Error('This browser cannot read a streaming response')
  return readSSE(response.body)
}
