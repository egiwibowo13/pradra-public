export interface DistributionSegment {
  label: string
  count: number
  // 1 = earliest stage (lightest), 4 = latest (solid foreground). Drives the
  // monochrome tint; four steps map onto the four zinc washes of --foreground.
  weight: 1 | 2 | 3 | 4
}

const tint: Record<number, string> = {
  1: 'bg-foreground/25',
  2: 'bg-foreground/45',
  3: 'bg-foreground/70',
  4: 'bg-foreground',
}

// A one-line segmented meter for a list card: how many child entities sit at
// each lifecycle stage. Monochrome tints (light → solid) carry ordering;
// numbers in the legend carry the exact meaning (colour never the sole signal).
export function StageDistributionBar({ segments }: { segments: DistributionSegment[] }) {
  const present = segments.filter((s) => s.count > 0)
  const total = present.reduce((n, s) => n + s.count, 0)
  const aria = present.map((s) => `${s.count} ${s.label}`).join(', ')
  return (
    <div>
      <div className="bg-muted mt-3.5 flex h-2 overflow-hidden rounded-full" role="img" aria-label={aria || 'no capabilities'}>
        {present.map((s) => (
          <span key={s.label} className={tint[s.weight]} style={{ width: `${(s.count / total) * 100}%` }} />
        ))}
      </div>
      <div className="text-muted-foreground mt-2.5 flex flex-wrap gap-x-3.5 gap-y-1.5 text-[11px]">
        {present.map((s) => (
          <span key={s.label} className="inline-flex items-center gap-1.5">
            <span className={`inline-block size-2 rounded-[2px] ${tint[s.weight]}`} aria-hidden />
            <span className="text-foreground font-semibold">{s.count}</span> {s.label}
          </span>
        ))}
      </div>
    </div>
  )
}
