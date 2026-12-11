/**
 * Server-Sent Events client (P-205).
 *
 * The stream is consumed as an async iterator, so a product writes
 * `for await (const ev of pradra.predictStream(...))` and gets ordinary
 * control flow — `break` closes the connection, a throw propagates, and the
 * `finally` block cancels the reader.
 */

import { ApiError, type ApiErrorBody } from "./http.ts";

/** Phases reported by a `state` event. */
export type StreamPhase = "retrieving" | "calling_tool" | "generating";

export interface StateEvent {
  type: "state";
  phase: StreamPhase;
}

export interface DeltaEvent {
  type: "delta";
  /** A chunk of answer text, already past the platform's content-filter redactor. */
  text: string;
}

export interface ToolCallEvent {
  type: "tool_call";
  tool: string;
}

export interface ToolResultEvent {
  type: "tool_result";
  tool: string;
  is_error: boolean;
  duration_ms: number;
}

export interface ApprovalRequiredEvent {
  type: "approval_required";
  run_id: string;
  step_id: string;
  tool: string;
  args?: Record<string, unknown>;
}

export interface DoneEvent {
  type: "done";
  capability_id?: string;
  run_id?: string;
  session_id?: string;
  status?: string;
  outputs?: Record<string, unknown>;
  usage?: { input_tokens?: number; output_tokens?: number };
  cost_usd?: number;
  /** The answer was withheld or truncated by the platform's content filter. */
  content_filtered?: boolean;
}

export interface ErrorEvent {
  type: "error";
  code: string;
  message: string;
  request_id?: string;
  details?: Array<{ field?: string; issue?: string }>;
}

/**
 * Any event the platform may send. An event name this SDK version does not know
 * arrives as `UnknownEvent` rather than being dropped: new events are additive
 * within a stream version, and silently swallowing one would make a newer
 * platform look like a broken one.
 */
export interface UnknownEvent {
  type: string;
  [key: string]: unknown;
}

export type StreamEvent =
  | StateEvent
  | DeltaEvent
  | ToolCallEvent
  | ToolResultEvent
  | ApprovalRequiredEvent
  | DoneEvent
  | ErrorEvent
  | UnknownEvent;

/**
 * Parse an SSE body into events.
 *
 * Frames are separated by a blank line and may be split across chunk
 * boundaries anywhere — including mid-UTF-8 — so the decoder streams and the
 * buffer is only cut on a complete frame. Doing this per chunk instead is the
 * classic way to lose the last delta of a message.
 */
export async function* parseSSE(
  body: ReadableStream<Uint8Array>,
): AsyncGenerator<StreamEvent> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let sep: number;
      while ((sep = buffer.indexOf("\n\n")) !== -1) {
        const frame = buffer.slice(0, sep);
        buffer = buffer.slice(sep + 2);
        const ev = parseFrame(frame);
        if (ev) yield ev;
      }
    }
    // A stream that ended without a trailing blank line still owes its last frame.
    const tail = parseFrame(buffer);
    if (tail) yield tail;
  } finally {
    // Cancelling on `break` is what stops the platform generating text nobody
    // is going to read.
    await reader.cancel().catch(() => {});
  }
}

function parseFrame(frame: string): StreamEvent | null {
  let name = "";
  const dataLines: string[] = [];
  for (const raw of frame.split("\n")) {
    const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    if (!line || line.startsWith(":")) continue; // blank or keep-alive comment
    if (line.startsWith("event:")) name = line.slice(6).trim();
    else if (line.startsWith("data:")) dataLines.push(line.slice(5).trim());
  }
  if (!name || dataLines.length === 0) return null;
  try {
    const payload = JSON.parse(dataLines.join("\n")) as Record<string, unknown>;
    return { ...payload, type: name } as StreamEvent;
  } catch {
    return null;
  }
}

/**
 * Open an SSE request and iterate its events.
 *
 * A non-2xx is thrown as the usual `ApiError` — a stream that never opened is
 * an ordinary failed request, and a caller should not have to discover that by
 * iterating nothing. A terminal `error` event, by contrast, is yielded rather
 * than thrown: by then the caller may already have received text, and losing
 * that in an exception would be worse than reporting the failure in order.
 */
export async function* openStream(
  send: () => Promise<Response>,
): AsyncGenerator<StreamEvent> {
  const resp = await send();
  if (!resp.ok) {
    let envelope: ApiErrorBody = {};
    try {
      envelope = ((await resp.json()) as { error?: ApiErrorBody })?.error ?? {};
    } catch {
      /* non-JSON error body (e.g. a proxy 502) */
    }
    throw new ApiError(resp.status, envelope);
  }
  if (!resp.body) {
    throw new Error("streaming is not supported by this fetch implementation");
  }
  yield* parseSSE(resp.body);
}
