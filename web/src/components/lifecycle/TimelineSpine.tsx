import { useState, type ReactNode } from 'react'

export type SpineState = 'done' | 'active' | 'pending' | 'fail'

export interface SpineNodeProps {
  // Left content of the node header (title + inline badges).
  title: ReactNode
  // Right-aligned muted timestamp / duration.
  time?: ReactNode
  state?: SpineState
  // When present the node header is a toggle that reveals this body.
  children?: ReactNode
  // Start expanded (e.g. the newest / active node).
  defaultOpen?: boolean
}

// One event on a vertical history — a dataset version, a sync run, a promotion.
export function SpineNode({ title, time, state = 'pending', children, defaultOpen = false }: SpineNodeProps) {
  const [open, setOpen] = useState(defaultOpen)
  const dot =
    state === 'done'
      ? 'border-foreground bg-foreground'
      : state === 'active'
        ? 'border-ring bg-card ring-ring/25 ring-[3px]'
        : state === 'fail'
          ? 'border-danger-fg bg-danger-bg'
          : 'border-border bg-card'
  return (
    <li className="relative pb-4 last:pb-0">
      <span
        aria-hidden
        className={`bg-background absolute top-1 left-[-26px] size-[13px] rounded-full border-[1.5px] shadow-[0_0_0_3px_var(--background)] ${dot}`}
      />
      <div className="border-border bg-card overflow-hidden rounded-lg border">
        {children ? (
          <button
            type="button"
            aria-expanded={open}
            onClick={() => setOpen((v) => !v)}
            className="hover:bg-muted flex w-full items-center justify-between gap-2 px-3 py-2 text-left"
          >
            <span className="flex items-center gap-2 text-[13px] font-medium">{title}</span>
            {time ? <span className="text-muted-foreground text-[12px] tabular-nums">{time}</span> : null}
          </button>
        ) : (
          <div className="flex items-center justify-between gap-2 px-3 py-2">
            <span className="flex items-center gap-2 text-[13px] font-medium">{title}</span>
            {time ? <span className="text-muted-foreground text-[12px] tabular-nums">{time}</span> : null}
          </div>
        )}
        {children && open ? (
          <div className="border-border text-muted-foreground border-t px-3 py-2.5 text-[13px]">{children}</div>
        ) : null}
      </div>
    </li>
  )
}

// The vertical timeline container. Newest node first; a hairline runs the full
// height behind the node dots.
export function TimelineSpine({ children }: { children: ReactNode }) {
  return (
    <ol className="relative ml-2 list-none pl-[26px]">
      <span aria-hidden className="bg-border absolute top-1.5 bottom-1.5 left-1.5 w-px" />
      {children}
    </ol>
  )
}
