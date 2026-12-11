import { api, errorMessage, fieldError } from '../../api/client'
import type { components } from '../../api/schema'

export type AgentTool = components['schemas']['AgentTool']
export type AgentToolUpsert = components['schemas']['AgentToolUpsert']
export type AgentToolGrant = components['schemas']['AgentToolGrant']
export type AgentSideEffectClass = components['schemas']['AgentSideEffectClass']
export type AgentToolBacking = components['schemas']['AgentToolBacking']
export type AgentToolManagedBy = components['schemas']['AgentToolManagedBy']
export type AgentToolRouting = components['schemas']['AgentToolRouting']
export type AppContextDescriptor = components['schemas']['AppContextDescriptor']

// DEFAULT_TOOL_BUDGET mirrors agenttool.DefaultToolBudget in Go. It is shown
// as help text only — the platform, not this constant, decides.
export const DEFAULT_TOOL_BUDGET = 5

// The two ways a call reaches the developer's own code (P-201 worker, P-206
// webhook). Same tool definition either way — only the transport differs,
// which is why switching is configuration and touches no tool code.
export type ToolTransport = 'worker' | 'webhook'

export const TRANSPORT_LABELS: Record<ToolTransport, string> = {
  worker: 'Worker (your process long-polls Pradra)',
  webhook: 'Webhook (Pradra calls your HTTPS endpoint)',
}

export const SIDE_EFFECT_LABELS: Record<AgentSideEffectClass, string> = {
  read_only: 'Read-only',
  reversible_write: 'Reversible write',
  consequential: 'Consequential (always requires approval)',
}

export const BACKING_LABELS: Record<AgentToolBacking, string> = {
  native: 'Native (predict / dataset stats)',
  connector: 'Connector',
  plugin: 'Plugin',
  external: 'External (your own code, via a worker)',
}

// httpsUrlError checks only the two things a client can check without holding
// a second copy of a security rule: that the value parses, and that it is
// https. Whether the host is loopback/private/link-local/metadata is the
// SERVER's decision (and its dialer re-checks every resolved address at
// dispatch) — duplicating that IP-range list here guarantees two copies that
// disagree the day they diverge.
export function httpsUrlError(raw: string): string {
  const value = raw.trim()
  if (!value) return 'A webhook URL is required'
  let parsed: URL
  try {
    parsed = new URL(value)
  } catch {
    return 'Enter a full URL, e.g. https://api.example.com/pradra/tools'
  }
  if (parsed.protocol !== 'https:') return 'The URL must use https'
  return ''
}

function ref(t: AgentTool): Record<string, unknown> {
  return (t.backing_ref ?? {}) as Record<string, unknown>
}

// toolTransport answers "where does this tool actually execute" for the
// registry table. Only an external tool has a transport; everything else runs
// inside Pradra.
export function toolTransport(t: AgentTool): ToolTransport | null {
  if (t.backing !== 'external') return null
  const v = ref(t).transport
  return v === 'worker' || v === 'webhook' ? v : null
}

export function toolPoolName(t: AgentTool): string {
  const v = ref(t).pool
  return typeof v === 'string' ? v : ''
}

export function toolWebhookURL(t: AgentTool): string {
  const v = ref(t).url
  return typeof v === 'string' ? v : ''
}

export function toolWebhookSecretId(t: AgentTool): string {
  const v = ref(t).secret_id
  return typeof v === 'string' ? v : ''
}

export function toolWebhookTimeout(t: AgentTool): string {
  const v = ref(t).timeout_seconds
  return typeof v === 'number' ? String(v) : ''
}

// A tool auto-registered from a worker manifest is owned by that manifest
// (P-200 fence D2): editing it here would be overwritten by the next
// registration, and the console's own upsert carries no managed_by, so a save
// would silently demote it to a console tool. Refuse the edit instead.
export function isManagedBySdk(t: AgentTool): boolean {
  return t.managed_by === 'sdk'
}

// routingSummary is the table-cell rendering of a tool's selection metadata:
// "3 kw · 1 re · p5 · fallback". A tool with none competes on its name alone,
// which is a real configuration, not a gap — so it reads as "name only" rather
// than as an empty cell.
export function routingSummary(r: AgentToolRouting | undefined): string {
  const parts: string[] = []
  const kw = r?.keywords?.length ?? 0
  const re = r?.patterns?.length ?? 0
  if (kw) parts.push(`${kw} kw`)
  if (re) parts.push(`${re} re`)
  if (r?.priority) parts.push(`p${r.priority}`)
  if (r?.fallback) parts.push('fallback')
  return parts.length > 0 ? parts.join(' · ') : 'name only'
}

// routingChipErrors picks the per-index issues out of a 422's details[] for one
// routing list. The server reports them as `routing.patterns[2]`, which is the
// only way to say WHICH pattern failed to compile.
export function routingChipErrors(
  details: { field?: string; issue?: string }[],
  list: 'keywords' | 'patterns',
): Record<number, string> {
  const out: Record<number, string> = {}
  for (const d of details) {
    const m = /^routing\.(keywords|patterns)\[(\d+)\]$/.exec(d.field ?? '')
    if (m && m[1] === list) out[Number(m[2])] = d.issue ?? 'rejected'
  }
  return out
}

// ── app-context descriptors (P-206) ──────────────────────────────────────────
//
// Read-only in the console on purpose: the SDK worker handshake re-registers
// every descriptor on every deploy, so a console edit would appear to work and
// then vanish at the next deploy — the same fence as an sdk-managed tool.

export async function listAppContexts(orgId: string): Promise<AppContextDescriptor[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/app-contexts', {
    params: { path: { id: orgId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load app contexts'))
  return data.data ?? []
}

export async function deleteAppContext(orgId: string, contextType: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/organizations/{id}/app-contexts/{contextType}', {
    params: { path: { id: orgId, contextType } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete app context'))
}

// prefetchArgsSummary renders the declarative mapping the way it is stored,
// e.g. `order_id ← $context_id`. This is the one place the client's own
// $context_id meets a tool argument, so it is shown literally rather than
// prettified.
export function prefetchArgsSummary(args: Record<string, unknown> | undefined): string {
  const entries = Object.entries(args ?? {})
  if (entries.length === 0) return '—'
  return entries.map(([k, v]) => `${k} ← ${String(v)}`).join(', ')
}

export async function listAgentTools(orgId: string): Promise<AgentTool[]> {
  const { data, error } = await api.GET('/api/v1/organizations/{id}/agent-tools', {
    params: { path: { id: orgId }, query: { page_size: 200 } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load agent tools'))
  return data.data ?? []
}

export async function createAgentTool(orgId: string, body: AgentToolUpsert): Promise<AgentTool> {
  const { data, error } = await api.POST('/api/v1/organizations/{id}/agent-tools', {
    params: { path: { id: orgId } },
    body,
  })
  // FieldError, not Error: a rejected regex is reported per index
  // (`routing.patterns[2]`) and the form puts it on that chip.
  if (error || !data) throw fieldError(error, 'Failed to create agent tool')
  return data.data
}

export async function updateAgentTool(
  orgId: string,
  toolId: string,
  body: AgentToolUpsert,
): Promise<AgentTool> {
  const { data, error } = await api.PUT('/api/v1/organizations/{id}/agent-tools/{toolID}', {
    params: { path: { id: orgId, toolID: toolId } },
    body,
  })
  if (error || !data) throw fieldError(error, 'Failed to update agent tool')
  return data.data
}

export async function deleteAgentTool(orgId: string, toolId: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/organizations/{id}/agent-tools/{toolID}', {
    params: { path: { id: orgId, toolID: toolId } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to delete agent tool'))
}

export async function listGrants(capabilityId: string): Promise<AgentToolGrant[]> {
  const { data, error } = await api.GET('/api/v1/capabilities/{id}/agent-tools', {
    params: { path: { id: capabilityId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to load tool grants'))
  return data.data ?? []
}

export async function grantTool(capabilityId: string, toolId: string): Promise<AgentToolGrant> {
  const { data, error } = await api.POST('/api/v1/capabilities/{id}/agent-tools/{toolID}', {
    params: { path: { id: capabilityId, toolID: toolId } },
  })
  if (error || !data) throw new Error(errorMessage(error, 'Failed to grant tool'))
  return data.data
}

export async function revokeTool(capabilityId: string, toolId: string): Promise<void> {
  const { error } = await api.DELETE('/api/v1/capabilities/{id}/agent-tools/{toolID}', {
    params: { path: { id: capabilityId, toolID: toolId } },
  })
  if (error) throw new Error(errorMessage(error, 'Failed to revoke tool'))
}
