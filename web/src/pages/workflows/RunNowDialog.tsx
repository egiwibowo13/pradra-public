import { useMutation } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Button } from '../../components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../../components/ui/dialog'
import {
  parseLiteral,
  triggerRun,
  type WorkflowFieldDecl,
} from '../../features/workflows/workflow'

interface RunNowDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workflowId: string
  triggerInputs: WorkflowFieldDecl[]
  onStarted: (runId: string) => void
}

// The payload form is shaped by the definition's trigger_inputs: one field per
// declared input. A typed field parses its value (a number stays a number, a
// bool a bool); an undeclared-payload workflow just has no fields to fill.
export function RunNowDialog({
  open,
  onOpenChange,
  workflowId,
  triggerInputs,
  onStarted,
}: RunNowDialogProps) {
  const [values, setValues] = useState<Record<string, string>>({})
  const [formError, setFormError] = useState('')

  useEffect(() => {
    if (open) {
      setValues({})
      setFormError('')
    }
  }, [open])

  const runMutation = useMutation({
    mutationFn: () => {
      const input: Record<string, unknown> = {}
      for (const f of triggerInputs) {
        const raw = values[f.name] ?? ''
        if (raw === '' && !f.required) continue
        input[f.name] = parseLiteral(raw)
      }
      return triggerRun(workflowId, input)
    },
    onSuccess: (run) => {
      onOpenChange(false)
      onStarted(run.id)
    },
    // 409 (archived / disabled-automation / invalid version / contract drift /
    // capability not deployed) is surfaced verbatim rather than swallowed.
    onError: (err: Error) => setFormError(err.message),
  })

  function onSubmit(e: React.FormEvent) {
    e.preventDefault()
    setFormError('')
    const missing = triggerInputs.find((f) => f.required && !(values[f.name] ?? '').trim())
    if (missing) {
      setFormError(`"${missing.name}" is required.`)
      return
    }
    runMutation.mutate()
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Run now</DialogTitle>
          <DialogDescription>
            Starts a run of the current version. It executes in the background; the run page shows
            each step as it progresses.
          </DialogDescription>
        </DialogHeader>
        <form className="space-y-4" onSubmit={onSubmit} noValidate>
          {triggerInputs.length === 0 ? (
            <p className="text-muted-foreground text-sm">
              This workflow declares no trigger payload. Run it with an empty input.
            </p>
          ) : (
            triggerInputs.map((f) => (
              <label key={f.name} className="block">
                <span className="text-foreground block text-sm font-medium">
                  {f.name}
                  {f.required ? <span aria-hidden="true"> *</span> : null}
                  {f.type ? <span className="text-muted-foreground ml-2 text-xs">{f.type}</span> : null}
                </span>
                <input
                  value={values[f.name] ?? ''}
                  onChange={(e) => setValues((v) => ({ ...v, [f.name]: e.target.value }))}
                  className="border-input focus:border-ring focus:ring-ring/30 mt-2 w-full rounded-md border px-3 py-2 text-sm focus:ring-2 focus:outline-none"
                />
              </label>
            ))
          )}
          {formError ? <p className="text-destructive text-sm">{formError}</p> : null}
          <DialogFooter>
            <DialogClose asChild>
              <Button type="button" variant="outline">
                Cancel
              </Button>
            </DialogClose>
            <Button type="submit" disabled={runMutation.isPending}>
              {runMutation.isPending ? 'Starting…' : 'Start run'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
