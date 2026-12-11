// SSE client for the P-205 streaming endpoints.
//
// `EventSource` cannot be used at all here: it sends no `Authorization` header
// and cannot POST a body, while our auth is a Bearer token held in Zustand
// (§6.8) and both stream endpoints take a JSON body. So it is `fetch` plus a
// small frame parser.
//
// This mirrors `sdks/typescript/src/stream.ts` on purpose — same contract, same
// parsing rules. The console cannot import the SDK (a separate published
// package, not a dependency of `web/`), so the parser exists twice; the shape it
// parses is fixed by `internal/pkg/httpserver/sse.go`, which is the single
// authority for both.

export type StreamPhase = 'retrieving' | 'calling_tool' | 'generating'

export interface StateEvent {
  type: 'state'
  phase: StreamPhase
}

export interface DeltaEvent {
  type: 'delta'
  text: string
}

export interface ToolCallEvent {
  type: 'tool_call'
  tool: string
}

// No payload, deliberately (P-205): a tool result can be large and can hold
// data that must not reach the product's end user. Never add a "view result"
// affordance here — the data is not on the wire to show.
export interface ToolResultEvent {
  type: 'tool_result'
  tool: string
  is_error?: boolean
  duration_ms?: number
}

// Carries the proposed arguments, unlike tool_call: an approver has to see
// exactly what will execute.
export interface ApprovalRequiredEvent {
  type: 'approval_required'
  run_id: string
  step_id: string
  tool: string
  args?: Record<string, unknown>
}

export interface DoneEvent {
  type: 'done'
  capability_id?: string
  run_id?: string
  session_id?: string
  status?: string
  outputs?: Record<string, unknown>
  usage?: { input_tokens?: number; output_tokens?: number }
  cost_usd?: number
  content_filtered?: boolean
}

export interface ErrorEvent {
  type: 'error'
  code: string
  message: string
  request_id?: string
  details?: { field?: string; issue?: string }[]
}

// An event name this build does not know is surfaced, not dropped: new events
// are additive within a stream version, and swallowing one makes a newer
// platform look like a broken one.
export interface UnknownEvent {
  type: string
  [key: string]: unknown
}

export type StreamEvent =
  | StateEvent
  | DeltaEvent
  | ToolCallEvent
  | ToolResultEvent
  | ApprovalRequiredEvent
  | DoneEvent
  | ErrorEvent
  | UnknownEvent

export interface SSEHandle {
  events: AsyncGenerator<StreamEvent>
  /**
   * Hang up now. This cancels the READER, which is the only thing that
   * unblocks a read already waiting on the network — a consumer that merely
   * stops looping stays parked inside that pending read until the server sends
   * something, so a Stop button built on the loop alone appears to do nothing.
   */
  hangUp: () => Promise<void>
}

// readSSE turns a response body into events plus an explicit hang-up.
export function readSSE(body: ReadableStream<Uint8Array>): SSEHandle {
  const reader = body.getReader()
  return {
    events: iterate(reader),
    hangUp: () => reader.cancel().catch(() => {}),
  }
}

// parseSSE is the plain iterator form, for callers with nothing to cancel.
export async function* parseSSE(body: ReadableStream<Uint8Array>): AsyncGenerator<StreamEvent> {
  yield* readSSE(body).events
}

// Frames are separated by a blank line and may be split across chunk
// boundaries anywhere, including mid-UTF-8 — so the decoder streams and the
// buffer is cut only on a complete frame. Parsing per chunk instead is the
// classic way to lose the last delta of a message.
async function* iterate(
  reader: ReadableStreamDefaultReader<Uint8Array>,
): AsyncGenerator<StreamEvent> {
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      let sep: number
      while ((sep = buffer.indexOf('\n\n')) !== -1) {
        const frame = buffer.slice(0, sep)
        buffer = buffer.slice(sep + 2)
        const ev = parseFrame(frame)
        if (ev) yield ev
      }
    }
    // A stream that ended without a trailing blank line still owes its last frame.
    const tail = parseFrame(buffer)
    if (tail) yield tail
  } finally {
    // Cancelling on `break` (the Stop button, or the component unmounting) is
    // what stops the platform generating text nobody will read.
    await reader.cancel().catch(() => {})
  }
}

function parseFrame(frame: string): StreamEvent | null {
  let name = ''
  const dataLines: string[] = []
  for (const raw of frame.split('\n')) {
    const line = raw.endsWith('\r') ? raw.slice(0, -1) : raw
    // Blank, or a keep-alive comment (`: ping`) — never text.
    if (!line || line.startsWith(':')) continue
    if (line.startsWith('event:')) name = line.slice(6).trim()
    else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim())
  }
  if (!name || dataLines.length === 0) return null
  try {
    const payload = JSON.parse(dataLines.join('\n')) as Record<string, unknown>
    return { ...payload, type: name } as StreamEvent
  } catch {
    return null
  }
}
