import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

export interface FlowNodeProps {
  // Small uppercase eyebrow — the node's role (e.g. "Dataset ver").
  kind: string
  title: ReactNode
  meta?: ReactNode
  // Deep-link target; the node becomes a link when set.
  to?: string
  // Emphasise this node as the subject of the current page.
  highlight?: boolean
}

export function FlowNode({ kind, title, meta, to, highlight }: FlowNodeProps) {
  const inner = (
    <>
      <span className="text-muted-foreground block text-[10px] tracking-[0.06em] uppercase">{kind}</span>
      <span className="mt-0.5 block text-[13px] font-semibold">{title}</span>
      {meta ? <span className="text-muted-foreground mt-0.5 block text-[12px]">{meta}</span> : null}
    </>
  )
  const cls = `block min-w-[150px] shrink-0 rounded-lg border bg-card px-3 py-2.5 ${
    highlight ? 'border-ring/40' : 'border-border'
  } ${to ? 'hover:border-muted-foreground' : ''}`
  return to ? (
    <Link to={to} className={cls}>
      {inner}
    </Link>
  ) : (
    <div className={cls}>{inner}</div>
  )
}

// A left-to-right lineage graph of ≤6 nodes joined by hairline arrows —
// Dataset → Feature Set → Experiment → Model → Deployment, and the like.
// Deliberately hand-laid, not a graph lib; scrolls horizontally on overflow so
// the page body never scrolls sideways.
export function LineageFlow({ children }: { children: ReactNode }) {
  const nodes = Array.isArray(children) ? children : [children]
  return (
    <div className="flex items-stretch gap-0 overflow-x-auto py-1">
      {nodes.map((node, i) => (
        <div key={i} className="flex items-stretch">
          {i > 0 ? (
            <span aria-hidden className="text-muted-foreground grid place-items-center px-2.5 text-base">
              →
            </span>
          ) : null}
          {node}
        </div>
      ))}
    </div>
  )
}
