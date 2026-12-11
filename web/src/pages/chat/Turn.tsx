import { Link } from 'react-router-dom'
import type {
  ApprovalRequiredEvent,
  DoneEvent,
  ErrorEvent,
  StreamEvent,
} from '../../features/chat/sse'
import { EventTrail } from './EventTrail'

export interface LiveTurn {
  id: string
  // Which serving path this turn went to. It changes what stopping MEANS:
  // hanging up on a generative stream really stops the generation, while an
  // agent run keeps going server-side (P-205) — saying the same thing for both
  // would be wrong in one direction or the other.
  kind: 'generative' | 'agent'
  userText: string
  text: string
  events: StreamEvent[]
  done?: DoneEvent
  error?: ErrorEvent
  approval?: ApprovalRequiredEvent
  streaming: boolean
  stopped?: boolean
}

export function UserBubble({ text }: { text: string }) {
  return (
    <div className="flex justify-end">
      <div className="bg-muted max-w-[80%] rounded-lg px-3 py-2 text-sm whitespace-pre-wrap">
        {text}
      </div>
    </div>
  )
}

// AssistantTurn renders exactly what arrived on the wire.
//
// It never re-derives the answer from `done.outputs` after the stream ends.
// The platform guarantees "what was stored is what was sent"; overwriting the
// concatenated deltas with the final payload would make that guarantee
// untestable from here — which is precisely what this page exists to test.
// `done` is read for METADATA only: usage, cost, filter marker, ids.
export function AssistantTurn({ turn }: { turn: LiveTurn }) {
  const usage = turn.done?.usage
  return (
    <div className="space-y-1.5">
      <EventTrail events={turn.events} />
      {turn.text ? (
        <p className="text-sm whitespace-pre-wrap">
          {turn.text}
          {turn.streaming ? <span className="animate-pulse">▌</span> : null}
        </p>
      ) : turn.streaming ? (
        <p className="text-muted-foreground text-sm">…</p>
      ) : null}

      {turn.approval ? <ApprovalCard approval={turn.approval} /> : null}

      {turn.error ? (
        <p role="alert" className="text-destructive text-sm">
          {turn.error.code}: {turn.error.message}
        </p>
      ) : null}

      {turn.stopped ? (
        <p className="text-muted-foreground text-xs">
          {turn.kind === 'agent'
            ? 'Stopped watching. The run keeps going server-side — closing the stream never cancels it; collect the answer from its trace.'
            : 'Stopped. Hanging up ends the generation.'}
        </p>
      ) : null}

      {turn.done ? (
        <p className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs">
          {usage ? (
            <span className="tabular-nums">
              {usage.input_tokens ?? 0} in / {usage.output_tokens ?? 0} out
            </span>
          ) : null}
          {turn.done.cost_usd ? (
            <span className="tabular-nums">${turn.done.cost_usd.toFixed(6)}</span>
          ) : null}
          {/* Neutral, never red: a filtered answer is the safety control
              working. Red would make correct behaviour look like a failure. */}
          {turn.done.content_filtered ? (
            <span className="border-border rounded-full border px-1.5 py-0.5">
              partially withheld by the content filter
            </span>
          ) : null}
          {turn.done.run_id ? (
            <Link className="underline underline-offset-2" to={`/agent-runs/${turn.done.run_id}`}>
              trace
            </Link>
          ) : null}
        </p>
      ) : null}
    </div>
  )
}

// ApprovalCard is shown when a run parks. The stream closing here is NOT a
// disconnect: a parked run may wait a day for a human, and holding a socket
// open for that is a leak, not a stream. So the card replaces the spinner and
// says the run is still alive on the server.
function ApprovalCard({ approval }: { approval: ApprovalRequiredEvent }) {
  return (
    <div className="border-border bg-card space-y-2 rounded-md border p-3 text-sm">
      <p className="font-medium">Waiting for approval</p>
      <p className="text-muted-foreground text-xs">
        The agent proposed a consequential tool call. The run is parked on the server and resumes
        when someone approves it — nothing was cancelled by the stream closing.
      </p>
      <div className="text-xs">
        <span className="font-mono">{approval.tool}</span>
        {approval.args ? (
          // The exact proposed call, not a summary: an approver must see what
          // will actually execute.
          <pre className="bg-muted mt-1 overflow-x-auto rounded p-2 font-mono text-xs">
            {JSON.stringify(approval.args, null, 2)}
          </pre>
        ) : null}
      </div>
      <div className="flex gap-3 text-xs">
        <Link className="underline underline-offset-2" to={`/agent-runs/${approval.run_id}`}>
          Open the run trace
        </Link>
        <Link className="underline underline-offset-2" to="/agent-approvals">
          Approval queue
        </Link>
      </div>
    </div>
  )
}
