// SampleBadge is the neutral gray chip that marks a seeded onboarding template
// resource (P-018, DESIGN.md monochrome). Rendered next to the name in the
// solutions and datasets lists so a sample is visibly distinct from a user's
// own work — and clearly disposable.
export function SampleBadge() {
  return (
    <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium text-muted-foreground">
      Sample
    </span>
  )
}
