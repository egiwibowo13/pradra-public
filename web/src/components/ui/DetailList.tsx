import type { ReactNode } from 'react'

export interface DetailRow {
  label: string
  value: ReactNode
  // Render the value as a monospace, wrap-anywhere identifier/ref.
  mono?: boolean
}

// A hairline property card — label/value rows in one bordered surface. The
// house style for identifier-heavy metadata (IDs, refs, timestamps) on detail
// pages, replacing the scattered one-value-per-card grids that read as "card
// soup".
export function DetailList({ title = 'Details', rows }: { title?: string; rows: DetailRow[] }) {
  return (
    <section className="border-border bg-card overflow-hidden rounded-xl border">
      <div className="border-border border-b px-5 py-3.5">
        <h2 className="text-title">{title}</h2>
      </div>
      <dl className="divide-border divide-y text-sm">
        {rows.map((r) => (
          <div key={r.label} className="grid grid-cols-1 gap-1 px-5 py-3 sm:grid-cols-4 sm:gap-4">
            <dt className="text-muted-foreground">{r.label}</dt>
            <dd className={`sm:col-span-3 ${r.mono ? 'font-mono text-xs break-all' : ''}`}>{r.value}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}
