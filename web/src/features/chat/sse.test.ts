import { describe, expect, it, vi } from 'vitest'
import { parseSSE, type StreamEvent } from './sse'

// streamOf turns a list of literal chunks into a ReadableStream, so a test can
// choose exactly where the byte boundaries fall.
function streamOf(chunks: string[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder()
  return new ReadableStream({
    start(controller) {
      for (const c of chunks) controller.enqueue(encoder.encode(c))
      controller.close()
    },
  })
}

async function collect(body: ReadableStream<Uint8Array>): Promise<StreamEvent[]> {
  const out: StreamEvent[] = []
  for await (const ev of parseSSE(body)) out.push(ev)
  return out
}

function frame(name: string, payload: unknown): string {
  return `event: ${name}\ndata: ${JSON.stringify(payload)}\n\n`
}

describe('parseSSE', () => {
  it('reassembles a frame split across chunk boundaries', async () => {
    // The split lands mid-JSON AND mid-frame — parsing per chunk instead of
    // buffering to the blank line is the classic way to lose the last delta.
    const whole = frame('delta', { text: 'hello ' }) + frame('delta', { text: 'world' })
    const cut = Math.floor(whole.length / 2)
    const events = await collect(streamOf([whole.slice(0, cut), whole.slice(cut)]))
    expect(events.map((e) => (e as { text?: string }).text).join('')).toBe('hello world')
  })

  it('reassembles a multi-byte character split across chunks', async () => {
    const whole = frame('delta', { text: 'héllo — ok' })
    const bytes = new TextEncoder().encode(whole)
    const chunks = [bytes.slice(0, 20), bytes.slice(20)]
    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        for (const c of chunks) controller.enqueue(c)
        controller.close()
      },
    })
    const events = await collect(stream)
    expect((events[0] as { text?: string }).text).toBe('héllo — ok')
  })

  it('never surfaces a keep-alive comment as text', async () => {
    const events = await collect(
      streamOf([': ping\n\n', frame('delta', { text: 'hi' }), ': ping\n\n']),
    )
    expect(events).toHaveLength(1)
    expect((events[0] as { text?: string }).text).toBe('hi')
  })

  it('yields an unknown event by name rather than dropping it', async () => {
    // New events are additive within a stream version; swallowing one makes a
    // newer platform look like a broken one.
    const events = await collect(streamOf([frame('citation', { source: 'doc-1' })]))
    expect(events[0]).toMatchObject({ type: 'citation', source: 'doc-1' })
  })

  it('still emits a final frame that arrived without its trailing blank line', async () => {
    const events = await collect(streamOf(['event: done\ndata: {"status":"succeeded"}']))
    expect(events[0]).toMatchObject({ type: 'done', status: 'succeeded' })
  })

  it('skips a malformed frame instead of throwing away the rest of the stream', async () => {
    const events = await collect(
      streamOf(['event: delta\ndata: {not json\n\n', frame('delta', { text: 'ok' })]),
    )
    expect(events).toHaveLength(1)
    expect((events[0] as { text?: string }).text).toBe('ok')
  })

  it('cancels the reader when the consumer breaks out early', async () => {
    // Breaking is the Stop button. Cancelling is what actually stops the
    // platform generating text nobody will read.
    const cancel = vi.fn(async () => {})
    const reader = {
      read: vi.fn(async () => ({
        done: false,
        value: new TextEncoder().encode(frame('delta', { text: 'a' })),
      })),
      cancel,
    }
    const body = { getReader: () => reader } as unknown as ReadableStream<Uint8Array>

    for await (const _ev of parseSSE(body)) break

    expect(cancel).toHaveBeenCalled()
  })
})
