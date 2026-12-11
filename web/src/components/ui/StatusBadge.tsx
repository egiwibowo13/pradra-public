// Status → semantic kind per docs/27: success green, warning amber,
// danger red, neutral gray. Rendered Linear-style: a hairline pill with a
// colored dot + neutral-text label, so the label always carries the meaning
// and color is never the only signal.
export type StatusKind = 'success' | 'warning' | 'danger' | 'neutral'

const statusKinds: Record<string, StatusKind> = {
  // success
  active: 'success',
  succeeded: 'success',
  running: 'success',
  // A workflow version that passed save-time validation is runnable (P-121).
  valid: 'success',
  deployed: 'success',
  validated: 'success',
  // A dataset that has ≥1 frozen version — the derived "Versioned" milestone
  // (P-198). Not a stored status; surfaced so badge and stepper agree.
  versioned: 'success',
  production: 'success',
  // A knowledge source whose chunks are queryable (P-143).
  ready: 'success',
  // An enabled plugin/version (P-122) is usable by a new reference — green.
  enabled: 'success',
  // A retraining run that is moving (P-083), like `running` above.
  training: 'success',
  evaluating: 'success',
  promoted: 'success',
  // An approved consequential agent tool call (P-161) — the human said yes.
  approved: 'success',
  // warning
  deprecated: 'warning',
  degraded: 'warning',
  provisioned: 'warning',
  configured: 'warning',
  staging: 'warning',
  starting: 'warning',
  // A knowledge source mid-ingest (P-143): moving, like `starting`.
  ingesting: 'warning',
  // A knowledge source whose PII scan flagged something and awaits
  // acknowledgment before it can be retrieved from — wants a human, not red.
  flagged: 'warning',
  // A candidate parked for an owner: amber because it wants a human, not
  // because anything is wrong.
  awaiting_approval: 'warning',
  // `rejected` is amber, never red. A rejected candidate lost a gate and left
  // the active version untouched — that is the safety controls working, not an
  // incident. Only `failed` (a pipeline error) is red.
  rejected: 'warning',
  // danger
  failed: 'danger',
  // A workflow version that failed validation (or drifted invalid) cannot run
  // until it is re-saved (P-121).
  invalid: 'danger',
  suspended: 'danger',
  critical: 'danger',
  deleted: 'danger',
  revoked: 'danger',
  // neutral
  draft: 'neutral',
  // A newly submitted plugin/version (P-122) awaiting validation — neutral,
  // like draft.
  submitted: 'neutral',
  // A disabled connector (P-085) is not broken — it just runs no scheduled
  // sweep and still accepts a manual sync. Neutral, never red.
  disabled: 'neutral',
  queued: 'neutral',
  // A deactivated user account (P-193) is offline but not a security incident
  // like `suspended` — neutral/gray, not red.
  deactivated: 'neutral',
  archived: 'neutral',
  expired: 'neutral',
  uploaded: 'neutral',
  validating: 'neutral',
  monitored: 'neutral',
  retired: 'neutral',
  cancelled: 'neutral',
  canceled: 'neutral',
  candidate: 'neutral',
  pending: 'neutral',
  // A skipped drift run (P-082) measured nothing: too few predictions in the
  // window to compare. Neutral, never green — "not evaluated" must not read as
  // "no drift".
  skipped: 'neutral',
}

// Exported so pages with their own status-ish strings (severities, sync
// states) reuse one mapping instead of re-inventing color buckets.
export function statusKind(status: string): StatusKind {
  return statusKinds[status] ?? 'neutral'
}

export const statusDotClass: Record<StatusKind, string> = {
  success: 'bg-success',
  warning: 'bg-warning',
  danger: 'bg-danger',
  neutral: 'bg-muted-foreground',
}

export function StatusBadge({ status }: { status: string }) {
  const kind = statusKind(status)
  return (
    <span
      data-kind={kind}
      className="border-border text-foreground inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs font-medium whitespace-nowrap"
    >
      <span aria-hidden className={`size-1.5 shrink-0 rounded-full ${statusDotClass[kind]}`} />
      {status}
    </span>
  )
}
