import type { ReactNode } from 'react'

interface SectionCardProps {
  title: string
  description?: ReactNode
  // Right-aligned header actions (buttons, filters).
  actions?: ReactNode
  children: ReactNode
  // Set false when the child manages its own padding (e.g. a full-bleed
  // table or list that wants to touch the card edges).
  padded?: boolean
  className?: string
}

// The standard detail-page section: a hairline card with a titled header
// row. Detail pages stack these vertically — one visual grammar instead of
// per-page hand-rolled section markup.
export function SectionCard({
  title,
  description,
  actions,
  children,
  padded = true,
  className = '',
}: SectionCardProps) {
  return (
    <section className={`border-border bg-card rounded-lg border ${className}`}>
      <div className="border-border flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3">
        <div>
          <h2 className="text-title">{title}</h2>
          {description ? (
            <p className="text-muted-foreground mt-0.5 text-sm">{description}</p>
          ) : null}
        </div>
        {actions ? <div className="flex shrink-0 items-center gap-2">{actions}</div> : null}
      </div>
      <div className={padded ? 'p-4' : ''}>{children}</div>
    </section>
  )
}
