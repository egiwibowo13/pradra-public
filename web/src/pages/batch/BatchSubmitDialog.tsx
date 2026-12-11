import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../../api/client'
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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../../components/ui/select'
import {
  MAX_INLINE_ROWS,
  hasAcceptedExtension,
  parseInlineRows,
  submitInlineBatch,
  submitUploadBatch,
} from '../../features/batch/submit'
import { toast } from '../../stores/toast'

type Mode = 'inline' | 'upload'

interface BatchSubmitDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workspaceId: string
  /** When set, the capability is fixed and no picker is shown. */
  capabilityId?: string
  onSubmitted: (jobId: string) => void
}

const PLACEHOLDER = '[\n  { "age": 30 },\n  { "age": 41 }\n]'

export function BatchSubmitDialog({
  open,
  onOpenChange,
  workspaceId,
  capabilityId,
  onSubmitted,
}: BatchSubmitDialogProps) {
  const [mode, setMode] = useState<Mode>('inline')
  const [inputsText, setInputsText] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [progress, setProgress] = useState(0)
  const [formError, setFormError] = useState('')

  // Only needed when no capability was handed in: pick a solution, then one of
  // its capabilities, so a raw UUID never has to be pasted.
  const [solutionId, setSolutionId] = useState('')
  const [pickedCapability, setPickedCapability] = useState('')
  const needsPicker = !capabilityId

  const solutionsQuery = useQuery({
    queryKey: ['solutions', workspaceId, 'all'],
    enabled: open && needsPicker && !!workspaceId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions', {
        params: { query: { workspace_id: workspaceId, page: 1, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load solutions')
      return data.data
    },
  })

  const capabilitiesQuery = useQuery({
    queryKey: ['capabilities', solutionId, 'all'],
    enabled: open && needsPicker && !!solutionId,
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions/{solution_id}/capabilities', {
        params: { path: { solution_id: solutionId } },
      })
      if (error || !data) throw new Error('Failed to load capabilities')
      return data.data
    },
  })

  const targetCapability = capabilityId ?? pickedCapability

  function reset() {
    setInputsText('')
    setFile(null)
    setProgress(0)
    setFormError('')
    setSolutionId('')
    setPickedCapability('')
  }

  const submitMutation = useMutation({
    mutationFn: async () => {
      if (!targetCapability) throw new Error('Pick a capability')
      if (mode === 'upload') {
        if (!file) throw new Error('Choose a .csv or .jsonl file')
        return submitUploadBatch({
          capabilityId: targetCapability,
          workspaceId,
          file,
          onProgress: (loaded, total) => setProgress(Math.round((loaded / total) * 100)),
        })
      }
      const parsed = parseInlineRows(inputsText)
      if (!parsed.ok) throw new Error(parsed.error)
      return submitInlineBatch({ capabilityId: targetCapability, workspaceId, rows: parsed.rows })
    },
    onSuccess: (accepted) => {
      toast.success('Batch job queued', 'Scoring runs in the background.')
      onOpenChange(false)
      reset()
      onSubmitted(accepted.job_id)
    },
    onError: (err: Error) => setFormError(err.message),
  })

  function onFileChange(next: File | null) {
    setFile(next)
    setFormError(next && !hasAcceptedExtension(next.name) ? 'Choose a .csv or .jsonl file.' : '')
  }

  const submitDisabled =
    submitMutation.isPending ||
    !targetCapability ||
    (mode === 'upload' ? !file || !hasAcceptedExtension(file.name) : !inputsText.trim())

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next)
        if (!next) reset()
      }}
    >
      <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>New batch prediction</DialogTitle>
            <DialogDescription>
              Scores many records against the capability&rsquo;s running deployment. Results are
              written to a CSV you can download when the job finishes.
            </DialogDescription>
          </DialogHeader>

          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault()
              setFormError('')
              submitMutation.mutate()
            }}
            noValidate
          >
            {needsPicker ? (
              <>
                <div>
                  <span className="text-foreground block text-sm font-medium">
                    Solution <span aria-hidden="true">*</span>
                  </span>
                  <Select
                    value={solutionId}
                    onValueChange={(v) => {
                      setSolutionId(v)
                      setPickedCapability('')
                    }}
                  >
                    <SelectTrigger aria-label="Solution" className="mt-2 w-full">
                      <SelectValue placeholder="Select a solution…" />
                    </SelectTrigger>
                    <SelectContent>
                      {(solutionsQuery.data ?? []).map((s) => (
                        <SelectItem key={s.id} value={s.id}>
                          {s.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <span className="text-foreground block text-sm font-medium">
                    Capability <span aria-hidden="true">*</span>
                  </span>
                  <Select
                    value={pickedCapability}
                    disabled={!solutionId}
                    onValueChange={(v) => setPickedCapability(v)}
                  >
                    <SelectTrigger aria-label="Capability" className="mt-2 w-full">
                      <SelectValue placeholder="Select a capability…" />
                    </SelectTrigger>
                    <SelectContent>
                      {(capabilitiesQuery.data ?? []).map((c) => (
                        <SelectItem key={c.id} value={c.id}>
                          {c.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </>
            ) : null}

            <fieldset>
              <legend className="text-foreground text-sm font-medium">Input</legend>
              <div className="mt-2 flex gap-4">
                {(['inline', 'upload'] as Mode[]).map((m) => (
                  <label key={m} className="flex items-center gap-2 text-sm">
                    <input
                      type="radio"
                      name="batch-mode"
                      value={m}
                      checked={mode === m}
                      onChange={() => {
                        setMode(m)
                        setFormError('')
                      }}
                    />
                    {m === 'inline' ? 'Paste JSON' : 'Upload file'}
                  </label>
                ))}
              </div>
            </fieldset>

            {mode === 'inline' ? (
              <div>
                <label htmlFor="batch-inputs" className="text-foreground block text-sm font-medium">
                  Records
                </label>
                <textarea
                  id="batch-inputs"
                  rows={7}
                  value={inputsText}
                  placeholder={PLACEHOLDER}
                  onChange={(e) => setInputsText(e.target.value)}
                  className="border-input focus:border-ring focus:ring-ring/30 mt-2 w-full rounded-md border px-3 py-2 font-mono text-xs focus:ring-2 focus:outline-none"
                />
                <p className="text-muted-foreground mt-1 text-xs">
                  A JSON array of records, up to {MAX_INLINE_ROWS.toLocaleString()}. Larger batches
                  must be uploaded as a file.
                </p>
              </div>
            ) : (
              <div>
                <label htmlFor="batch-file" className="text-foreground block text-sm font-medium">
                  File
                </label>
                <input
                  id="batch-file"
                  type="file"
                  accept=".csv,.jsonl"
                  onChange={(e) => onFileChange(e.target.files?.[0] ?? null)}
                  className="border-input mt-2 w-full rounded-md border px-3 py-2 text-sm"
                />
                <p className="text-muted-foreground mt-1 text-xs">
                  A .csv (typed against the capability&rsquo;s input contract) or .jsonl (carries
                  its own types).
                </p>
                {submitMutation.isPending && progress > 0 ? (
                  <p className="text-muted-foreground mt-2 text-xs">Uploading… {progress}%</p>
                ) : null}
              </div>
            )}

            {formError ? (
              <p role="alert" className="text-destructive text-sm">
                {formError}
              </p>
            ) : null}

            <DialogFooter className="pt-2">
              <DialogClose asChild>
                <Button type="button" variant="outline">
                  Cancel
                </Button>
              </DialogClose>
              <Button type="submit" disabled={submitDisabled}>
                {submitMutation.isPending ? 'Submitting…' : 'Submit'}
              </Button>
            </DialogFooter>
          </form>
      </DialogContent>
    </Dialog>
  )
}
