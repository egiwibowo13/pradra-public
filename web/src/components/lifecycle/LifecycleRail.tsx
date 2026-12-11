import { useRef, type KeyboardEvent } from 'react'

export type RailState = 'done' | 'current' | 'pending' | 'blocked' | 'failed'

export interface RailStage {
  key: string
  label: string
  // Small muted line under the label (e.g. "model v4", "prod · healthy").
  meta?: string
  // Force a state instead of deriving it from `current` / `reached`.
  state?: RailState
}

interface LifecycleRailProps {
  stages: RailStage[]
  // The stage the entity currently sits at — highlighted, and the selected tab.
  current: string
  // Keys considered already passed (rendered `done`). Defaults to every stage
  // before `current` in array order when omitted.
  reached?: string[]
  // Called when a segment is activated (click / Enter / Space). The rail is the
  // page's tab bar, so the parent swaps the panel below on select.
  onSelect?: (key: string) => void
  // The stage whose panel is shown (the tab bar selection). Defaults to
  // `current` so an un-driven rail still reads correctly.
  selected?: string
  ariaLabel?: string
  // When false the rail is a read-only progress stepper (a list, not a tab bar)
  // — no clicking, no keyboard selection. Defaults to interactive iff onSelect
  // is provided.
  interactive?: boolean
}

function deriveState(stage: RailStage, idx: number, currentIdx: number, reached?: Set<string>): RailState {
  if (stage.state) return stage.state
  if (idx === currentIdx) return 'current'
  if (reached) return reached.has(stage.key) ? 'done' : 'pending'
  return idx < currentIdx ? 'done' : 'pending'
}

const nodeGlyph: Record<RailState, string> = {
  done: '✓',
  current: '',
  pending: '',
  blocked: '!',
  failed: '✕',
}

function nodeClass(state: RailState): string {
  switch (state) {
    case 'done':
      return 'border-foreground bg-foreground text-background'
    case 'current':
      return 'border-ring bg-card ring-ring/25 ring-[3px]'
    case 'failed':
      return 'border-danger-fg text-danger-fg bg-card'
    case 'blocked':
      return 'border-warning-fg text-warning-fg bg-card'
    default:
      return 'border-border text-muted-foreground bg-card'
  }
}

// The shared visual body of one rail segment (node marker + label + meta),
// used by both the interactive (tab) and read-only (stepper) renders.
function SegmentBody({ stage, state, emphasise }: { stage: RailStage; state: RailState; emphasise: boolean }) {
  return (
    <>
      <span
        aria-hidden
        className={`absolute top-4 left-2.5 grid size-[15px] place-items-center rounded-full border text-[9px] leading-none ${nodeClass(state)}`}
      >
        {nodeGlyph[state]}
      </span>
      <span
        className={`block text-[13px] ${state === 'pending' ? 'text-muted-foreground' : 'text-foreground'} ${
          emphasise ? 'font-semibold' : 'font-medium'
        }`}
      >
        {stage.label}
      </span>
      {stage.meta ? (
        <span className="text-muted-foreground mt-0.5 block truncate text-[11px]">{stage.meta}</span>
      ) : null}
    </>
  )
}

const segBase =
  'group border-border relative flex-1 border-b py-3.5 pr-3 pl-8 text-left last:border-b-0 md:border-r md:border-b-0 md:last:border-r-0'

// The horizontal lifecycle rail. Two modes: interactive (a tab bar — segments
// are roving-tabindex, arrow-key-navigable buttons that swap the panel below)
// and read-only (a progress stepper — a plain list, no clicking). Every state
// carries a non-colour signal (glyph + label) so it passes WCAG 2.1 AA and the
// monochrome status rule; colour is only ever a hairline/ring accent.
export function LifecycleRail({
  stages,
  current,
  reached,
  onSelect,
  selected,
  ariaLabel = 'Lifecycle',
  interactive,
}: LifecycleRailProps) {
  const reachedSet = reached ? new Set(reached) : undefined
  const currentIdx = stages.findIndex((s) => s.key === current)
  const sel = selected ?? current
  const refs = useRef<(HTMLButtonElement | null)[]>([])
  const isInteractive = interactive ?? !!onSelect

  function onKeyDown(e: KeyboardEvent<HTMLButtonElement>, idx: number) {
    let next = -1
    if (e.key === 'ArrowRight' || e.key === 'ArrowDown') next = (idx + 1) % stages.length
    else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') next = (idx - 1 + stages.length) % stages.length
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = stages.length - 1
    if (next < 0) return
    e.preventDefault()
    refs.current[next]?.focus()
    onSelect?.(stages[next].key)
  }

  const wrap = 'border-border bg-card my-5 flex flex-col overflow-hidden rounded-xl border md:flex-row'

  if (!isInteractive) {
    // Read-only progress stepper — a list, not a tab bar.
    return (
      <ol role="list" aria-label={ariaLabel} className={wrap}>
        {stages.map((stage, idx) => {
          const state = deriveState(stage, idx, currentIdx, reachedSet)
          return (
            <li key={stage.key} className={segBase} aria-current={state === 'current' ? 'step' : undefined}>
              <SegmentBody stage={stage} state={state} emphasise={state === 'current'} />
            </li>
          )
        })}
      </ol>
    )
  }

  return (
    <div role="tablist" aria-label={ariaLabel} className={wrap}>
      {stages.map((stage, idx) => {
        const state = deriveState(stage, idx, currentIdx, reachedSet)
        const isSel = stage.key === sel
        return (
          <button
            key={stage.key}
            ref={(el) => {
              refs.current[idx] = el
            }}
            role="tab"
            type="button"
            aria-selected={isSel}
            aria-current={state === 'current' ? 'step' : undefined}
            tabIndex={isSel ? 0 : -1}
            onClick={() => onSelect?.(stage.key)}
            onKeyDown={(e) => onKeyDown(e, idx)}
            className={`${segBase} ${isSel ? 'bg-muted' : 'hover:bg-muted'}`}
          >
            <SegmentBody stage={stage} state={state} emphasise={state === 'current' || isSel} />
          </button>
        )
      })}
    </div>
  )
}
