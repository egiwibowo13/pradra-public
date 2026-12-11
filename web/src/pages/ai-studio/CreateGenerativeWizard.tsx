import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { api, errorDetails, errorMessage } from '../../api/client'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import {
  Dialog,
  DialogContent,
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
  GENERATIVE_TYPE_LABELS,
  GENERATIVE_TYPES,
  isExtractionType,
  type CapabilityType,
} from '../../features/generative/generative'

const SYSTEM_SOLUTION = '__system__'

// CreateGenerativeWizard is the LLM-first create flow (P-147). Two steps —
// basics then contract — then it provisions the capability auto-attached to the
// workspace's AI Studio system solution (or an advanced override). The user
// never has to know what a "solution" is; the model + prompt are configured next
// on the detail page.
export function CreateGenerativeWizard({
  open,
  onOpenChange,
  workspaceId,
  onCreated,
}: {
  open: boolean
  onOpenChange: (v: boolean) => void
  workspaceId: string
  onCreated: (capabilityId: string) => void
}) {
  const [step, setStep] = useState(1)
  const [name, setName] = useState('')
  const [type, setType] = useState<CapabilityType>('summarization')
  const [inputFields, setInputFields] = useState('input')
  const [outputFields, setOutputFields] = useState('')
  const [solutionId, setSolutionId] = useState<string>(SYSTEM_SOLUTION)

  const reset = () => {
    setStep(1)
    setName('')
    setType('summarization')
    setInputFields('input')
    setOutputFields('')
    setSolutionId(SYSTEM_SOLUTION)
  }

  const solutionsQuery = useQuery({
    enabled: open,
    queryKey: ['ai-solutions', workspaceId],
    queryFn: async () => {
      const { data, error } = await api.GET('/api/v1/ai-solutions', {
        params: { query: { workspace_id: workspaceId, page_size: 100 } },
      })
      if (error || !data) throw new Error('Failed to load solutions')
      return data.data ?? []
    },
  })

  const toList = (s: string) =>
    s
      .split(/[\n,]/)
      .map((x) => x.trim())
      .filter(Boolean)

  const createMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST(
        '/api/v1/workspaces/{workspace_id}/generative-capabilities',
        {
          params: { path: { workspace_id: workspaceId } },
          body: {
            name,
            type,
            input_fields: toList(inputFields),
            ...(isExtractionType(type) && outputFields ? { output_fields: toList(outputFields) } : {}),
            ...(solutionId !== SYSTEM_SOLUTION ? { solution_id: solutionId } : {}),
          },
        },
      )
      if (error || !data) {
        const details = errorDetails(error)
        throw new Error(details[0] || errorMessage(error, 'Failed to create capability'))
      }
      return data.data
    },
    onSuccess: (cap) => {
      reset()
      onOpenChange(false)
      if (cap?.id) onCreated(cap.id)
    },
  })

  const solutions = (solutionsQuery.data ?? []).filter((s) => !s.is_default_generative)

  return (
    <Dialog
      open={open}
      onOpenChange={(v) => {
        if (!v) reset()
        onOpenChange(v)
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>New generative capability</DialogTitle>
        </DialogHeader>

        {step === 1 ? (
          <div className="space-y-3">
            <div>
              <Label htmlFor="wiz-name">Name</Label>
              <Input
                id="wiz-name"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Ticket Summarizer"
              />
            </div>
            <div>
              <Label htmlFor="wiz-type">Type</Label>
              <Select value={type} onValueChange={(v) => setType(v as CapabilityType)}>
                <SelectTrigger id="wiz-type">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {GENERATIVE_TYPES.map((t) => (
                    <SelectItem key={t} value={t}>
                      {GENERATIVE_TYPE_LABELS[t]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        ) : (
          <div className="space-y-3">
            <div>
              <Label htmlFor="wiz-inputs">Input fields (comma or line separated)</Label>
              <Input
                id="wiz-inputs"
                value={inputFields}
                onChange={(e) => setInputFields(e.target.value)}
                placeholder="document, author"
              />
              <p className="mt-1 text-xs text-muted-foreground">
                These become the prompt's {'{{placeholders}}'}. All text; refine later.
              </p>
            </div>
            {isExtractionType(type) ? (
              <div>
                <Label htmlFor="wiz-outputs">Fields to extract</Label>
                <Input
                  id="wiz-outputs"
                  value={outputFields}
                  onChange={(e) => setOutputFields(e.target.value)}
                  placeholder="total, vendor, date"
                />
              </div>
            ) : null}
            <details className="rounded border border-border p-2">
              <summary className="cursor-pointer text-sm text-muted-foreground">Advanced</summary>
              <div className="mt-2">
                <Label htmlFor="wiz-solution">Solution</Label>
                <Select value={solutionId} onValueChange={setSolutionId}>
                  <SelectTrigger id="wiz-solution">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={SYSTEM_SOLUTION}>AI Studio (default)</SelectItem>
                    {solutions.map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <p className="mt-1 text-xs text-muted-foreground">
                  By default it lands in the workspace's AI Studio solution. Pick a business
                  solution to file it there instead.
                </p>
              </div>
            </details>
          </div>
        )}

        {createMutation.isError ? (
          <p className="text-sm text-danger-fg">{(createMutation.error as Error).message}</p>
        ) : null}

        <DialogFooter>
          {step === 1 ? (
            <>
              <Button variant="outline" onClick={() => onOpenChange(false)}>
                Cancel
              </Button>
              <Button disabled={!name} onClick={() => setStep(2)}>
                Next
              </Button>
            </>
          ) : (
            <>
              <Button variant="outline" onClick={() => setStep(1)}>
                Back
              </Button>
              <Button disabled={createMutation.isPending} onClick={() => createMutation.mutate()}>
                {createMutation.isPending ? 'Creating…' : 'Create'}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
