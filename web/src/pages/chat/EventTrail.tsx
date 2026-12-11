import { useState } from 'react'
import type { StreamEvent } from '../../features/chat/sse'

const PHASE_LABELS: Record<string, string> = {
  retrieving: 'retrieving context',
  calling_tool: 'calling a tool',
  generating: 'generating',
}

// EventTrail renders the non-text stream events as a thin, collapsible trace:
// useful while debugging, never dominating the conversation.
//
// A `tool_result` shows name, outcome and duration and NOTHING ELSE — the
// payload is deliberately absent from the wire (P-205), because a tool result
// can be large and can carry data that must not reach a product's end user.
// Do not add a "view result" control here: there is no result to view.
export function EventTrail({ events }: { events: StreamEvent[] }) {
  const [open, setOpen] = useState(false)
  if (events.length === 0) return null

  const summary = events
    .filter((e) => e.type === 'tool_call')
    .map((e) => (e as { tool: string }).tool)

  return (
    <div className="text-muted-foreground text-xs">
      <button
        type="button"
        className="hover:text-foreground underline-offset-2 hover:underline"
        onClick={() => setOpen((v) => !v)}
      >
        {open ? '▾' : '▸'} {events.length} event{events.length === 1 ? '' : 's'}
        {summary.length > 0 ? ` · ${summary.join(', ')}` : ''}
      </button>
      {open ? (
        <ul className="border-border/60 mt-1 space-y-0.5 border-l pl-3">
          {events.map((e, i) => (
            <li key={i}>{describe(e)}</li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

function describe(e: StreamEvent): string {
  switch (e.type) {
    case 'state': {
      const phase = (e as { phase?: string }).phase ?? ''
      return PHASE_LABELS[phase] ?? phase
    }
    case 'tool_call':
      return `tool_call ${(e as { tool?: string }).tool ?? ''}`
    case 'tool_result': {
      const r = e as { tool?: string; is_error?: boolean; duration_ms?: number }
      const outcome = r.is_error ? 'failed' : 'ok'
      return `tool_result ${r.tool ?? ''} → ${outcome}${r.duration_ms ? ` (${r.duration_ms}ms)` : ''}`
    }
    case 'approval_required':
      return `approval_required ${(e as { tool?: string }).tool ?? ''}`
    default:
      // An event this build does not know is shown by name rather than
      // dropped: new events are additive within a stream version, and
      // swallowing one makes a newer platform look like a broken one.
      return e.type
  }
}
