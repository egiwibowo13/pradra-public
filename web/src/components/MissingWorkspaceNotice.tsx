import { TriangleAlert } from 'lucide-react'

// Shown by workspace-scoped pages when no workspace is selected. Quiet
// neutral surface with a warning icon — the icon carries the tone, the text
// carries the meaning (color never the sole signal, docs/27).
export function MissingWorkspaceNotice({
  message = 'Select an organization and workspace from the switcher above to continue.',
}: {
  message?: string
}) {
  return (
    <div className="border-border bg-muted/50 flex items-start gap-3 rounded-lg border p-4 text-sm">
      <TriangleAlert aria-hidden className="text-warning mt-0.5 size-4 shrink-0" />
      <div>
        <p className="font-medium">No workspace selected</p>
        <p className="text-muted-foreground mt-0.5">{message}</p>
      </div>
    </div>
  )
}
