import type { ReactNode } from 'react'

interface PageHeaderProps {
  title: ReactNode
  // Muted line under the title — typically the workspace scope or a short
  // one-sentence description of the page.
  description?: ReactNode
  // Right-aligned actions (usually the page's primary create Button). Use the
  // default Button size here so every page's action row is the same height.
  actions?: ReactNode
  // Rendered inline after the title — a StatusBadge on a detail page.
  badge?: ReactNode
  // Rendered above the title — the breadcrumb <nav> on a detail page.
  breadcrumb?: ReactNode
}

// The one list/detail page header. Every page opens with this so titles,
// scope lines and primary actions sit in the same place, at the same size,
// everywhere. Don't hand-roll a header row — extend this instead.
export function PageHeader({
  title,
  description,
  actions,
  badge,
  breadcrumb,
}: PageHeaderProps) {
  return (
    <div>
      {breadcrumb ? <div className="mb-2">{breadcrumb}</div> : null}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-heading-2">{title}</h1>
            {badge}
          </div>
          {description ? (
            <div className="text-muted-foreground mt-1 text-sm">{description}</div>
          ) : null}
        </div>
        {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
      </div>
    </div>
  )
}
