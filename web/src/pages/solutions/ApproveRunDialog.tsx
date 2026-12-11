import { formatRule, type RetrainingRun } from '../../features/retraining/run'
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

/**
 * Approving promotes a candidate to the capability's active version — a
 * production-affecting action, so it goes through a confirmation (docs/27).
 *
 * ConfirmDialog takes a plain string description, which is not enough here: an
 * owner signing off on a production change has to see *why* the candidate
 * passed. The dialog therefore renders the acceptance check rule by rule, plus
 * the run's `reason`, which carries the comparison against the model being
 * replaced. A button without that evidence is just a button.
 *
 * The backend re-runs the acceptance gate at approval time, so a candidate can
 * still be rejected after this dialog is confirmed. That is a legitimate
 * outcome, not a client error.
 */
export function ApproveRunDialog({
  run,
  open,
  onOpenChange,
  onConfirm,
  pending,
}: {
  run: RetrainingRun | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
  pending?: boolean
}) {
  const checks = run?.acceptance_check?.checks ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Promote this candidate?</DialogTitle>
          <DialogDescription>
            This replaces the capability's active model version in production. The acceptance gate is
            re-checked before the promotion goes through.
          </DialogDescription>
        </DialogHeader>

        {run?.reason ? <p className="bg-muted rounded-md p-3 text-sm">{run.reason}</p> : null}

        <div>
          <h3 className="text-sm font-medium">Acceptance check</h3>
          {checks.length === 0 ? (
            <p className="text-muted-foreground mt-1 text-sm">
              The capability declares no acceptance criteria, so nothing gates this promotion.
            </p>
          ) : (
            <ul className="mt-2 space-y-1">
              {checks.map((c) => (
                <li key={c.metric} className="flex items-center gap-2 text-sm">
                  <span
                    aria-hidden
                    className={`h-1.5 w-1.5 rounded-full ${c.passed ? 'bg-success' : 'bg-danger'}`}
                  />
                  <span className="tabular-nums">{formatRule(c)}</span>
                  <span className="text-muted-foreground text-xs">
                    {c.passed ? 'passed' : 'failed'}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>

        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">Cancel</Button>
          </DialogClose>
          <Button disabled={pending} onClick={onConfirm}>
            {pending ? 'Promoting…' : 'Promote to production'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
