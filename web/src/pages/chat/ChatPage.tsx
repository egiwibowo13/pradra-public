import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { MissingWorkspaceNotice } from '../../components/MissingWorkspaceNotice'
import { PageHeader } from '../../components/layout/PageHeader'
import { ConfirmDialog } from '../../components/ui/ConfirmDialog'
import { StatusBadge } from '../../components/ui/StatusBadge'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import {
  chatKind,
  createSession,
  deleteSession,
  listChattableCapabilities,
  listMessages,
  listSessions,
  primaryInputField,
  sendTurn,
  unfilledRequiredFields,
  updateSession,
  type Capability,
  type Session,
} from '../../features/chat/chat'
import type { ApprovalRequiredEvent, DoneEvent, ErrorEvent } from '../../features/chat/sse'
import { useContextStore } from '../../stores/context'
import { toast } from '../../stores/toast'
import { AssistantTurn, UserBubble, type LiveTurn } from './Turn'

// ChatPage is the console's conversation surface over P-204 sessions and P-205
// streaming. It is an OPERATOR tool: a product's own end users talk to Pradra
// through the SDK, not through this page — which is why a console session
// carries no `principal` (see createSession).
export function ChatPage() {
  const workspaceId = useContextStore((s) => s.workspaceId)
  const { sessionId } = useParams<{ sessionId: string }>()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [newOpen, setNewOpen] = useState(false)
  const [deleteFor, setDeleteFor] = useState<Session | null>(null)

  const sessionsQuery = useQuery({
    enabled: !!workspaceId,
    queryKey: ['sessions', workspaceId],
    queryFn: () => listSessions(workspaceId!),
  })
  const sessions = sessionsQuery.data ?? []
  const active = sessions.find((s) => s.id === sessionId) ?? null

  const capsQuery = useQuery({
    enabled: !!workspaceId,
    queryKey: ['chat-capabilities', workspaceId],
    queryFn: () => listChattableCapabilities(workspaceId!),
  })

  const invalidateSessions = () =>
    void queryClient.invalidateQueries({ queryKey: ['sessions', workspaceId] })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteSession(id),
    onSuccess: (_r, id) => {
      toast.success('Session deleted', 'Any agent run born from it keeps its trace.')
      setDeleteFor(null)
      if (id === sessionId) navigate('/chat')
      invalidateSessions()
    },
    onError: (e: Error) => {
      toast.error(e.message)
      setDeleteFor(null)
    },
  })

  const archiveMutation = useMutation({
    mutationFn: (s: Session) =>
      updateSession(s.id, { status: s.status === 'archived' ? 'active' : 'archived' }),
    onSuccess: () => invalidateSessions(),
    onError: (e: Error) => toast.error(e.message),
  })

  if (!workspaceId) {
    return (
      <MissingWorkspaceNotice message="Select a workspace in the top bar to open a conversation." />
    )
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Chat"
        description="Talk to a generative or agent capability. Answers stream as they are produced, and every turn is recorded in the session transcript."
        actions={<Button onClick={() => setNewOpen(true)}>New conversation</Button>}
      />

      <div className="grid gap-4 lg:grid-cols-[260px_1fr]">
        <aside className="border-border bg-card h-fit rounded-lg border p-2">
          {sessionsQuery.isLoading ? (
            <p className="text-muted-foreground p-2 text-sm">Loading…</p>
          ) : sessions.length === 0 ? (
            <p className="text-muted-foreground p-2 text-sm">
              No conversations yet. Start one to test a capability by typing rather than by
              assembling a curl.
            </p>
          ) : (
            <ul className="space-y-0.5">
              {sessions.map((s) => (
                <li key={s.id}>
                  <button
                    type="button"
                    onClick={() => navigate(`/chat/${s.id}`)}
                    className={`hover:bg-muted/60 w-full truncate rounded-md px-2 py-1.5 text-left text-sm ${
                      s.id === sessionId ? 'bg-muted font-medium' : ''
                    }`}
                  >
                    {s.title || 'Untitled'}
                    {s.status === 'archived' ? (
                      <span className="text-muted-foreground text-xs"> · archived</span>
                    ) : null}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </aside>

        <section className="border-border bg-card min-h-[28rem] rounded-lg border">
          {active ? (
            <Conversation
              key={active.id}
              session={active}
              capability={capsQuery.data?.find((c) => c.id === active.capability_id)}
              onArchiveToggle={() => archiveMutation.mutate(active)}
              onDelete={() => setDeleteFor(active)}
            />
          ) : (
            <p className="text-muted-foreground p-6 text-sm">
              Select a conversation, or start a new one.
            </p>
          )}
        </section>
      </div>

      <NewSessionDialog
        open={newOpen}
        onOpenChange={setNewOpen}
        capabilities={capsQuery.data ?? []}
        isLoading={capsQuery.isLoading}
        onCreated={(s) => {
          invalidateSessions()
          navigate(`/chat/${s.id}`)
        }}
      />

      <ConfirmDialog
        open={!!deleteFor}
        onOpenChange={(v) => !v && setDeleteFor(null)}
        title={`Delete "${deleteFor?.title || 'Untitled'}"?`}
        description="The transcript is soft-deleted and purged later. Any agent run born from this conversation keeps its trace — deleting a conversation never deletes the record of what an agent actually did."
        confirmLabel="Delete"
        danger
        pending={deleteMutation.isPending}
        onConfirm={() => deleteFor && deleteMutation.mutate(deleteFor.id)}
      />
    </div>
  )
}

function Conversation({
  session,
  capability,
  onArchiveToggle,
  onDelete,
}: {
  session: Session
  capability: Capability | undefined
  onArchiveToggle: () => void
  onDelete: () => void
}) {
  const [draft, setDraft] = useState('')
  const [turns, setTurns] = useState<LiveTurn[]>([])
  const abortRef = useRef<AbortController | null>(null)
  // Stop hangs up on the READER, not just on the request. A loop that merely
  // stops iterating is still parked inside a pending `read()` until the server
  // sends something, so a Stop built on the loop alone appears to do nothing on
  // an idle stream. The abort signal is kept as well, so the request itself is
  // torn down where the fetch layer honours it.
  const hangUpRef = useRef<(() => Promise<void>) | null>(null)
  const stoppedRef = useRef(false)
  const streaming = turns.some((t) => t.streaming)

  // The transcript is loaded once when the conversation opens and is NOT
  // refetched after a turn. Re-reading it would replace the text the deltas
  // produced with the stored text, hiding exactly the discrepancy this page
  // exists to make visible ("what was stored is what was sent"). Reload the
  // page to compare the two deliberately.
  const messagesQuery = useQuery({
    queryKey: ['session-messages', session.id],
    queryFn: () => listMessages(session.id),
  })

  // Unmounting (switching conversation, leaving the page) hangs up too — a
  // stream nobody is reading is text the platform is still paying to generate.
  useEffect(() => {
    return () => {
      stoppedRef.current = true
      void hangUpRef.current?.()
      abortRef.current?.abort()
    }
  }, [])

  const kind = capability ? chatKind(capability) : null
  const field = primaryInputField(capability)
  const missing = unfilledRequiredFields(capability)
  const archived = session.status === 'archived'

  async function send() {
    const text = draft.trim()
    if (!text || streaming || archived) return
    if (!kind) {
      toast.error('Unknown capability', 'Reload the page — its type could not be resolved.')
      return
    }
    setDraft('')
    const id = `turn-${Date.now()}`
    setTurns((prev) => [
      ...prev,
      { id, kind, userText: text, text: '', events: [], streaming: true },
    ])

    const controller = new AbortController()
    abortRef.current = controller
    stoppedRef.current = false
    const patch = (fn: (t: LiveTurn) => LiveTurn) =>
      setTurns((prev) => prev.map((t) => (t.id === id ? fn(t) : t)))

    try {
      const stream = await sendTurn({
        capabilityId: session.capability_id,
        kind,
        sessionId: session.id,
        text,
        field,
        signal: controller.signal,
      })
      hangUpRef.current = stream.hangUp
      // A Stop pressed while the request was still in flight must not be lost.
      if (stoppedRef.current) await stream.hangUp()
      for await (const ev of stream.events) {
        if (stoppedRef.current) {
          patch((t) => ({ ...t, stopped: true }))
          break
        }
        switch (ev.type) {
          case 'delta':
            patch((t) => ({ ...t, text: t.text + ((ev as { text?: string }).text ?? '') }))
            break
          case 'done':
            patch((t) => ({ ...t, done: ev as DoneEvent, streaming: false }))
            break
          case 'error':
            patch((t) => ({ ...t, error: ev as ErrorEvent, streaming: false }))
            break
          case 'approval_required':
            patch((t) => ({
              ...t,
              approval: ev as ApprovalRequiredEvent,
              events: [...t.events, ev],
              streaming: false,
            }))
            break
          default:
            patch((t) => ({ ...t, events: [...t.events, ev] }))
        }
      }
    } catch (e) {
      const err = e as Error
      // An abort is the Stop button, not a failure.
      if (err.name === 'AbortError') patch((t) => ({ ...t, streaming: false, stopped: true }))
      else patch((t) => ({ ...t, streaming: false, error: { type: 'error', code: 'STREAM_FAILED', message: err.message } }))
    } finally {
      // Marked here, not only at the `break`: hanging up makes the reader
      // report end-of-stream, so a stopped turn usually leaves the loop the
      // same way a finished one does.
      patch((t) => ({ ...t, streaming: false, stopped: t.stopped || stoppedRef.current }))
      abortRef.current = null
      hangUpRef.current = null
    }
  }

  return (
    <div className="flex h-full flex-col">
      <header className="border-border flex flex-wrap items-center justify-between gap-2 border-b p-3">
        <div className="min-w-0">
          <p className="truncate text-sm font-medium">{session.title || 'Untitled'}</p>
          <p className="text-muted-foreground text-xs">
            {capability ? `${capability.name} · ${capability.type}` : 'Loading capability…'}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <StatusBadge status={session.status} />
          <Button size="sm" variant="ghost" onClick={onArchiveToggle}>
            {archived ? 'Unarchive' : 'Archive'}
          </Button>
          <Button size="sm" variant="ghost" onClick={onDelete}>
            Delete
          </Button>
        </div>
      </header>

      <div className="flex-1 space-y-4 overflow-y-auto p-4">
        {messagesQuery.isLoading ? (
          <p className="text-muted-foreground text-sm">Loading transcript…</p>
        ) : null}
        {(messagesQuery.data ?? []).map((m) =>
          m.role === 'user' ? (
            <UserBubble key={m.id} text={m.content} />
          ) : (
            <StoredAssistantMessage key={m.id} message={m} />
          ),
        )}
        {turns.map((t) => (
          <div key={t.id} className="space-y-3">
            <UserBubble text={t.userText} />
            <AssistantTurn turn={t} />
          </div>
        ))}
      </div>

      <footer className="border-border border-t p-3">
        {archived ? (
          <p className="text-muted-foreground text-sm">
            This conversation is archived. It stays readable, but takes no further turns —
            unarchive it to continue.
          </p>
        ) : (
          <>
            <textarea
              aria-label="Message"
              rows={2}
              className="border-input focus:border-ring focus:ring-ring/30 w-full rounded-md border px-3 py-2 text-sm focus:ring-2 focus:outline-none"
              placeholder="Type a message… (Enter to send, Shift+Enter for a new line)"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  void send()
                }
              }}
            />
            <div className="mt-2 flex items-center justify-between gap-3">
              <p className="text-muted-foreground text-xs">
                Sent as <code>{field}</code>
                {missing.length > 0
                  ? ` — this capability also requires ${missing.join(', ')}, which a chat box cannot fill; the server will refuse the turn.`
                  : ''}
              </p>
              {streaming ? (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    stoppedRef.current = true
                    void hangUpRef.current?.()
                    abortRef.current?.abort()
                  }}
                >
                  Stop
                </Button>
              ) : (
                // Held until the capability resolves: the contract decides
                // which field the message fills, so sending before it loads
                // would guess the wrong one.
                <Button size="sm" onClick={() => void send()} disabled={!draft.trim() || !kind}>
                  Send
                </Button>
              )}
            </div>
          </>
        )}
      </footer>
    </div>
  )
}

// A stored assistant message. `tool_digest` is rendered as a trace note, never
// as assistant prose: it is truncated tool output the model was shown, not
// something it said.
function StoredAssistantMessage({
  message,
}: {
  message: { content: string; tool_digest?: Record<string, unknown>; cost_usd?: number; run_id?: string }
}) {
  const tools = Object.keys(message.tool_digest ?? {}).filter((k) => !k.startsWith('_'))
  return (
    <div className="space-y-1">
      {tools.length > 0 ? (
        <p className="text-muted-foreground text-xs">tool data seen: {tools.join(', ')}</p>
      ) : null}
      <p className="text-sm whitespace-pre-wrap">{message.content}</p>
    </div>
  )
}

function NewSessionDialog({
  open,
  onOpenChange,
  capabilities,
  isLoading,
  onCreated,
}: {
  open: boolean
  onOpenChange: (v: boolean) => void
  capabilities: Capability[]
  isLoading: boolean
  onCreated: (s: Session) => void
}) {
  const [capabilityId, setCapabilityId] = useState('')
  const [title, setTitle] = useState('')
  const [error, setError] = useState('')

  const mutation = useMutation({
    mutationFn: () => createSession(capabilityId, title.trim() || undefined),
    onSuccess: (s) => {
      setCapabilityId('')
      setTitle('')
      setError('')
      onOpenChange(false)
      onCreated(s)
    },
    onError: (e: Error) => setError(e.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New conversation</DialogTitle>
        </DialogHeader>
        <div className="space-y-3">
          <div>
            <Label htmlFor="chat-capability">Capability</Label>
            <Select value={capabilityId} onValueChange={setCapabilityId}>
              <SelectTrigger id="chat-capability">
                <SelectValue placeholder={isLoading ? 'Loading…' : 'Choose a capability…'} />
              </SelectTrigger>
              <SelectContent>
                {capabilities.map((c) => (
                  <SelectItem key={c.id} value={c.id}>
                    {c.name} · {c.type}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {!isLoading && capabilities.length === 0 ? (
              <p className="text-muted-foreground mt-1 text-xs">
                No generative or agent capability in this workspace yet.
              </p>
            ) : null}
          </div>
          <div>
            <Label htmlFor="chat-title">Title (optional)</Label>
            <Input id="chat-title" value={title} onChange={(e) => setTitle(e.target.value)} />
          </div>
          {/* Stated, not silently omitted: an operator opening a console
              session is not one of the product's end users, and inventing a
              principal here would put a fake identity on every tool dispatch
              the conversation makes. */}
          <p className="text-muted-foreground text-xs">
            Console conversations carry no <code>principal</code>. That identity belongs to an end
            user of your product and is supplied by your own server through the SDK.
          </p>
          {error ? (
            <p role="alert" className="text-destructive text-sm">
              {error}
            </p>
          ) : null}
        </div>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={!capabilityId || mutation.isPending} onClick={() => mutation.mutate()}>
            Start
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
